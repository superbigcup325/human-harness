package core

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

var complete = Fields{Title: "修复导出", Description: "点击导出后无响应", Priority: "P2", Due: "不限", Acceptance: "点击导出后获得文件"}

func fixture(t *testing.T) (*Service, *bool) {
	t.Helper()
	allowed := true
	cfg := []Project{{ID: "a", Name: "A", Membership: "list", Members: []string{"member", "worker"}, Leads: []string{"lead"}}, {ID: "b", Name: "B", Membership: "list", Members: []string{"other"}}, {ID: "c", Name: "C", Membership: "chat", ChatID: "group", Members: []string{"direct"}}}
	s, e := Open(filepath.Join(t.TempDir(), "test.db"), cfg, func(_ context.Context, chat, who string) (bool, error) {
		return allowed && chat == "group" && who == "member", nil
	})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.DB.Close() })
	return s, &allowed
}
func TestDraftConfirmationAndDedup(t *testing.T) {
	ctx := context.Background()
	s, _ := fixture(t)
	x, e := s.Begin(ctx, "member", "a", Source{Platform: "feishu", ChatID: "chat", MessageID: "msg"}, Fields{Title: "修复导出"}, "e1")
	if e != nil {
		t.Fatal(e)
	}
	if xs, _ := s.List(ctx, "member", "a"); len(xs) != 0 {
		t.Fatal("draft created ticket")
	}
	if _, e = s.Confirm(ctx, "member", x.ID, 0, x.Revision); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	if _, e = s.Confirm(ctx, "worker", x.ID, 0, x.Revision); !errors.Is(e, ErrMissing) {
		t.Fatal(e)
	}
	if x, e = s.Edit(ctx, x.ID, "member", complete); e != nil {
		t.Fatal(e)
	}
	var w sync.WaitGroup
	n := make(chan int64, 8)
	for i := 0; i < 8; i++ {
		w.Go(func() {
			id, e := s.Confirm(ctx, "member", x.ID, 0, x.Revision)
			if e != nil {
				t.Error(e)
			}
			n <- id
		})
	}
	w.Wait()
	close(n)
	for id := range n {
		if id != 1 {
			t.Fatalf("id=%d", id)
		}
	}
	draft, e := s.Begin(ctx, "member", "a", Source{}, complete, "e1")
	if e != nil || draft.ID != x.ID {
		t.Fatalf("replayed event: %#v %v", draft, e)
	}
	draft, e = s.Begin(ctx, "worker", "a", Source{Platform: "feishu", MessageID: "dup"}, complete, "e2")
	if e != nil {
		t.Fatal(e)
	}
	m, e := s.Suggest(ctx, draft)
	if e != nil || len(m) != 1 {
		t.Fatalf("suggestions %#v %v", m, e)
	}
	if _, e = s.Confirm(ctx, "worker", draft.ID, 1, draft.Revision); e != nil {
		t.Fatal(e)
	}
	_, log, e := s.Get(ctx, "member", 1)
	if e != nil || len(log) != 2 || log[1].Kind != "append" || log[1].Source.MessageID != "dup" {
		t.Fatalf("log %#v %v", log, e)
	}
	if _, _, e = s.Get(ctx, "other", 1); !errors.Is(e, ErrMissing) {
		t.Fatal(e)
	}
}
func TestRolesAndRevocation(t *testing.T) {
	ctx := context.Background()
	s, allowed := fixture(t)
	if _, e := s.Role(ctx, "c", "member"); e != nil {
		t.Fatal(e)
	}
	*allowed = false
	if _, e := s.Role(ctx, "c", "member"); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	if _, e := s.Role(ctx, "c", "direct"); e != nil {
		t.Fatal(e)
	}
	x, e := s.Begin(ctx, "member", "a", Source{}, complete, "")
	if e != nil {
		t.Fatal(e)
	}
	id, e := s.Confirm(ctx, "member", x.ID, 0, x.Revision)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Update(ctx, "member", id, "done", "", nil); !errors.Is(e, ErrDenied) {
		t.Fatal(e)
	}
	worker := "worker"
	if e = s.Update(ctx, "lead", id, "", "P1", &worker); e != nil {
		t.Fatal(e)
	}
	if e = s.Update(ctx, "worker", id, "done", "", nil); e != nil {
		t.Fatal(e)
	}
	ticket, log, e := s.Get(ctx, "member", id)
	if e != nil || ticket.Status != "done" || ticket.Fields.Priority != "P1" || len(log) != 4 {
		t.Fatalf("%#v %#v %v", ticket, log, e)
	}
}
