package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"team-workbench-bot/internal/core"
)

func TestPrivateTickets(t *testing.T) {
	ctx := context.Background()
	p := core.Project{ID: "demo", Name: "Demo", Membership: "list", Members: []string{"telegram:7", "telegram:8"}}
	s, err := core.Open(filepath.Join(t.TempDir(), "test.db"), []core.Project{p}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.DB.Close()
	b, err := New("42:fixture", s)
	if err != nil {
		t.Fatal(err)
	}
	replies := make(chan card, 20)
	acks := make(chan bool, 20)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sendMessage":
			var payload struct {
				Chat int64 `json:"chat_id"`
				card
			}
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Chat != 7 {
				t.Error("wrong recipient")
			}
			replies <- payload.card
		case "/answerCallbackQuery":
			acks <- true
		default:
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, `{"ok":true,"result":true}`)
	}))
	defer server.Close()
	b.endpoint = server.URL + "/"
	deliver := func(raw string) {
		t.Helper()
		var u update
		if err := json.Unmarshal([]byte(raw), &u); err != nil {
			t.Fatal(err)
		}
		if err := b.handle(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	send := func(id int, text string) card {
		t.Helper()
		deliver(fmt.Sprintf(`{"message":{"message_id":%d,"from":{"id":7},"chat":{"type":"private","id":7},"text":%q}}`, id, text))
		select {
		case c := <-replies:
			return c
		default:
			t.Fatal("no reply")
			return card{}
		}
	}
	deliver(`{"message":{"message_id":1,"from":{"id":7},"chat":{"type":"group","id":-1},"text":"/projects"}}`)
	if len(replies) != 0 || send(2, "/projects").Text != "demo" {
		t.Fatal("chat isolation")
	}
	deliver(`{"message":{"message_id":22,"from":{"id":7},"chat":{"type":"private","id":7},"text":"/help","entities":[{"type":"italic","offset":0,"length":5}]}}`)
	if len(replies) != 1 {
		t.Fatal("missing help")
	}
	if h := <-replies; len(h.Entities) != 5 || h.Entities[1].Type != "bold" || h.Entities[1].Length != 9 {
		t.Fatal(h)
	}
	if send(3, "/new other title | desc | P1 | 不限 | test").ReplyMarkup != nil {
		t.Fatal("unauthorized draft")
	}
	draft := send(4, "/new demo title | desc | P1 | 不限 | test")
	if len(draft.Entities) != 1 || draft.Entities[0].Type != "bold" || draft.ReplyMarkup == nil {
		t.Fatal(draft.Text)
	}
	ref := draft.ReplyMarkup.InlineKeyboard[0][0].CallbackData
	b.confirm(ctx, "telegram:8", ref)
	s.Projects["demo"] = core.Project{ID: "demo", Membership: "list"}
	b.confirm(ctx, "telegram:7", ref)
	s.Projects["demo"] = p
	if tickets, err := s.List(ctx, "telegram:7", "demo"); err != nil || len(tickets) != 0 {
		t.Fatal("premature confirmation")
	}
	for i := 0; i < 2; i++ {
		deliver(fmt.Sprintf(`{"callback_query":{"id":"q","from":{"id":7},"message":{"message_id":5,"from":{"id":42,"is_bot":true},"chat":{"type":"private","id":7}},"data":%q}}`, ref))
		if len(acks) != 1 || len(replies) != 1 || !strings.Contains((<-replies).Text, "#1") {
			t.Fatal("confirmation")
		}
		<-acks
	}
	if !strings.Contains(send(6, "/list demo").Text, "#1 [todo] title") {
		t.Fatal("missing ticket")
	}
	a := send(7, "/append demo 1 extra | more | verify")
	if a.ReplyMarkup == nil {
		t.Fatal(a.Text)
	}
	for i := 0; i < 2; i++ {
		b.confirm(ctx, "telegram:7", a.ReplyMarkup.InlineKeyboard[0][0].CallbackData)
	}
	_, records, err := s.Get(ctx, "telegram:7", 1)
	if err != nil || len(records) != 2 || records[1].Kind != "append" {
		t.Fatal(records, err)
	}
}

func TestPollOffsetAndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b, _ := New("42:fixture", nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p struct{ Offset int64 }
		if r.URL.Path != "/getUpdates" || json.NewDecoder(r.Body).Decode(&p) != nil {
			t.Error("poll request")
			cancel()
			return
		}
		if p.Offset == 0 {
			fmt.Fprint(w, `{"ok":true,"result":[{"update_id":99}]}`)
			return
		}
		if p.Offset != 100 {
			t.Error(p.Offset)
		}
		cancel()
	}))
	b.endpoint = server.URL + "/"
	if err := b.Run(ctx); err != context.Canceled {
		t.Fatal(err)
	}
	server.Close()
	b.endpoint = server.URL + "/bot42:fixture/"
	if err := b.call(context.Background(), "getUpdates", nil, nil); err == nil || strings.Contains(err.Error(), "fixture") {
		t.Fatal("unsafe error")
	}
}
