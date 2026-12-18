package core

import (
	"context"
)

// ApplyFeishuMessage commits a draft change, its source anchor and its pending
// response together. The canonical unit is the user's message, not its SDK
// event: a mention and a reaction to it have different delivery IDs.
func (s *Service) ApplyFeishuMessage(ctx context.Context, actor, project string, src Source, event string, parent Draft, fields Fields) error {
	if src.Platform != "feishu" || src.ChatID == "" || src.MessageID == "" || event == "" {
		return ErrInvalid
	}
	if _, err := s.Role(ctx, project, actor); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var seen bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM conversations WHERE chat=? AND actor=? AND anchor=?)", src.ChatID, actor, src.MessageID).Scan(&seen)
	if err != nil || seen {
		return err
	}

	var d Draft
	if parent.ID == "" {
		d, err = beginDraft(ctx, tx, actor, project, src, fields, event)
		if err == nil && d.Source != src {
			return ErrInvalid
		}
	} else {
		d, err = scanDraft(tx.QueryRowContext(ctx, draftSelect+" WHERE id=? AND owner=? AND project=?", parent.ID, actor, project))
		if err == nil {
			// A web edit or confirmation during extraction takes precedence.
			if d.Source.Platform != "feishu" || d.Source.ChatID != src.ChatID || d.Revision != parent.Revision || d.TicketID != 0 {
				return ErrInvalid
			}
			d, err = editDraft(ctx, tx, d, fields)
		}
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO conversations(chat,actor,anchor,draft_id) VALUES(?,?,?,?)", src.ChatID, actor, src.MessageID, d.ID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO feishu_pending_replies(draft_id,anchor,revision) VALUES(?,?,?)
		ON CONFLICT(draft_id) DO UPDATE SET anchor=excluded.anchor,revision=excluded.revision`, d.ID, src.MessageID, d.Revision); err != nil {
		return err
	}
	return tx.Commit()
}

// FeishuReply looks up an already-applied message, rechecking the owner's
// current project role. Older sources and answered prompts stay silent.
func (s *Service) FeishuReply(ctx context.Context, chat, actor, anchor string) (Draft, bool, error) {
	d, err := s.Linked(ctx, chat, actor, anchor)
	if err != nil || d.TicketID != 0 {
		return d, false, err
	}
	var pending bool
	err = s.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM feishu_pending_replies WHERE draft_id=? AND anchor=? AND revision=?)", d.ID, anchor, d.Revision).Scan(&pending)
	return d, pending, err
}

func (s *Service) MarkFeishuReplySent(ctx context.Context, d Draft, anchor string) error {
	_, err := s.DB.ExecContext(ctx, "DELETE FROM feishu_pending_replies WHERE draft_id=? AND anchor=? AND revision=?", d.ID, anchor, d.Revision)
	return err
}
