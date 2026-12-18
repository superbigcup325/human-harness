package main

import (
	"context"
	"slices"
	"strings"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/intake"
)

type directLab struct {
	Chat        string `json:"chat_id"`
	Owner       string `json:"owner_open_id"`
	Project     string `json:"project_id"`
	AllowIntent bool   `json:"natural_intents"`
	Group       *struct {
		Chat    string `json:"chat_id"`
		Project string `json:"project_id"`
	} `json:"test_group"`
	Bot string `json:"-"`
}

// restrictLab admits only explicit test commands from the paired owner.
// The optional test group requires real Feishu mention metadata.
func restrictLab(h feishu.Handlers, b directLab) feishu.Handlers {
	return feishu.Handlers{
		Message: func(ctx context.Context, m feishu.Message) error {
			if h.Message == nil || !allowsLabMessage(b, m) {
				return nil
			}
			return h.Message(ctx, m)
		},

		Card: func(ctx context.Context, m feishu.CardAction) (string, error) {
			if h.Card == nil || (m.ChatID != b.Chat && (b.Group == nil || m.ChatID != b.Group.Chat)) || m.OperatorOpenID != b.Owner {
				return "", nil
			}
			return h.Card(ctx, m)
		},
	}
}

func allowsLabMessage(b directLab, m feishu.Message) bool {
	if m.SenderOpenID != b.Owner {
		return false
	}
	text := strings.TrimSpace(m.Text)
	natural := b.AllowIntent && text != "" && !strings.HasPrefix(text, "/")
	dm := m.ChatType == "p2p" && m.ChatID == b.Chat && (strings.HasPrefix(text, "/ticket "+b.Project+" ") || text == "/help" || natural)
	group := b.Group != nil && b.Bot != "" && m.ChatType == "group" && m.ChatID == b.Group.Chat && slices.Contains(m.MentionOpenIDs, b.Bot) &&
		(strings.HasPrefix(text, "/ticket ") || text == "/work" || text == "/projects" || text == "/help" || intake.IsDiscussionCommand(text) || natural)
	return dm || group
}

func validateLabProjects(b directLab, projects []core.Project) bool {
	expected := map[string]string{b.Project: ""}
	if b.Group != nil {
		if b.Group.Project == b.Project || b.Group.Chat == b.Chat || !strings.HasPrefix(b.Group.Chat, "oc_") {
			return false
		}
		expected[b.Group.Project] = b.Group.Chat
	}
	if len(projects) != len(expected) {
		return false
	}
	for _, p := range projects {
		chat, ok := expected[p.ID]
		if !ok || p.ChatID != chat || p.Membership != "list" || len(p.Members) != 1 || p.Members[0] != b.Owner || p.ListenAll {
			return false
		}
		delete(expected, p.ID)
	}
	return len(expected) == 0
}
