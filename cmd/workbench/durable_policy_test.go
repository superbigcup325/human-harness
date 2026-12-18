package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
)

func TestDurableAdmissionDoesNotQueueOrdinaryOrUnauthorizedGroupMessages(t *testing.T) {
	s, err := core.Open(filepath.Join(t.TempDir(), "lead.db"), []core.Project{{ID: "p", Name: "p", ChatID: "oc_test", Membership: "list", Members: []string{"ou_owner"}, ListenAll: true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	m := feishu.Message{ChatID: "oc_test", ChatType: "group", SenderOpenID: "ou_owner", Text: "regular discussion"}
	check := func(want bool) {
		t.Helper()
		got, e := durableAdmission(t.Context(), s, "ou_bot", nil, m)
		if e != nil || got != want {
			t.Fatalf("got %v %v want %v", got, e, want)
		}
	}
	check(false)
	m.MentionOpenIDs = []string{"ou_bot"}
	check(true)
	m.SenderOpenID = "ou_other"
	check(false)
	m.SenderOpenID = "ou_owner"
	m.ChatID = "oc_other"
	check(false)
	m.ChatType = "p2p"
	m.Text = "/ticket p pretend"
	check(true)
	m.Text = "/ticket another pretend"
	check(false)
}

func TestDurablePrivateMembershipOutageIsNotRevocation(t *testing.T) {
	outage := errors.New("membership lookup unavailable")
	s, err := core.Open(filepath.Join(t.TempDir(), "lead.db"), []core.Project{{ID: "p", Name: "p", ChatID: "oc_test", Membership: "chat"}}, func(context.Context, string, string) (bool, error) { return false, outage })
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	m := feishu.Message{ChatID: "oc_dm", ChatType: "p2p", SenderOpenID: "ou_member", Text: "/help"}
	if ok, err := durableAdmission(t.Context(), s, "ou_bot", nil, m); ok || !errors.Is(err, outage) {
		t.Fatalf("temporary membership failure lost: %v %v", ok, err)
	}
}

func TestInboxRequiresDedicatedKeyAndFile(t *testing.T) {
	t.Setenv("FEISHU_INBOX_KEY", "invalid")
	base := t.TempDir()
	c := Config{Database: filepath.Join(base, "work.db")}
	c.Feishu.InboxPath = filepath.Join(base, "inbox.db")
	if q, err := openInbox(c); err == nil {
		q.Close()
		t.Fatal("opened without a valid key")
	}
	t.Setenv("FEISHU_INBOX_KEY", strings.Repeat("ab", 32))
	if err := os.WriteFile(c.Database, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(c.Database, c.Feishu.InboxPath); err != nil {
		t.Fatal(err)
	}
	if q, err := openInbox(c); err == nil {
		q.Close()
		t.Fatal("accepted the workbench DB under a duplicate path")
	}
	if err := os.Remove(c.Feishu.InboxPath); err != nil {
		t.Fatal(err)
	}
	q, err := openInbox(c)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
}
