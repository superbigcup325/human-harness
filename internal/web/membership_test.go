package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"team-workbench-bot/internal/core"
)

func TestExistingSessionsAfterFeishuGroupDeparture(t *testing.T) {
	ctx := context.Background()
	joined, available := true, true
	cfg := []core.Project{{ID: "work", Name: "Workbench", Membership: "chat", ChatID: "oc_sandbox", Members: []string{"ou_direct"}}}
	s, err := core.Open(filepath.Join(t.TempDir(), "state.db"), cfg, func(_ context.Context, chat, actor string) (bool, error) {
		if !available {
			return false, errors.New("synthetic roster unavailable")
		}
		return joined && chat == "oc_sandbox" && (actor == "ou_group" || actor == "ou_direct"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	fields := core.Fields{Title: "合成工单", Description: "无真实数据", Priority: "P2", Due: "不限", Acceptance: "列表可见"}
	d, err := s.Begin(ctx, "ou_group", "work", core.Source{}, fields, "")
	if err != nil {
		t.Fatal(err)
	}
	if id, err := s.Confirm(ctx, "ou_group", d.ID, 0, d.Revision); id != 1 || err != nil {
		t.Fatalf("seed ticket: %d %v", id, err)
	}
	app := &App{Core: s, Tenant: "tenant", Secret: []byte(strings.Repeat("s", 32))}
	h := app.Handler()
	cookie := func(user string) *http.Cookie {
		return &http.Cookie{Name: "wb_session", Value: app.pack(signed{Kind: "session", Actor: user, Nonce: "nonce", T: time.Now().Unix() + 120})}
	}
	group, direct := cookie("ou_group"), cookie("ou_direct")
	check := func(c *http.Cookie, path string, status int, content string) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/"+path, nil)
		r.AddCookie(c)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || !strings.Contains(w.Body.String(), content) {
			t.Fatalf("%s: %d %s; want %d %q", path, w.Code, w.Body, status, content)
		}
	}
	for _, c := range []*http.Cookie{group, direct} {
		check(c, "tickets?project=work", 200, "合成工单")
		check(c, "tickets/1", 200, "合成工单")
	}
	joined = false
	check(group, "session", 200, `"projects":[]`)
	check(group, "tickets?project=work", 403, "")
	check(group, "tickets/1", 404, "")
	check(direct, "tickets/1", 200, "合成工单")
	available = false
	check(group, "tickets/1", 404, "")
	check(direct, "tickets/1", 200, "合成工单")
}
