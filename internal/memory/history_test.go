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
