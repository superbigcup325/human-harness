package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

func (c Config) enabledWebURL() string {
	if !c.Web.Enabled {
		return ""
	}
	return strings.TrimRight(c.PublicURL, "/")
}

func serveComponents(ctx context.Context, web *http.Server, runBot func(context.Context) error) error {
	if web == nil && runBot == nil {
		return errors.New("no runtime component enabled")
	}
	life, stop := context.WithCancel(ctx)
	defer stop()
	results := make(chan error, 2)
	if web != nil {
		go func() {
			slog.Info("http_listening", "address", web.Addr)
			results <- web.ListenAndServe()
		}()
	}
	var botDone chan struct{}
	if runBot != nil {
		botDone = make(chan struct{})
		go func() { defer close(botDone); results <- runBot(life) }()
	}
	var result error
	select {
	case <-ctx.Done():
	case result = <-results:
		if errors.Is(result, http.ErrServerClosed) || errors.Is(result, context.Canceled) {
			result = nil
		}
	}
	stop()
	if web != nil {
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		err := web.Shutdown(shutdown)
		cancel()
		if err != nil {
			_ = web.Close()
			result = errors.Join(result, err)
		}
	}
	if botDone != nil {
		select {
		case <-botDone:
		case <-time.After(3 * time.Second):
			slog.Warn("feishu_worker_shutdown_timeout")
		}
	}
	return result
}
