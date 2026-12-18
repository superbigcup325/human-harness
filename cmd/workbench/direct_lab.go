package main

import (
	"context"
	"strings"

	"team-workbench-bot/internal/feishu"
)

type directLab struct {
	Chat    string `json:"chat_id"`
	Owner   string `json:"owner_open_id"`
	Project string `json:"project_id"`
}

// restrictLab is used only by the explicit local test profile. Group traffic
// and unsolicited private messages never reach the workbench or a model.
func restrictLab(h feishu.Handlers, b directLab) feishu.Handlers {
	return feishu.Handlers{
		Message: func(ctx context.Context, m feishu.Message) error {
			if h.Message == nil || m.ChatType != "p2p" || m.ChatID != b.Chat || m.SenderOpenID != b.Owner || !strings.HasPrefix(strings.TrimSpace(m.Text), "/ticket "+b.Project+" ") {
				return nil
			}
			return h.Message(ctx, m)
		},
		Card: func(ctx context.Context, m feishu.CardAction) (string, error) {
			if h.Card == nil || m.ChatID != b.Chat || m.OperatorOpenID != b.Owner {
				return "", nil
			}
			return h.Card(ctx, m)
		},
	}
}
