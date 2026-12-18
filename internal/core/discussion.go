package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Only normalized, redacted excerpts are retained, never a group transcript.
// Reply/root IDs are locators, not evidence that their bodies were read.
type DiscussionSource struct {
	Tenant, Chat, Message, Reply, Root string
}
type DiscussionNotes struct {
	Decisions []string           `json:"decisions"`
	Open      []string           `json:"open"`
	Actions   []string           `json:"actions"`
	History   *DiscussionHistory `json:"history,omitempty"`
}

const submittedTextScope = "submitted-text-v1"
const historyScope = "bounded-history-v1"

type DiscussionHistory struct {
	Thread   string   `json:"thread,omitempty"`
	Messages []string `json:"messages"`
}

type Discussion struct {
	ID, Project, Owner, Scope string
	Origin                    DiscussionSource
	Notes                     DiscussionNotes
	Sent                      bool
}

const discussionSchema = `
CREATE TABLE IF NOT EXISTS discussion_summaries (
 id TEXT PRIMARY KEY, project TEXT NOT NULL, owner TEXT NOT NULL, tenant TEXT NOT NULL,
 chat TEXT NOT NULL, message TEXT NOT NULL, reply TEXT NOT NULL, root TEXT NOT NULL,
 scope TEXT NOT NULL, notes TEXT NOT NULL, sent INTEGER NOT NULL DEFAULT 0, UNIQUE(tenant,chat,message)
);
CREATE TABLE IF NOT EXISTS discussion_drafts (
 summary_id TEXT NOT NULL REFERENCES discussion_summaries(id), action_no INTEGER NOT NULL,
 draft_id TEXT NOT NULL UNIQUE REFERENCES drafts(id), sent INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(summary_id,action_no)
);`

func (s *Service) discussionRole(ctx context.Context, actor, project, chat string) error {
	p, ok := s.ProjectForChat(chat)
	if !ok || p.ID != project {
		return ErrDenied
	}
	_, err := s.Role(ctx, project, actor)
	return err
}

const discussionSelect = "SELECT id,project,owner,tenant,chat,message,reply,root,scope,notes,sent FROM discussion_summaries"

func scanDiscussion(row interface{ Scan(...any) error }) (Discussion, error) {
	var d Discussion
	var notes string
	err := row.Scan(&d.ID, &d.Project, &d.Owner, &d.Origin.Tenant, &d.Origin.Chat, &d.Origin.Message, &d.Origin.Reply, &d.Origin.Root, &d.Scope, &notes, &d.Sent)
	if errors.Is(err, sql.ErrNoRows) {
		return Discussion{}, ErrMissing
	}
	if err == nil {
		if d.Scope != submittedTextScope && d.Scope != historyScope {
			return Discussion{}, ErrInvalid
		}
		err = json.Unmarshal([]byte(notes), &d.Notes)
		if err == nil && (d.Scope == historyScope) != (d.Notes.History != nil) {
			err = ErrInvalid
		}
	}
	return d, err
}

func (s *Service) DiscussionByMessage(ctx context.Context, actor, project string, src DiscussionSource) (Discussion, error) {
	if err := s.discussionRole(ctx, actor, project, src.Chat); err != nil {
		return Discussion{}, err
	}
	return scanDiscussion(s.DB.QueryRowContext(ctx, discussionSelect+" WHERE tenant=? AND chat=? AND message=? AND owner=? AND project=?", src.Tenant, src.Chat, src.Message, actor, project))
}

// DiscussionInChat is a read of an already shared summary, never a cross-chat lookup.
func (s *Service) DiscussionInChat(ctx context.Context, actor, project, tenant, chat, id string) (Discussion, error) {
	if err := s.discussionRole(ctx, actor, project, chat); err != nil {
		return Discussion{}, err
	}
	return scanDiscussion(s.DB.QueryRowContext(ctx, discussionSelect+" WHERE id=? AND tenant=? AND chat=? AND project=?", id, tenant, chat, project))
}

func (s *Service) SaveDiscussion(ctx context.Context, actor, project string, src DiscussionSource, notes DiscussionNotes) (Discussion, error) {
	if src.Tenant == "" || src.Message == "" {
		return Discussion{}, ErrInvalid
	}
	if err := s.discussionRole(ctx, actor, project, src.Chat); err != nil {
		return Discussion{}, err
	}
	for _, group := range [][]string{notes.Decisions, notes.Open, notes.Actions} {
		if len(group) > 5 {
			return Discussion{}, ErrInvalid
		}
		for _, v := range group {
			if strings.TrimSpace(v) == "" || len([]rune(v)) > 240 {
				return Discussion{}, ErrInvalid
			}
		}
	}
	scope := submittedTextScope
	if notes.History != nil {
		scope = historyScope
		if len(notes.History.Messages) == 0 || len(notes.History.Messages) > 30 {
			return Discussion{}, ErrInvalid
		}
	}
	id, err := token()
	if err != nil {
		return Discussion{}, err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO discussion_summaries(id,project,owner,tenant,chat,message,reply,root,scope,notes)
    VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(tenant,chat,message) DO NOTHING`, id, project, actor, src.Tenant, src.Chat, src.Message, src.Reply, src.Root, scope, encode(notes))
	if err != nil {
		return Discussion{}, err
	}
	return s.DiscussionByMessage(ctx, actor, project, src)
}

func (s *Service) MarkDiscussionSent(ctx context.Context, actor string, d Discussion) error {
	if err := s.discussionRole(ctx, actor, d.Project, d.Origin.Chat); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "UPDATE discussion_summaries SET sent=1 WHERE id=? AND owner=? AND project=? AND tenant=? AND chat=?", d.ID, actor, d.Project, d.Origin.Tenant, d.Origin.Chat)
	return err
}

// ChooseDiscussionAction never confirms a ticket. Its unique key covers the
// requester's selection, not a transient Feishu callback or message delivery.
func (s *Service) ChooseDiscussionAction(ctx context.Context, actor, project, tenant, chat, id string, action int) (Draft, bool, error) {
	if err := s.discussionRole(ctx, actor, project, chat); err != nil {
		return Draft{}, false, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Draft{}, false, err
	}
	defer tx.Rollback()
	d, err := scanDiscussion(tx.QueryRowContext(ctx, discussionSelect+" WHERE id=? AND tenant=? AND chat=? AND project=? AND owner=?", id, tenant, chat, project, actor))
	if err != nil {
		return Draft{}, false, err
	}
	if action < 1 || action > len(d.Notes.Actions) {
		return Draft{}, false, ErrInvalid
	}
	var existing string
	var sent bool
	err = tx.QueryRowContext(ctx, "SELECT draft_id,sent FROM discussion_drafts WHERE summary_id=? AND action_no=?", id, action).Scan(&existing, &sent)
	if err == nil {
		draft, e := scanDraft(tx.QueryRowContext(ctx, draftSelect+" WHERE id=? AND project=? AND owner=?", existing, project, actor))
		return draft, !sent && draft.TicketID == 0, e
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Draft{}, false, err
	}
	excerpt := d.Notes.Actions[action-1]
	title := []rune(excerpt)
	if len(title) > 160 {
		title = append(title[:159], '…')
	}
	draft, err := beginDraft(ctx, tx, actor, project, Source{Platform: "feishu", ChatID: chat, MessageID: d.Origin.Message, DiscussionID: d.ID}, Fields{Title: string(title), Description: excerpt}, "")
	if err != nil {
		return Draft{}, false, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO discussion_drafts(summary_id,action_no,draft_id) VALUES(?,?,?)", id, action, draft.ID); err != nil {
		return Draft{}, false, err
	}
	return draft, true, tx.Commit()
}

func (s *Service) MarkDiscussionDraftSent(ctx context.Context, actor, tenant string, d Draft) error {
	if err := s.discussionRole(ctx, actor, d.ProjectID, d.Source.ChatID); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE discussion_drafts SET sent=1 WHERE draft_id=? AND summary_id IN(
 SELECT id FROM discussion_summaries WHERE id=? AND tenant=? AND chat=? AND project=? AND owner=?)`,
		d.ID, d.Source.DiscussionID, tenant, d.Source.ChatID, d.ProjectID, actor)
	return err
}

// Add provenance at confirmation, in the same transaction as the create/append.
// Do not copy the entire conversation (or unrelated action items) into a ticket.
func (s *Service) auditDiscussion(ctx context.Context, tx *sql.Tx, draft Draft, ticket int64, at string) error {
	if draft.Source.DiscussionID == "" {
		return nil
	}
	var id, reply, root, project, chat, message, raw string
	var action int
	err := tx.QueryRowContext(ctx, `SELECT ds.id,ds.reply,ds.root,ds.project,ds.chat,ds.message,ds.notes,dd.action_no
  FROM discussion_drafts dd JOIN discussion_summaries ds ON ds.id=dd.summary_id WHERE dd.draft_id=? AND ds.scope=?`, draft.ID, submittedTextScope).Scan(&id, &reply, &root, &project, &chat, &message, &raw, &action)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	if p, ok := s.ProjectForChat(chat); !ok || p.ID != project || p.ID != draft.ProjectID || id != draft.Source.DiscussionID || chat != draft.Source.ChatID || message != draft.Source.MessageID {
		return ErrDenied
	}
	var notes DiscussionNotes
	if err := json.Unmarshal([]byte(raw), &notes); err != nil {
		return err
	}
	if action < 1 || action > len(notes.Actions) {
		return ErrInvalid
	}
	text := fmt.Sprintf("讨论总结 %s / 行动 %d：%s\n触发消息：%s。", id, action, notes.Actions[action-1], message)
	if h := notes.History; h != nil {
		text += "\n按需读取的消息：" + strings.Join(h.Messages, "、") + "。"
		if h.Thread != "" {
			text += "\n回到原话题查看：@Bot /summary show " + id
		} else {
			text += "\n回到来源群查看：@Bot /summary show " + id
		}
	} else {
		text += "仅本次主动提供的文字。"
		if reply != "" {
			text += "\n引用消息：" + reply + "（未读取正文）。"
		}
		if root != "" {
			text += "\n话题根消息：" + root + "（未读取正文）。"
		}
		text += "\n回到来源群查看：@Bot /summary show " + id
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO records(ticket_id,kind,actor,at,text,source) VALUES(?,?,?,?,?,?)", ticket, "discussion", draft.Owner, at, text, encode(draft.Source))
	return err
}
