package memory

import (
	"context"
	"strings"
	"testing"
	"time"

	"team-workbench-bot/internal/core"
)

func fixture(t *testing.T) (*Service, *core.Service, Request) {
	t.Helper()
	db, err := core.Open(":memory:", []core.Project{
		{ID: "a", Name: "A", ChatID: "ga", Membership: "list", Leads: []string{"lead"}, Members: []string{"reader"}},
		{ID: "b", Name: "B", ChatID: "gb", Membership: "list", Leads: []string{"lead"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.DB.Close() })
	s, err := New(db, Config{Enabled: true}, map[string]Policy{"a": {Enabled: true}, "b": {Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, Request{Tenant: "t", Actor: "lead", Project: "a", Chat: "ga", Message: "m1"}
}
func ask(t *testing.T, s *Service, r Request, cmd string) string {
	t.Helper()
	out, err := s.Execute(context.Background(), r, cmd)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func confirm(t *testing.T, s *Service, r Request, cmd string) string {
	t.Helper()
	p := ask(t, s, r, cmd)
	_, c, ok := strings.Cut(p, "/memory confirm ")
	if !ok {
		t.Fatal(p)
	}
	return ask(t, s, r, "confirm "+c)
}
func TestProjectDecision(t *testing.T) {
	s, db, r := fixture(t)
	preview := ask(t, s, r, "add decision 分配只查绑定工作台")
	if strings.Contains(ask(t, s, r, "find 分配"), "绑定") {
		t.Fatal("unconfirmed")
	}
	_, token, ok := strings.Cut(preview, "/memory confirm ")
	if !ok {
		t.Fatal(preview)
	}
	other := r
	other.Actor = "reader"
	ask(t, s, other, "confirm "+token)
	if strings.Contains(ask(t, s, r, "find 分配"), "绑定") {
		t.Fatal("wrong actor")
	}
	ask(t, s, r, "confirm "+token)
	if got := ask(t, s, other, "find 分配"); !strings.Contains(got, "绑定") || !strings.Contains(got, "m1") {
		t.Fatal(got)
	}
	for _, bad := range []Request{{Tenant: "t", Project: "b", Chat: "gb", Actor: "lead"}, {Tenant: "t", Project: "a", Chat: "dm", Direct: true, Actor: "lead"}, {Tenant: "z", Project: "a", Chat: "ga", Actor: "lead"}} {
		if strings.Contains(ask(t, s, bad, "show 1"), "绑定") {
			t.Fatal(bad)
		}
	}
	delete(db.Projects, "a")
	if strings.Contains(ask(t, s, r, "show 1"), "绑定") {
		t.Fatal("revoked")
	}
}
func TestRevision(t *testing.T) {
	s, _, r := fixture(t)
	confirm(t, s, r, "add decision old")
	_, token, _ := strings.Cut(ask(t, s, r, "delete 1"), "/memory confirm ")
	confirm(t, s, r, "edit 1 new")
	ask(t, s, r, "confirm "+token)
	if got := ask(t, s, r, "show 1"); !strings.Contains(got, "new") || strings.Contains(got, "old") {
		t.Fatal(got)
	}
	confirm(t, s, r, "delete 1")
	var n int
	if err := s.db.DB.QueryRow("SELECT count(*) FROM memory_versions").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestPolicyAndRevocation(t *testing.T) {
	s, db, r := fixture(t)
	confirm(t, s, r, "add decision default")
	p := db.Projects["a"]
	p.Members = nil
	db.Projects["a"] = p
	reader := r
	reader.Actor = "reader"
	if got := ask(t, s, reader, "show 1"); got != unavailable {
		t.Fatal(got)
	}
	s.projects["a"] = Policy{Enabled: true, Overrides: map[string]string{"group.lookup": "off"}}
	if got := ask(t, s, r, "edit 1 replacement"); strings.Contains(got, "default") {
		t.Fatal(got)
	}
}

func TestPreviewBoundary(t *testing.T) {
	s, db, r := fixture(t)
	if out := ask(t, s, r, "add decision "+strings.Repeat("字", 501)); out != usage {
		t.Fatal(out)
	}
	_, token, _ := strings.Cut(ask(t, s, r, "add decision "+strings.Repeat("字", 500)), "/memory confirm ")
	if token == "" {
		t.Fatal("missing preview")
	}
	p := db.Projects["a"]
	p.Leads = nil
	db.Projects["a"] = p
	if out := ask(t, s, r, "confirm "+token); out != unavailable {
		t.Fatal(out)
	}
	p.Leads = []string{"lead"}
	db.Projects["a"] = p
	s.pending.Lock()
	x := s.pending.items[token]
	x.Expires = time.Time{}
	s.pending.items[token] = x
	s.pending.Unlock()
	if got := ask(t, s, r, "confirm "+token); !strings.Contains(got, "失效") {
		t.Fatal(got)
	}
	if got := ask(t, s, r, "list decision"); got != unavailable {
		t.Fatal(got)
	}
}
