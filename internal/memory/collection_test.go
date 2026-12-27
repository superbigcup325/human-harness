package memory

import (
	"strings"
	"testing"
)

func TestSharedAudience(t *testing.T) {
	s, db, r := fixture(t)
	c := Config{Enabled: true, Collections: []Collection{{ID: "mobile", Owner: "a", Bindings: []Binding{{"a", true}, {"b", false}}}}}
	open := func() *Service {
		x, err := New(db, c, s.projects)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	s = open()
	confirm(t, s, r, "publish mobile use version tags")
	direct := Request{Tenant: "t", Project: "b", Actor: "lead", Chat: "dm", Direct: true}
	group := direct
	group.Chat = "gb"
	group.Direct = false
	if got := ask(t, s, direct, "show 1"); !strings.Contains(got, "version tags") || strings.Contains(got, "m1") {
		t.Fatal(got)
	}
	confirm(t, s, r, "edit 1 updated")
	if got := ask(t, s, direct, "history 1"); !strings.Contains(got, "version tags") || !strings.Contains(got, "共享 mobile") || strings.Contains(got, "m1") {
		t.Fatal(got)
	}
	c.Collections[0].Bindings[1].Group = true
	s = open()
	if got := ask(t, s, group, "show 1"); got != unavailable {
		t.Fatal(got)
	}
	confirm(t, s, r, "publish mobile shared")
	if got := ask(t, s, group, "show 2"); !strings.Contains(got, "shared") {
		t.Fatal(got)
	}
	if got := ask(t, s, group, "history 1"); got != unavailable {
		t.Fatal(got)
	}
	c.Collections = nil
	s = open()
	if got := ask(t, s, direct, "history 1"); got != unavailable {
		t.Fatal(got)
	}
	if got := ask(t, s, direct, "show 1"); got != unavailable {
		t.Fatal(got)
	}
}
