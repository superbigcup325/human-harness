package core

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	_ "modernc.org/sqlite"
	"sort"
	"strings"
	"time"
	"unicode"
)

var (
	ErrDenied  = errors.New("没有该项目的权限")
	ErrMissing = errors.New("记录不存在")
	ErrInvalid = errors.New("请检查输入")
)

type Project struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	ChatID          string   `json:"chat_id"`
	Membership      string   `json:"membership"`
	Members         []string `json:"members"`
	Leads           []string `json:"leads"`
	ListenAll       bool     `json:"listen_all"`
	NoExternalModel bool     `json:"no_external_model"`
	SummaryHistory  bool     `json:"summary_history"`
}
type MembershipCheck func(context.Context, string, string) (bool, error)
type Service struct {
	DB         *sql.DB
	Projects   map[string]Project
	Membership MembershipCheck
}
type Fields struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Priority    string `json:"priority"`
	Due         string `json:"due"`
	Acceptance  string `json:"acceptance"`
}
type Source struct {
	Platform, ChatID, MessageID string
	DiscussionID                string `json:",omitempty"`
	AppendTo                    int64  `json:",omitempty"`
}
type Draft struct {
	ID, ProjectID, Owner string
	Fields               Fields
	Source               Source
	TicketID             int64
	Action               string
	MatchID              int64
	Revision             int64
}
type Ticket struct {
	ID                                     int64
	ProjectID, Owner, Assignee, Status, At string
	Fields                                 Fields
	Source                                 Source
}
type Record struct {
	Kind, Actor, At, Text string
	Source                Source
}

const schema = `
CREATE TABLE IF NOT EXISTS tickets (id INTEGER PRIMARY KEY,project TEXT NOT NULL,owner TEXT NOT NULL,assignee TEXT NOT NULL DEFAULT '',status TEXT NOT NULL DEFAULT 'todo',fields TEXT NOT NULL,source TEXT NOT NULL,created TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS tickets_project ON tickets(project,id);
CREATE TABLE IF NOT EXISTS drafts (id TEXT PRIMARY KEY,project TEXT NOT NULL,owner TEXT NOT NULL,fields TEXT NOT NULL,source TEXT NOT NULL,ticket_id INTEGER NOT NULL DEFAULT 0,action TEXT NOT NULL DEFAULT '',match_id INTEGER NOT NULL DEFAULT 0,revision INTEGER NOT NULL DEFAULT 1);
CREATE TABLE IF NOT EXISTS records (id INTEGER PRIMARY KEY,ticket_id INTEGER NOT NULL REFERENCES tickets(id),kind TEXT NOT NULL,actor TEXT NOT NULL,at TEXT NOT NULL,text TEXT NOT NULL,source TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS records_ticket ON records(ticket_id,id);
CREATE TABLE IF NOT EXISTS intake (event TEXT PRIMARY KEY,draft_id TEXT);
CREATE TABLE IF NOT EXISTS conversations(chat TEXT NOT NULL,actor TEXT NOT NULL,anchor TEXT NOT NULL,draft_id TEXT NOT NULL REFERENCES drafts(id), PRIMARY KEY(chat,actor,anchor));
CREATE TABLE IF NOT EXISTS feishu_pending_replies(draft_id TEXT PRIMARY KEY REFERENCES drafts(id),anchor TEXT NOT NULL,revision INTEGER NOT NULL);
`

func Open(path string, projects []Project, check MembershipCheck) (*Service, error) {
	p := map[string]Project{}
	chats := map[string]bool{}
	for _, x := range projects {
		if x.ID == "" || x.Name == "" || p[x.ID].ID != "" || (x.Membership != "list" && x.Membership != "chat") || (x.Membership == "chat" && x.ChatID == "") || (x.ChatID != "" && chats[x.ChatID]) {
			return nil, fmt.Errorf("无效或重复的项目 %q", x.ID)
		}
		p[x.ID] = x
		if x.ChatID != "" {
			chats[x.ChatID] = true
		}
	}
	d, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	d.SetMaxOpenConns(1)
	if _, e = d.Exec("PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000; " + schema + discussionSchema); e != nil {
		d.Close()
		return nil, e
	}
	return &Service{d, p, check}, nil
}
func has(xs []string, a string) bool {
	for _, x := range xs {
		if a == x {
			return true
		}
	}
	return false
}
func (s *Service) Role(ctx context.Context, id, actor string) (string, error) {
	p, ok := s.Projects[id]
	if !ok || actor == "" {
		return "", ErrDenied
	}
	if has(p.Leads, actor) {
		return "lead", nil
	}
	if has(p.Members, actor) {
		return "member", nil
	}
	if p.Membership == "chat" && s.Membership != nil {
		ok, e := s.Membership(ctx, p.ChatID, actor)
		if e != nil {
			return "", e
		}
		if ok {
			return "member", nil
		}
	}
	return "", ErrDenied
}
func (s *Service) Visible(ctx context.Context, actor string) []Project {
	var out []Project
	for _, p := range s.Projects {
		if _, e := s.Role(ctx, p.ID, actor); e == nil {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func (f Fields) Normal() Fields {
	return Fields{strings.TrimSpace(f.Title), strings.TrimSpace(f.Description), strings.ToUpper(strings.TrimSpace(f.Priority)), strings.TrimSpace(f.Due), strings.TrimSpace(f.Acceptance)}
}
func (f Fields) Missing() []string {
	f = f.Normal()
	var out []string
	if f.Title == "" || len([]rune(f.Title)) > 160 {
		out = append(out, "标题（1–160 字）")
	}
	if f.Description == "" || len([]rune(f.Description)) > 6000 {
		out = append(out, "描述（1–6000 字）")
	}
	if !has([]string{"P0", "P1", "P2", "P3"}, f.Priority) {
		out = append(out, "优先级（P0–P3）")
	}
	if _, e := time.Parse("2006-01-02", f.Due); e != nil && f.Due != "不限" {
		out = append(out, "截止日期（YYYY-MM-DD 或「不限」）")
	}
	if f.Acceptance == "" || len([]rune(f.Acceptance)) > 4000 {
		out = append(out, "验收标准（1–4000 字）")
	}
	return out
}
func encode(x any) string { b, _ := json.Marshal(x); return string(b) }
func stamp() string       { return time.Now().UTC().Format(time.RFC3339Nano) }
func token() (string, error) {
	b := make([]byte, 24)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return hex.EncodeToString(b), nil
}
func scanDraft(r interface{ Scan(...any) error }) (Draft, error) {
	var x Draft
	var fs, ss string
	e := r.Scan(&x.ID, &x.ProjectID, &x.Owner, &fs, &ss, &x.TicketID, &x.Action, &x.MatchID, &x.Revision)
	if errors.Is(e, sql.ErrNoRows) {
		return x, ErrMissing
	}
	if e == nil {
		e = json.Unmarshal([]byte(fs), &x.Fields)
	}
	if e == nil {
		e = json.Unmarshal([]byte(ss), &x.Source)
	}
	return x, e
}

const draftSelect = "SELECT id,project,owner,fields,source,ticket_id,action,match_id,revision FROM drafts"

func (s *Service) Draft(ctx context.Context, id, actor string) (Draft, error) {
	x, e := scanDraft(s.DB.QueryRowContext(ctx, draftSelect+" WHERE id=? AND owner=?", id, actor))
	if e != nil {
		return x, e
	}
	if x.Source.DiscussionID != "" {
		if err := s.discussionRole(ctx, actor, x.ProjectID, x.Source.ChatID); err != nil {
			return Draft{}, err
		}
	} else {
		_, e = s.Role(ctx, x.ProjectID, actor)
	}
	return x, e
}
func (s *Service) Begin(ctx context.Context, actor, project string, source Source, f Fields, event string) (Draft, error) {
	if _, e := s.Role(ctx, project, actor); e != nil {
		return Draft{}, e
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return Draft{}, e
	}
	defer tx.Rollback()
	x, e := beginDraft(ctx, tx, actor, project, source, f, event)
	if e != nil {
		return Draft{}, e
	}
	return x, tx.Commit()
}

func beginDraft(ctx context.Context, tx *sql.Tx, actor, project string, source Source, f Fields, event string) (Draft, error) {
	var x Draft
	var e error
	if event != "" {
		var existing string
		e = tx.QueryRowContext(ctx, "SELECT draft_id FROM intake WHERE event=?", event).Scan(&existing)
		if e == nil {
			return scanDraft(tx.QueryRowContext(ctx, draftSelect+" WHERE id=? AND owner=? AND project=?", existing, actor, project))
		}
		if !errors.Is(e, sql.ErrNoRows) {
			return x, e
		}
	}
	id, e := token()
	if e != nil {
		return Draft{}, e
	}
	x = Draft{ID: id, ProjectID: project, Owner: actor, Fields: f.Normal(), Source: source, Revision: 1}
	if _, e = tx.ExecContext(ctx, "INSERT INTO drafts(id,project,owner,fields,source) VALUES(?,?,?,?,?)", id, project, actor, encode(x.Fields), encode(source)); e != nil {
		return x, e
	}
	if event != "" {
		if _, e = tx.ExecContext(ctx, "INSERT INTO intake VALUES(?,?)", event, id); e != nil {
			return x, e
		}
	}
	return x, nil
}
func (s *Service) Edit(ctx context.Context, id, actor string, f Fields) (Draft, error) {
	x, e := s.Draft(ctx, id, actor)
	if e != nil {
		return x, e
	}
	return editDraft(ctx, s.DB, x, f)
}

func editDraft(ctx context.Context, w interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, x Draft, f Fields) (Draft, error) {
	x.Fields = f.Normal()
	res, e := w.ExecContext(ctx, "UPDATE drafts SET fields=?,revision=revision+1 WHERE id=? AND owner=? AND ticket_id=0 AND revision=?", encode(x.Fields), x.ID, x.Owner, x.Revision)
	if e != nil {
		return x, e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return x, e
	}
	if n != 1 {
		return x, ErrInvalid
	}
	x.Revision++
	return x, nil
}
func (s *Service) Linked(ctx context.Context, chat, actor, anchor string) (Draft, error) {
	var id string
	e := s.DB.QueryRowContext(ctx, "SELECT draft_id FROM conversations WHERE chat=? AND actor=? AND anchor=?", chat, actor, anchor).Scan(&id)
	if errors.Is(e, sql.ErrNoRows) {
		return Draft{}, ErrMissing
	}
	if e != nil {
		return Draft{}, e
	}
	return s.Draft(ctx, id, actor)
}
func (s *Service) Confirm(ctx context.Context, actor, id string, appendTo, revision int64) (int64, error) {
	x, e := s.Draft(ctx, id, actor)
	if e != nil {
		return 0, e
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	x, e = scanDraft(tx.QueryRowContext(ctx, draftSelect+" WHERE id=? AND owner=?", id, actor))
	if e != nil {
		return 0, e
	}
	if x.TicketID > 0 {
		return x.TicketID, nil
	}
	if revision < 1 || revision != x.Revision || len(x.Fields.Missing()) > 0 {
		return 0, ErrInvalid
	}
	at := stamp()
	kind := "create"
	ticket := appendTo
	body := x.Fields.Title
	if appendTo > 0 {
		kind = "append"
		var status string
		e = tx.QueryRowContext(ctx, "SELECT status FROM tickets WHERE id=? AND project=?", appendTo, x.ProjectID).Scan(&status)
		if e != nil || status == "done" {
			return 0, ErrInvalid
		}
		body = x.Fields.Title + "\n" + x.Fields.Description + "\n验收：" + x.Fields.Acceptance
	} else {
		res, e := tx.ExecContext(ctx, "INSERT INTO tickets(project,owner,fields,source,created) VALUES(?,?,?,?,?)", x.ProjectID, actor, encode(x.Fields), encode(x.Source), at)
		if e != nil {
			return 0, e
		}
		ticket, e = res.LastInsertId()
		if e != nil {
			return 0, e
		}
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO records(ticket_id,kind,actor,at,text,source) VALUES(?,?,?,?,?,?)", ticket, kind, actor, at, body, encode(x.Source)); e != nil {
		return 0, e
	}
	if _, e = tx.ExecContext(ctx, "UPDATE drafts SET ticket_id=?,action=?,match_id=? WHERE id=?", ticket, kind, appendTo, id); e != nil {
		return 0, e
	}
	if err := s.auditDiscussion(ctx, tx, x, ticket, at); err != nil {
		return 0, err
	}
	return ticket, tx.Commit()
}

const ticketSelect = "SELECT id,project,owner,assignee,status,fields,source,created FROM tickets"

func scanTicket(r interface{ Scan(...any) error }) (Ticket, error) {
	var x Ticket
	var fs, ss string
	e := r.Scan(&x.ID, &x.ProjectID, &x.Owner, &x.Assignee, &x.Status, &fs, &ss, &x.At)
	if errors.Is(e, sql.ErrNoRows) {
		return x, ErrMissing
	}
	if e == nil {
		e = json.Unmarshal([]byte(fs), &x.Fields)
	}
	if e == nil {
		e = json.Unmarshal([]byte(ss), &x.Source)
	}
	return x, e
}
func (s *Service) List(ctx context.Context, actor, project string) ([]Ticket, error) {
	if _, e := s.Role(ctx, project, actor); e != nil {
		return nil, e
	}
	rows, e := s.DB.QueryContext(ctx, ticketSelect+" WHERE project=? ORDER BY id DESC LIMIT 400", project)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Ticket
	for rows.Next() {
		x, e := scanTicket(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (s *Service) Get(ctx context.Context, actor string, id int64) (Ticket, []Record, error) {
	t, e := scanTicket(s.DB.QueryRowContext(ctx, ticketSelect+" WHERE id=?", id))
	if e != nil {
		return t, nil, e
	}
	if _, e = s.Role(ctx, t.ProjectID, actor); e != nil {
		return Ticket{}, nil, ErrMissing
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT kind,actor,at,text,source FROM records WHERE ticket_id=? ORDER BY id", id)
	if e != nil {
		return t, nil, e
	}
	defer rows.Close()
	var out []Record
	for rows.Next() {
		var x Record
		var b string
		if e = rows.Scan(&x.Kind, &x.Actor, &x.At, &x.Text, &b); e != nil {
			return t, nil, e
		}
		if e = json.Unmarshal([]byte(b), &x.Source); e != nil {
			return t, nil, e
		}
		out = append(out, x)
	}
	return t, out, rows.Err()
}
func (s *Service) Update(ctx context.Context, actor string, id int64, status, priority string, assignee *string) error {
	t, _, e := s.Get(ctx, actor, id)
	if e != nil {
		return e
	}
	role, e := s.Role(ctx, t.ProjectID, actor)
	if e != nil {
		return e
	}
	if status != "" && (!has([]string{"todo", "in_progress", "done"}, status) || (role != "lead" && actor != t.Assignee)) {
		return ErrDenied
	}
	if (priority != "" || assignee != nil) && role != "lead" {
		return ErrDenied
	}
	if priority != "" && !has([]string{"P0", "P1", "P2", "P3"}, priority) {
		return ErrInvalid
	}
	if assignee != nil && *assignee != "" {
		if _, e = s.Role(ctx, t.ProjectID, *assignee); e != nil {
			return e
		}
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	t, e = scanTicket(tx.QueryRowContext(ctx, ticketSelect+" WHERE id=?", id))
	if e != nil {
		return e
	}
	if status != "" && role != "lead" && actor != t.Assignee {
		return ErrDenied
	}
	prev := []string{t.Status, t.Fields.Priority, t.Assignee}
	if status != "" {
		t.Status = status
	}
	if priority != "" {
		t.Fields.Priority = priority
	}
	if assignee != nil {
		t.Assignee = *assignee
	}
	after := []string{t.Status, t.Fields.Priority, t.Assignee}
	if encode(prev) == encode(after) {
		return nil
	}
	if _, e = tx.ExecContext(ctx, "UPDATE tickets SET status=?,fields=?,assignee=? WHERE id=?", t.Status, encode(t.Fields), t.Assignee, id); e != nil {
		return e
	}
	for i, k := range []string{"status", "priority", "assignee"} {
		if prev[i] != after[i] {
			if _, e = tx.ExecContext(ctx, "INSERT INTO records(ticket_id,kind,actor,at,text,source) VALUES(?,?,?,?,?,?)", id, k, actor, stamp(), encode(map[string]string{"before": prev[i], "after": after[i]}), "{}"); e != nil {
				return e
			}
		}
	}
	return tx.Commit()
}
func parts(v string) map[string]bool {
	var b []rune
	for _, x := range strings.ToLower(v) {
		if unicode.IsLetter(x) || unicode.IsDigit(x) {
			b = append(b, x)
		}
	}
	out := map[string]bool{}
	if len(b) == 1 {
		out[string(b)] = true
	}
	for i := 0; i+1 < len(b); i++ {
		out[string(b[i:i+2])] = true
	}
	return out
}
func (s *Service) Suggest(ctx context.Context, x Draft) ([]Ticket, error) {
	ts, e := s.List(ctx, x.Owner, x.ProjectID)
	if e != nil {
		return nil, e
	}
	a := parts(x.Fields.Title + " " + x.Fields.Description)
	var matches []Ticket
	var scores = map[int64]float64{}
	for _, t := range ts {
		if t.Status == "done" {
			continue
		}
		b := parts(t.Fields.Title + " " + t.Fields.Description)
		n := 0
		for k := range a {
			if b[k] {
				n++
			}
		}
		den := len(a) + len(b)
		score := 0.0
		if den > 0 {
			score = float64(2*n) / float64(den)
		}
		if score >= 0.52 || strings.EqualFold(x.Fields.Title, t.Fields.Title) {
			matches = append(matches, t)
			scores[t.ID] = score
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return scores[matches[i].ID] > scores[matches[j].ID] })
	if len(matches) > 3 {
		return matches[:3], nil
	}
	return matches, nil
}

func (s *Service) AuditIntake(ctx context.Context, event, actor, project string) error {
	_, e := s.DB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS intake_audit(event TEXT PRIMARY KEY,actor TEXT NOT NULL,project TEXT NOT NULL,at TEXT NOT NULL,kind TEXT NOT NULL)`)
	if e != nil {
		return e
	}
	_, e = s.DB.ExecContext(ctx, "INSERT OR IGNORE INTO intake_audit VALUES(?,?,?,?,?)", event, actor, project, stamp(), "suspicious_message")
	return e
}
