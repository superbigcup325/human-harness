package main

import (
	"context"
	"errors"
	"slices"
	"strings"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
)

// Check before storing content, then again before dispatch after any queue delay.
func durableAdmission(ctx context.Context, s *core.Service, botID string, lab *directLab, m feishu.Message) (bool, error) {
	if lab != nil && !allowsLabMessage(*lab, m) {
		return false, nil
	}
	allow := func(id string) (bool, error) {
		if _, err := s.Role(ctx, id, m.SenderOpenID); err != nil {
			if errors.Is(err, core.ErrDenied) || errors.Is(err, core.ErrMissing) {
				return false, nil
			}
			return false, err
		}
		return true, nil
	}
	linked := func(project string) (bool, error) {
		for _, id := range []string{m.ReplyToID, m.RootID} {
			if id == "" {
				continue
			}
			d, err := s.Linked(ctx, m.ChatID, m.SenderOpenID, id)
			if errors.Is(err, core.ErrMissing) {
				continue
			}
			if errors.Is(err, core.ErrDenied) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			if d.TicketID == 0 && (project == "" || d.ProjectID == project) {
				return allow(d.ProjectID)
			}
		}
		return false, nil
	}
	switch m.ChatType {
	case "group":
		p, ok := s.ProjectForChat(m.ChatID)
		if !ok {
			return false, nil
		}
		if botID != "" && slices.Contains(m.MentionOpenIDs, botID) {
			return allow(p.ID)
		}
		return linked(p.ID)
	case "p2p":
		t := strings.Fields(m.Text)
		if len(t) >= 2 && t[0] == "/ticket" {
			return allow(t[1])
		}
		// Direct messages are already explicit: any accessible project permits the
		// bot to answer project selection, help, and read-only query routing.
		return len(s.Visible(ctx, m.SenderOpenID)) > 0, nil
	}
	return false, nil
}
