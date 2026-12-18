package intake

import (
	"context"
	"path/filepath"
	"strings"
	"team-workbench-bot/internal/model"
	"team-workbench-bot/internal/workbenchapi"
	"testing"
)

func TestIntentToolCatalogSeparatesConversationCapabilities(t *testing.T) {
	tests := []struct {
		chat    string
		allowed []model.Intent
		choices int
	}{
		{"group", []model.Intent{model.IntentSummarize, model.IntentDraft, model.IntentClarify}, 2},
		{"p2p", []model.Intent{model.IntentDraft, model.IntentProjects, model.IntentAssignedWork, model.IntentClarify}, 0},
		{"unknown", nil, 0},
	}
	for _, tc := range tests {
		available := intentTools(tc.chat)
		if len(available) != len(tc.allowed) {
			t.Fatalf("%s has %d capabilities", tc.chat, len(available))
		}
		for _, id := range tc.allowed {
			if tool, ok := lookupIntentTool(tc.chat, id); !ok || tool.run == nil {
				t.Fatalf("%s missing %s", tc.chat, id)
			}
		}
		n := 0
		for _, x := range available {
			if x.choiceLabel != "" {
				n++
			}
		}
		if n != tc.choices {
			t.Fatalf("%s has %d choices", tc.chat, n)
		}
	}
}

type profileProvider struct {
	ops      []workbenchapi.Operation
	requests []workbenchapi.Request
}

func (p *profileProvider) Query(_ context.Context, op workbenchapi.Operation, r workbenchapi.Request) (workbenchapi.Result, error) {
	p.ops = append(p.ops, op)
	p.requests = append(p.requests, r)
	return workbenchapi.Result{
		Projects: []workbenchapi.Project{{ID: "work", Name: "Private visible project"}},
		Work:     []workbenchapi.Item{{ID: "8", Project: "work", Title: "Private assignment", Assignee: "owner", Status: "todo"}},
	}, nil
}

func TestNaturalIntentNeverCrossesConversationToolBoundary(t *testing.T) {
	allow := true
	im := &historyIM{replayIM: &replayIM{}}
	modelExtract := &predict{answer: completeDecision()}
	b, s := replayFixture(t, filepath.Join(t.TempDir(), "scopes.db"), im.replayIM, modelExtract, &allow)
	p := s.Projects["work"]
	p.SummaryHistory = true
	s.Projects["work"] = p
	classifier := &classifiedFixture{predict: modelExtract, want: model.IntentAssignedWork}
	provider := &profileProvider{}
	b.IM = im
	b.Model = classifier
	b.Queries = &WorkbenchQueries{Provider: provider, AppID: "app", ProjectIDs: []string{"work"}}
	group := sourceMessage()
	group.Text = "我今天有哪些任务？"
	if err := b.Message(t.Context(), group); err != nil || len(provider.ops) != 0 || len(im.messages) != 1 || !strings.Contains(im.messages[0], "私聊") {
		t.Fatal("group private query reached the provider", err, provider.ops, im.messages)
	}
	dm := group
	dm.ChatType = "p2p"
	dm.ChatID = "oc_private"
	dm.MessageID = "dm_work"
	dm.MentionOpenIDs = nil
	if err := b.Message(t.Context(), dm); err != nil || len(provider.ops) != 1 || provider.ops[0] != workbenchapi.Work || provider.requests[0].Subject.OpenID != "owner" || !strings.Contains(im.messages[len(im.messages)-1], "Private assignment") {
		t.Fatal("natural DM query did not reach the scoped provider", err, provider.requests, im.messages)
	}
	classifier.want = model.IntentProjects
	dm.MessageID = "dm_projects"
	dm.Text = "我能看哪些项目？"
	if err := b.Message(t.Context(), dm); err != nil || len(provider.ops) != 2 || provider.ops[1] != workbenchapi.Projects {
		t.Fatal("natural project query failed", err, provider.ops)
	}
	classifier.want = model.IntentSummarize
	dm.Text = "帮我总结一下某个群"
	dm.MessageID = "dm_summary"
	if err := b.Message(t.Context(), dm); err != nil || im.reads != 0 || !strings.Contains(im.messages[len(im.messages)-1], "项目群") {
		t.Fatal("private summary attempted group history", err, im.reads, im.messages)
	}
	classifier.want = model.IntentDraft
	dm.Text = "把那个导出问题记一下"
	dm.MessageID = "dm_draft"
	if err := b.Message(t.Context(), dm); err != nil || im.reads != 0 || len(im.cards) != 1 || im.cards[0].Title != "确认工单" {
		t.Fatal("DM draft pulled history, or lost confirmation", err, im.reads, im.cards)
	}
	result, err := s.List(t.Context(), "owner", "work")
	if err != nil || len(result) != 0 {
		t.Fatal("private draft created a ticket", result, err)
	}
}
