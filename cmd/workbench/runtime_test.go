package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWebWorkbenchRequiresExplicitOptIn(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	base := `{"tenant":"test","feishu":{"app_id":"cli_fake","enable_bot":true,"bot_open_id":"ou_fake"},"projects":[{"id":"p","name":"P","membership":"list"}]`
	for _, tc := range []struct {
		extra   string
		want    bool
		invalid bool
	}{
		{"", false, false},
		{`,"public_url":"https://existing.example.invalid"`, false, false},
		{`,"web":{"enabled":true}`, false, true},
		{`,"web":{"enabled":true},"public_url":"https://existing.example.invalid/"`, true, false},
	} {
		if err := os.WriteFile(p, []byte(base+tc.extra+"}"), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := load(p)
		if (err != nil) != tc.invalid || (err == nil && ((got.enabledWebURL() != "") != tc.want)) {
			t.Fatalf("config %q got enabled URL %q, err %v", tc.extra, got.enabledWebURL(), err)
		}
	}
}

func TestBotOnlyRuntimeDoesNotNeedAWebListener(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	completed := make(chan struct{})
	err := serveComponents(ctx, nil, func(ctx context.Context) error {
		cancel()
		<-ctx.Done()
		close(completed)
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-completed:
	default:
		t.Fatal("bot was not started")
	}
}

func TestOptInWebRuntimeServesHTTP(t *testing.T) {
	reserved, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := reserved.Addr().String()
	_ = reserved.Close()
	srv := &http.Server{Addr: address, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- serveComponents(ctx, srv, nil) }()
	hc := &http.Client{Timeout: 250 * time.Millisecond}
	deadline := time.Now().Add(2 * time.Second)
	for {
		res, e := hc.Get("http://" + address + "/healthz")
		if e == nil {
			body, _ := io.ReadAll(res.Body)
			_ = res.Body.Close()
			if res.StatusCode != 200 || strings.TrimSpace(string(body)) != "ok" {
				t.Fatal("unexpected health response")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("listener did not become available", e)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if e := <-result; e != nil {
		t.Fatal(e)
	}
}
