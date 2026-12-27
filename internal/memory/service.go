// Package memory stores user-confirmed facts separately from discussion summaries.
package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"team-workbench-bot/internal/core"
)

type Config struct {
	Collections []Collection      `json:"collections"`
	Enabled     bool              `json:"enabled"`
	Defaults    map[string]string `json:"defaults"`
}
type Policy struct {
	Enabled   bool              `json:"enabled"`
	Overrides map[string]string `json:"overrides"`
}

// Request is constructed from authenticated transport fields, never by a model.
type Request struct {
	Tenant, Actor, Project, Chat, Message string
	Direct                                bool
}
type Service struct {
	db       *core.Service
	cfg      Config
	projects map[string]Policy
	pending  previews
}

var actions = map[string]string{"group.lookup": "read", "direct.lookup": "read", "group.record": "preview", "group.discussion": "suggest", "group.ticket_draft": "cite"}

func check(settings map[string]string) error {
	for scene, value := range settings {
		if actions[scene] == "" || value != "off" && value != actions[scene] {
			return fmt.Errorf("invalid memory action for %q", scene)
		}
	}
	return nil
}
func New(db *core.Service, c Config, projects map[string]Policy) (*Service, error) {
	if err := check(c.Defaults); err != nil {
		return nil, err
	}
	for id, p := range projects {
		if _, ok := db.Project(id); !ok {
			return nil, fmt.Errorf("unknown memory project %q", id)
		}
		if err := check(p.Overrides); err != nil {
			return nil, err
		}
	}
	if err := validateCollections(db, c.Collections); err != nil {
		return nil, err
	}
	if !c.Enabled {
		return nil, nil
	}
	if _, err := db.DB.Exec(schema + structuredSchema); err != nil {
		return nil, err
	}
	return &Service{db: db, cfg: c, projects: projects}, nil
}
func (s *Service) Enabled(project, scene string) bool {
	if s == nil || !s.projects[project].Enabled {
		return false
	}
	v := s.projects[project].Overrides[scene]
	if v == "" {
		v = s.cfg.Defaults[scene]
	}
	if v == "" {
		return scene == "group.lookup" || scene == "direct.lookup" || scene == "group.record"
	}
	return v != "off"
}

const unavailable = "没有可用的记忆或无权访问。"

func (s *Service) role(ctx context.Context, r Request) string {
	if s == nil || !s.projects[r.Project].Enabled || r.Tenant == "" || r.Chat == "" {
		return ""
	}
	if !r.Direct {
		p, ok := s.db.ProjectForChat(r.Chat)
		if !ok || p.ID != r.Project {
			return ""
		}
	}
	role, err := s.db.Role(ctx, r.Project, r.Actor)
	if err != nil {
		return ""
	}
	return role
}
func (s *Service) Execute(ctx context.Context, r Request, command string) (string, error) {
	role := s.role(ctx, r)
	if role == "" {
		return unavailable, nil
	}
	verb, arg := split(command)
	switch verb {
	case "data", "items", "find", "list", "show", "history":
		scene := "group.lookup"
		if r.Direct {
			scene = "direct.lookup"
		}
		if !s.Enabled(r.Project, scene) {
			return unavailable, nil
		}
		out, err := s.read(ctx, r, verb, arg)
		if s.role(ctx, r) == "" {
			return unavailable, nil
		}
		return out, err
	case "publish", "add", "confirm", "edit", "resolve", "delete":
		if role != "lead" || r.Direct || !s.Enabled(r.Project, "group.record") || r.Message == "" {
			return "请由项目负责人在绑定群内确认记录。", nil
		}
		if verb == "confirm" {
			return s.commit(ctx, r, arg)
		}
		if verb == "publish" {
			return s.publish(r, arg), nil
		}
		if verb != "add" {
			if !s.Enabled(r.Project, "group.lookup") {
				return unavailable, nil
			}
			return s.revise(ctx, r, verb, arg)
		}
		kind, body := split(arg)
		if !valid(kind, body) {
			return usage, nil
		}
		return s.preview(r, change{Kind: kind, Body: body, Audience: []string{scope(r)}}), nil
	}
	return usage, nil
}
func split(text string) (string, string) {
	a, b, _ := strings.Cut(strings.TrimSpace(text), " ")
	return a, strings.TrimSpace(b)
}
func (r Request) commandPrefix() string {
	if r.Direct {
		return "/memory " + r.Project + " "
	}
	return "/memory "
}

func scope(r Request) string {
	chat := r.Chat
	if r.Direct {
		chat = ""
	}
	data, _ := json.Marshal([]string{r.Project, chat})
	return string(data)
}

// AI-GENERATED initial message budgets. Keep previews and pages bounded.
const bodyLimit = 500
const pageSize = 10

const usage = "用法：/memory find 关键词、list 类型 [早于编号]、show 编号、history 编号 [早于版本号]、add decision|knowledge|open|item|data 正文、edit 编号 新正文、resolve 编号 决策正文、delete 编号"

func valid(kind, body string) bool {
	if body == "" || len([]rune(body)) > bodyLimit {
		return false
	}
	switch kind {
	case "decision", "knowledge":
		_, ok := expiry(body)
		return ok
	case "open":
		return true
	case "data":
		_, ok := parseSnapshot(body)
		return ok
	case "item":
		_, ok := parseItem(body)
		return ok
	}
	return false
}

const schema = `
CREATE TABLE IF NOT EXISTS memory_entries(
 id INTEGER PRIMARY KEY AUTOINCREMENT, tenant TEXT NOT NULL, owner TEXT NOT NULL, origin TEXT NOT NULL,
 kind TEXT NOT NULL, audience TEXT NOT NULL, revision INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS memory_versions(
 entry INTEGER REFERENCES memory_entries(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL, body TEXT NOT NULL, source TEXT NOT NULL, actor TEXT NOT NULL,
 recorded TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, PRIMARY KEY(entry,revision));
CREATE TABLE IF NOT EXISTS memory_resolutions(
 entry INTEGER PRIMARY KEY, revision INTEGER NOT NULL,
 FOREIGN KEY(entry,revision) REFERENCES memory_versions(entry,revision) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS memory_publications(
 entry INTEGER PRIMARY KEY REFERENCES memory_entries(id) ON DELETE CASCADE, collection TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS memory_tenant ON memory_entries(tenant,kind);
`
const current = ` FROM memory_entries e JOIN memory_versions v ON e.id=v.entry AND e.revision=v.revision
 LEFT JOIN memory_expiry expiry ON expiry.entry=e.id AND expiry.revision=e.revision
 LEFT JOIN memory_publications pub ON pub.entry=e.id
 WHERE e.tenant=? AND (pub.entry IS NULL OR EXISTS(SELECT 1 FROM json_each(?) WHERE key=pub.collection AND value=e.owner))
 AND EXISTS(SELECT 1 FROM json_each(e.audience) WHERE value=?)`

func (s *Service) read(ctx context.Context, r Request, verb, arg string) (string, error) {
	if verb == "history" {
		return s.history(ctx, r, arg)
	}
	if verb == "data" {
		return s.data(ctx, r, arg)
	}
	if verb == "items" {
		return s.items(ctx, r, arg)
	}
	q := `SELECT e.id,e.revision,
 CASE WHEN expiry.last_day<date('now') THEN '已过期 '||e.kind ELSE e.kind END,
 v.body,CASE WHEN pub.entry IS NOT NULL THEN '共享 '||pub.collection||' '||v.recorded
 WHEN e.origin=? AND e.owner=? THEN v.source ELSE v.recorded END` + current
	args := []any{r.Chat, r.Project, r.Tenant, s.allowed(r), scope(r)}
	if arg == "" {
		return usage, nil
	}
	if verb != "show" {
		q += " AND (expiry.last_day IS NULL OR expiry.last_day>=date('now'))"
	}
	switch verb {
	case "find", "reference":
		terms, _ := json.Marshal(strings.Fields(arg))
		arg = string(terms)
		q += " AND e.kind IN ('decision','knowledge') AND NOT EXISTS (SELECT 1 FROM json_each(?) WHERE instr(lower(v.body),lower(value))=0)"
	case "show":
		q += " AND e.id=?"
	case "list":
		kind, cursor := split(arg)
		arg = kind
		if cursor != "" {
			before, err := strconv.ParseInt(cursor, 10, 64)
			if err != nil || before <= 0 {
				return usage, nil
			}
			q += " AND e.id<?"
			args = append(args, before)
		}
		q += " AND e.kind=?"
	}
	args = append(args, arg)
	rows, err := s.db.DB.QueryContext(ctx, q+" ORDER BY e.kind,e.id DESC LIMIT ?", append(args, pageSize+1)...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var lines []string
	var last int64
	for rows.Next() {
		var id, rev int64
		var kind, body, ref string
		if err = rows.Scan(&id, &rev, &kind, &body, &ref); err != nil {
			return "", err
		}
		if len(lines) == pageSize {
			if verb == "list" {
				lines = append(lines, fmt.Sprintf("下一页：%slist %s %d", r.commandPrefix(), arg, last))
			} else {
				lines = append(lines, "还有更多结果，请缩小查询范围。")
			}
			break
		}
		last = id
		lines = append(lines, fmt.Sprintf("#%d v%d · %s · 来源 %s\n%s", id, rev, kind, ref, body))
		if verb == "reference" {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return unavailable, nil
	}
	return strings.Join(lines, "\n"), nil
}

func (s *Service) revise(ctx context.Context, r Request, verb, arg string) (string, error) {
	id, body := split(arg)
	c := change{Delete: verb == "delete", Body: body}
	var audience string
	err := s.db.DB.QueryRowContext(ctx, "SELECT e.id,e.revision,e.kind,v.body,coalesce(pub.collection,''),e.audience"+current+" AND e.owner=? AND e.origin=? AND e.id=?", r.Tenant, s.allowed(r), scope(r), r.Project, r.Chat, id).Scan(&c.ID, &c.Revision, &c.Kind, &c.Before, &c.Collection, &audience)
	if err == sql.ErrNoRows {
		return unavailable, nil
	}
	if err != nil {
		return "", err
	}
	if err = json.Unmarshal([]byte(audience), &c.Audience); err != nil {
		return "", err
	}
	if verb == "resolve" {
		if c.Kind != "open" {
			return "只有待定事项可以转为决策。", nil
		}
		c.Resolve = true
		c.Kind = "decision"
	}
	if c.Delete && body != "" || !c.Delete && !valid(c.Kind, body) {
		return usage, nil
	}
	return s.preview(r, c), nil
}

func (s *Service) Reference(ctx context.Context, r Request, title string) string {
	if !s.Enabled(r.Project, "group.ticket_draft") || r.Direct || strings.TrimSpace(title) == "" {
		return ""
	}
	if !s.Enabled(r.Project, "group.lookup") || s.role(ctx, r) == "" {
		return ""
	}
	out, err := s.read(ctx, r, "reference", title)
	if err != nil || out == unavailable || s.role(ctx, r) == "" {
		return ""
	}
	return out
}
