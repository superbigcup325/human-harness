package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

func (c Config) enabledWebURL() string {
	if !c.Web.Enabled {
		return ""
	}
	return strings.TrimRight(c.PublicURL, "/")
}

func serveComponents(ctx context.Context, web *http.Server, bots ...func(context.Context) error) error {
	var workers sync.WaitGroup
	count := 0
	for _, bot := range bots {
		if bot != nil {
			count++
		}
	}
	if web == nil && count == 0 {
		return errors.New("no runtime component enabled")
	}
	life, stop := context.WithCancel(ctx)
	defer stop()
	results := make(chan error, count+1)
	if web != nil {
		go func() {
			slog.Info("http_listening", "address", web.Addr)
			results <- web.ListenAndServe()
		}()
	}
	botDone := make(chan struct{})
	for _, runBot := range bots {
		if runBot != nil {
			workers.Add(1)
			go func() { defer workers.Done(); results <- runBot(life) }()
		}
	}
	go func() { workers.Wait(); close(botDone) }()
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
	if count > 0 {
		select {
		case <-botDone:
		case <-time.After(3 * time.Second):
			slog.Warn("bot_worker_shutdown_timeout")
		}
	}
	return result
}
