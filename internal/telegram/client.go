// Package telegram connects private Telegram chats to the local ticket service.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"team-workbench-bot/internal/core"
)

type Bot struct {
	service      core.Workbench
	id, endpoint string
	client       *http.Client
}

var tokenPattern = regexp.MustCompile(`^([1-9][0-9]*):[a-zA-Z0-9_-]+$`)

func New(token string, service core.Workbench) (*Bot, error) {
	parts := tokenPattern.FindStringSubmatch(token)
	if parts == nil {
		return nil, errors.New("请配置有效的 TELEGRAM_BOT_TOKEN")
	}
	return &Bot{service: service, id: parts[1], endpoint: "https://api.telegram.org/bot" + token + "/",
		client: &http.Client{Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type user struct {
	ID  int64
	Bot bool `json:"is_bot"`
}
type message struct {
	ID   int64 `json:"message_id"`
	From user
	Chat struct {
		ID   int64
		Type string
	}
	Text string
}
type callback struct {
	ID, Data string
	From     user
	Message  message
}
type update struct {
	ID       int64 `json:"update_id"`
	Message  *message
	Callback *callback `json:"callback_query"`
}

// Transport errors can include the token-bearing URL. Never propagate it.
func (b *Bot) call(ctx context.Context, method string, payload any, result any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint+method, bytes.NewReader(data))
	if err != nil {
		return errors.New("invalid Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := b.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("Telegram %s transport failure", method)
	}
	defer resp.Body.Close()
	var envelope struct {
		OK     bool
		Result json.RawMessage
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&envelope) != nil || !envelope.OK {
		return fmt.Errorf("Telegram %s failed (HTTP %d)", method, resp.StatusCode)
	}
	if result != nil && json.Unmarshal(envelope.Result, result) != nil {
		return errors.New("invalid Telegram result")
	}
	return nil
}

func (b *Bot) Run(ctx context.Context) error {
	var offset int64
	failures := 0
	for ctx.Err() == nil {
		var batch []update
		err := b.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 25, "limit": 10, "allowed_updates": []string{"message", "callback_query"}}, &batch)
		if err != nil {
			failures++
			if failures >= 6 {
				return err
			}
			slog.Warn("telegram_poll_failed", "error", err)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second << (failures - 1)):
			}
			continue
		}
		failures = 0
		for _, u := range batch {
			if err := b.handle(ctx, u); err != nil {
				slog.Warn("telegram_reply_failed", "error", err)
			}
			offset = u.ID + 1
		}
	}
	return ctx.Err()
}
