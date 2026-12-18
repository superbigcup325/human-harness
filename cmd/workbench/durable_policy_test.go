package main

import (
	"path/filepath"
	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"testing"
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
