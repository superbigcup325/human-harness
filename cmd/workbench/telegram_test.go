package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTelegramOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"telegram":{"enable_bot":true},"projects":[{"id":"demo","name":"Demo","membership":"list"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := load(path)
	if err != nil || !c.Telegram.EnableBot || c.Web.Enabled || c.Feishu.EnableBot {
		t.Fatal(err)
	}
}
func TestStopSiblingBot(t *testing.T) {
	stopped := make(chan struct{})
	failure := errors.New("poll failed")
	err := serveComponents(context.Background(), nil, func(ctx context.Context) error { <-ctx.Done(); close(stopped); return ctx.Err() }, func(context.Context) error { return failure })
	if err != failure {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	default:
		t.Fatal("sibling still running")
	}
}
