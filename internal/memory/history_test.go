package memory

import (
	"strings"
	"testing"
)

func TestHistory(t *testing.T) {
	s, _, r := fixture(t)
	confirm(t, s, r, "add decision original")
	r.Message = "m2"
	confirm(t, s, r, "edit 1 revised")
	r.Actor = "reader"
	got := ask(t, s, r, "history 1")
	if !strings.HasPrefix(got, "#1 v2 · 当前") || !strings.Contains(got, "m2\nrevised") || !strings.Contains(got, "#1 v1 · 历史") || !strings.Contains(got, "m1\noriginal") {
		t.Fatal(got)
	}
	for _, bad := range []Request{{Tenant: "t", Project: "b", Chat: "gb", Actor: "lead"}, {Tenant: "t", Project: "a", Chat: "dm", Actor: "lead", Direct: true}, {Tenant: "z", Project: "a", Chat: "ga", Actor: "lead"}} {
		if got := ask(t, s, bad, "history 1"); got != unavailable {
			t.Fatal(got)
		}
	}
	r.Actor = "lead"
	for range pageSize - 1 {
		confirm(t, s, r, "edit 1 later")
	}
	if got := ask(t, s, r, "history 1"); strings.Contains(got, "original") || !strings.Contains(got, "/memory history 1 2") {
		t.Fatal(got)
	}
	if got := ask(t, s, r, "history 1 2"); !strings.Contains(got, "original") || strings.Contains(got, "revised") {
		t.Fatal(got)
	}
	confirm(t, s, r, "delete 1")
	if got := ask(t, s, r, "history 1"); got != unavailable {
		t.Fatal(got)
	}
}

func TestResolveOpen(t *testing.T) {
	s, db, r := fixture(t)
	confirm(t, s, r, "add open question")
	reader := r
	reader.Actor = "reader"
	if got := ask(t, s, reader, "resolve 1 answer"); strings.Contains(got, "/memory confirm") {
		t.Fatal(got)
	}
	for _, cmd := range []string{"resolve 1", "resolve 1 until invalid answer"} {
		if got := ask(t, s, r, cmd); strings.Contains(got, "/memory confirm") {
			t.Fatal(got)
		}
	}
	p := ask(t, s, r, "resolve 1 answer")
	_, token, ok := strings.Cut(p, "/memory confirm ")
	if !ok || !strings.Contains(p, "question") || !strings.Contains(p, "转为决策") || !strings.Contains(p, "answer") {
		t.Fatal(p)
	}
	if !strings.Contains(ask(t, s, r, "list open"), "question") || ask(t, s, r, "find answer") != unavailable {
		t.Fatal("preview changed state")
	}
	confirm(t, s, r, "edit 1 clarified")
	if got := ask(t, s, r, "confirm "+token); !strings.Contains(got, "版本已变更") {
		t.Fatal(got)
	}
	confirm(t, s, r, "resolve 1 until 2099-01-01 answer")
	if got := ask(t, s, r, "find answer"); !strings.Contains(got, "#1 v3 · decision") {
		t.Fatal(got)
	}
	if ask(t, s, r, "list open") != unavailable || strings.Contains(ask(t, s, r, "resolve 1 again"), "/memory confirm") {
		t.Fatal("resolved twice")
	}
	confirm(t, s, r, "edit 1 until 2000-01-01 changed")
	s, err := New(db, s.cfg, s.projects)
	if err != nil {
		t.Fatal(err)
	}
	got := ask(t, s, reader, "history 1")
	for _, want := range []string{"v4 · 当前 · 已过期 · decision", "v3 · 历史 · decision", "v2 · 历史 · open", "v1 · 历史 · open", "question", "clarified", "answer"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	if ask(t, s, r, "find changed") != unavailable {
		t.Fatal("expired decision")
	}
}
