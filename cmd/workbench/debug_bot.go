package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/intake"
	"team-workbench-bot/internal/model"
)

const (
	debugTenant   = "debug-tenant"
	debugApp      = "debug-app"
	debugBot      = "ou_debug_bot"
	debugMember   = "ou_debug_user"
	debugOutsider = "ou_debug_outsider"
)

type debugRequest struct {
	ID         string           `json:"id,omitempty"`
	Chat       string           `json:"chat"`
	Project    string           `json:"project,omitempty"`
	Actor      string           `json:"actor,omitempty"`
	Text       string           `json:"text"`
	MentionBot bool             `json:"mention_bot,omitempty"`
	Intent     model.Intent     `json:"intent,omitempty"`
	Draft      *core.Fields     `json:"draft,omitempty"`
	History    []string         `json:"history,omitempty"`
	Selection  *model.Selection `json:"selection,omitempty"`
}

type debugOutput struct {
	Kind        string       `json:"kind"`
	Destination string       `json:"destination"`
	Text        string       `json:"text,omitempty"`
	Card        *feishu.Card `json:"card,omitempty"`
}

type debugCapture struct {
	request debugRequest
	outputs []debugOutput
}
type captureKey struct{}

func debugCaptureFrom(ctx context.Context) *debugCapture {
	c, _ := ctx.Value(captureKey{}).(*debugCapture)
	return c
}

// The debug transport cannot reach Feishu. All output and model decisions are
// scoped to the request; a fixture cannot modify another request's output.
type debugTransport struct{}

func (debugTransport) SendText(ctx context.Context, dest, text string) error {
	c := debugCaptureFrom(ctx)
	if c == nil {
		return errors.New("debug capture is missing")
	}
	c.outputs = append(c.outputs, debugOutput{Kind: "text", Destination: dest, Text: text})
	return nil
}
func (debugTransport) SendCard(ctx context.Context, dest string, card feishu.Card) error {
	c := debugCaptureFrom(ctx)
	if c == nil {
		return errors.New("debug capture is missing")
	}
	c.outputs = append(c.outputs, debugOutput{Kind: "card", Destination: dest, Card: &card})
	return nil
}
func (debugTransport) ReplyDiscussionCard(ctx context.Context, id string, card feishu.Card) error {
	return (debugTransport{}).SendCard(ctx, id, card)
}
func (debugTransport) GetMessage(context.Context, string) (feishu.Message, error) {
	return feishu.Message{}, errors.New("debug has no Feishu connection")
}
func (debugTransport) DiscussionHistory(ctx context.Context, _ feishu.Message) ([]feishu.HistoryExcerpt, error) {
	c := debugCaptureFrom(ctx)
	if c == nil {
		return nil, errors.New("debug capture is missing")
	}
	out := make([]feishu.HistoryExcerpt, 0, len(c.request.History))
	for i, s := range c.request.History {
		out = append(out, feishu.HistoryExcerpt{ID: "om_debug_" + hex.EncodeToString([]byte{byte(i)}), Text: s})
	}
	return out, nil
}

type debugModel struct{}

func (debugModel) ClassifyIntent(ctx context.Context, _ string) (model.Intent, error) {
	c := debugCaptureFrom(ctx)
	if c == nil {
		return "", errors.New("debug capture is missing")
	}
	if c.request.Intent == "" {
		return model.IntentClarify, nil
	}
	return c.request.Intent, nil
}
func (debugModel) Extract(ctx context.Context, _ string, _ core.Fields) (model.Decision, error) {
	c := debugCaptureFrom(ctx)
	if c == nil {
		return model.Decision{}, errors.New("debug capture is missing")
	}
	if c.request.Draft == nil {
		return model.Decision{}, nil
	}
	return model.Decision{IsRequest: true, Fields: *c.request.Draft}, nil
}
func (debugModel) ClassifyDiscussion(ctx context.Context, _ []string) (model.Selection, error) {
	c := debugCaptureFrom(ctx)
	if c == nil {
		return model.Selection{}, errors.New("debug capture is missing")
	}
	if c.request.Selection == nil {
		return model.Selection{}, nil
	}
	return *c.request.Selection, nil
}

var debugID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,48}$`)

func validDebugRequest(in debugRequest) bool {
	if strings.TrimSpace(in.Text) == "" || len(in.Text) > 12000 || (in.ID != "" && !debugID.MatchString(in.ID)) ||
		(in.Actor != "" && in.Actor != "member" && in.Actor != "outsider") || len(in.History) > feishu.HistoryLimit {
		return false
	}
	switch in.Chat {
	case "p2p":
		if in.Project != "" || in.MentionBot || len(in.History) > 0 {
			return false
		}
	case "group":
		if !debugID.MatchString(in.Project) {
			return false
		}
	default:
		return false
	}
	switch in.Intent {
	case "", model.IntentSummarize, model.IntentDraft, model.IntentProjects, model.IntentAssignedWork, model.IntentClarify, model.IntentUnsupported:
		return true
	default:
		return false
	}
}

func newDebugHandler(token string, bot *intake.Bot, service *core.Service) http.Handler {
	want := sha256.Sum256([]byte("Bearer " + token))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok\n") })
	mux.HandleFunc("POST /debug/bot/messages", func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mt != "application/json" {
			http.Error(w, "expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		var in debugRequest
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 48<<10))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || !validDebugRequest(in) {
			http.Error(w, "invalid debug message", http.StatusBadRequest)
			return
		}
		if in.ID == "" {
			var raw [16]byte
			if _, err := rand.Read(raw[:]); err != nil {
				http.Error(w, "debug ID failure", 500)
				return
			}
			in.ID = hex.EncodeToString(raw[:])
		}
		m := feishu.Message{ChatType: in.Chat, ChatID: "oc_debug_dm", TenantKey: debugTenant, SenderOpenID: debugMember, Text: in.Text,
			MessageID: "om_debug_" + in.ID, EventID: "event_debug_" + in.ID, OccurredAt: time.Now()}
		if in.Actor == "outsider" {
			m.SenderOpenID = debugOutsider
			m.ChatID = "oc_debug_outsider"
		}
		if in.Chat == "group" {
			p, ok := service.Project(in.Project)
			if !ok || p.ChatID == "" {
				http.Error(w, "unknown fixture group", http.StatusBadRequest)
				return
			}
			m.ChatID = p.ChatID
			if in.MentionBot {
				m.MentionOpenIDs = []string{debugBot}
			}
		}
		c := &debugCapture{request: in, outputs: []debugOutput{}}
		ctx, cancel := context.WithTimeout(context.WithValue(r.Context(), captureKey{}, c), 12*time.Second)
		defer cancel()
		if err := bot.Message(ctx, m); err != nil {
			http.Error(w, "debug bot execution failed", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(struct {
			MessageID string        `json:"message_id"`
			Outputs   []debugOutput `json:"outputs"`
		}{m.MessageID, c.outputs})
	})
	return mux
}

func debugLoopback(s string) bool {
	ip, e := netip.ParseAddr(s)
	return e == nil && ip.Zone() == "" && ip.IsLoopback()
}

func debugConfig(c Config) error {
	// Only the explicitly synthetic deployment can be used. Reject its legacy
	// credential key and non-local provider origins before resolving any secrets.
	if c.Tenant != debugTenant || c.Feishu.AppID != debugApp || c.Feishu.BotOpenID != debugBot ||
		c.Feishu.EnableBot || c.Web.Enabled || c.Feishu.DirectLab != nil || c.WorkbenchProvider != nil {
		return errors.New("debug-bot requires the synthetic debug tenant/app with Feishu disabled and no legacy provider")
	}
	for _, p := range c.WorkbenchProviders {
		u, err := url.Parse(p.Origin)
		if err != nil || !debugLoopback(u.Hostname()) || !strings.HasPrefix(p.TokenEnv, "WORKBENCH_PROVIDER_DEBUG_") {
			return errors.New("debug workbench providers must be numeric loopback with DEBUG credential references")
		}
	}
	for _, p := range c.coreProjects() {
		if p.Membership != "list" || p.ChatID != "" && !strings.HasPrefix(p.ChatID, "oc_debug_") {
			return errors.New("debug projects must use fixture lists and oc_debug_ group IDs")
		}
		for _, list := range [][]string{p.Members, p.Leads} {
			for _, id := range list {
				if id != debugMember {
					return errors.New("debug membership must use the synthetic fixture member")
				}
			}
		}
	}
	return nil
}

func debugBotCommand(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("debug-bot", flag.ContinueOnError)
	addr := f.String("listen", "127.0.0.1:18093", "numeric loopback address")
	config := f.String("config", "", "required synthetic fixture config")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *config == "" || f.NArg() != 0 {
		return errors.New("use debug-bot --config <fixture.json>")
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || !debugLoopback(host) {
		return errors.New("debug-bot only listens on a numeric loopback address")
	}
	token := secret("WORKBENCH_DEBUG_TOKEN")
	if len(token) < 32 || strings.IndexFunc(token, func(r rune) bool { return r <= 32 || r >= 127 }) >= 0 {
		return errors.New("set a dedicated WORKBENCH_DEBUG_TOKEN of at least 32 printable non-space characters")
	}
	c, err := load(*config)
	if err != nil {
		return err
	}
	if err := debugConfig(c); err != nil {
		return err
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return err
	}
	queries, err := c.workbenchQueries(hex.EncodeToString(key[:]))
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "hh-bot-debug-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	service, err := core.Open(filepath.Join(dir, "fixture.db"), c.coreProjects(), nil)
	if err != nil {
		return err
	}
	defer service.DB.Close()
	memories, memErr := c.openMemory(service)
	if memErr != nil {
		return memErr
	}
	bot := &intake.Bot{Memory: memories, Core: service, IM: debugTransport{}, Model: debugModel{}, Queries: queries, Tenant: debugTenant, OpenID: debugBot}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	srv := http.Server{Handler: newDebugHandler(token, bot, service), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 20 * time.Second, MaxHeaderBytes: 8 << 10}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	slog.Info("bot_debug_listening", "address", ln.Addr().String(), "synthetic_only", true)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if e := srv.Shutdown(stop); e != nil {
			_ = srv.Close()
			return e
		}
		return nil
	}
}
