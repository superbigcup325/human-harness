package web

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"team-workbench-bot/internal/core"
)

type projectJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type draftJSON struct {
	ID       string      `json:"id"`
	Project  string      `json:"project"`
	Owner    string      `json:"owner"`
	Fields   core.Fields `json:"fields"`
	Revision int64       `json:"revision"`
	TicketID int64       `json:"ticketId,omitempty"`
}
type ticketJSON struct {
	ID       int64       `json:"id"`
	Project  string      `json:"project"`
	Owner    string      `json:"owner"`
	Assignee string      `json:"assignee"`
	Status   string      `json:"status"`
	Fields   core.Fields `json:"fields"`
	Created  string      `json:"created"`
}
type recordJSON struct {
	Kind  string `json:"kind"`
	Actor string `json:"actor"`
	At    string `json:"at"`
	Text  string `json:"text"`
}

func jd(x core.Draft) draftJSON {
	return draftJSON{x.ID, x.ProjectID, x.Owner, x.Fields, x.Revision, x.TicketID}
}
func jt(x core.Ticket) ticketJSON {
	return ticketJSON{x.ID, x.ProjectID, x.Owner, x.Assignee, x.Status, x.Fields, x.At}
}
func ticketsJSON(xs []core.Ticket) []ticketJSON {
	out := make([]ticketJSON, 0, len(xs))
	for _, x := range xs {
		out = append(out, jt(x))
	}
	return out
}
func recordsJSON(xs []core.Record) []recordJSON {
	out := make([]recordJSON, 0, len(xs))
	for _, x := range xs {
		out = append(out, recordJSON{x.Kind, x.Actor, x.At, x.Text})
	}
	return out
}
func reply(w http.ResponseWriter, status int, p any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(p)
}
func apiErr(w http.ResponseWriter, e error) {
	code, msg := 500, "暂时无法处理"
	switch {
	case errors.Is(e, core.ErrDenied):
		code, msg = 403, "没有操作权限"
	case errors.Is(e, core.ErrMissing):
		code, msg = 404, "找不到记录"
	case errors.Is(e, core.ErrInvalid):
		code, msg = 400, "草稿不完整、已变更或输入无效"
	}
	reply(w, code, map[string]string{"error": msg})
}
func body(w http.ResponseWriter, r *http.Request, v any) bool {
	mt, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil || mt != "application/json" {
		reply(w, 415, map[string]string{"error": "需要 application/json"})
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if e = d.Decode(v); e != nil {
		apiErr(w, core.ErrInvalid)
		return false
	}
	var extra any
	if e = d.Decode(&extra); e != io.EOF {
		apiErr(w, core.ErrInvalid)
		return false
	}
	return true
}
func (a *App) draftJSON(ctx context.Context, x core.Draft) (map[string]any, error) {
	matches := []core.Ticket{}
	missing := x.Fields.Missing()
	if missing == nil {
		missing = []string{}
	}
	if len(missing) == 0 && x.TicketID == 0 {
		var e error
		matches, e = a.Core.Suggest(ctx, x)
		if e != nil {
			return nil, e
		}
	}
	return map[string]any{"draft": jd(x), "missing": missing, "matches": ticketsJSON(matches)}, nil
}
func (a *App) api(w http.ResponseWriter, r *http.Request) {
	s, ok := a.unpack(r, "wb_session", "session")
	if !ok {
		reply(w, 401, map[string]string{"error": "请用飞书登录"})
		return
	}
	if r.Method != "GET" && !hmac.Equal([]byte(r.Header.Get("X-CSRF-Token")), []byte(s.Nonce)) {
		reply(w, 403, map[string]string{"error": "无效的提交"})
		return
	}
	ctx := r.Context()
	base := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	p := strings.Split(base, "/")
	switch {
	case base == "session" && r.Method == "GET":
		projects := []projectJSON{}
		for _, x := range a.Core.Visible(ctx, s.Actor) {
			projects = append(projects, projectJSON{x.ID, x.Name})
		}
		def := ""
		if len(projects) > 0 {
			def = projects[0].ID
		}
		reply(w, 200, map[string]any{"actor": s.Actor, "csrf": s.Nonce, "projects": projects, "defaultProject": def})
	case base == "tickets" && r.Method == "GET":
		xs, e := a.Core.List(ctx, s.Actor, r.URL.Query().Get("project"))
		if e != nil {
			apiErr(w, e)
			return
		}
		reply(w, 200, map[string]any{"tickets": ticketsJSON(xs)})
	case base == "drafts" && r.Method == "POST":
		var x struct {
			Project string      `json:"project"`
			Fields  core.Fields `json:"fields"`
		}
		if !body(w, r, &x) {
			return
		}
		d, e := a.Core.Begin(ctx, s.Actor, x.Project, core.Source{Platform: "web"}, x.Fields, "")
		if e != nil {
			apiErr(w, e)
			return
		}
		reply(w, 201, map[string]any{"draft": jd(d)})
	case len(p) == 2 && p[0] == "drafts" && (r.Method == "GET" || r.Method == "PUT"):
		var x core.Draft
		var e error
		if r.Method == "PUT" {
			var v struct {
				Fields core.Fields `json:"fields"`
			}
			if !body(w, r, &v) {
				return
			}
			x, e = a.Core.Edit(ctx, p[1], s.Actor, v.Fields)
		} else {
			x, e = a.Core.Draft(ctx, p[1], s.Actor)
		}
		if e != nil {
			apiErr(w, e)
			return
		}
		out, e := a.draftJSON(ctx, x)
		if e != nil {
			apiErr(w, e)
			return
		}
		reply(w, 200, out)
	case len(p) == 3 && p[0] == "drafts" && p[2] == "confirm" && r.Method == "POST":
		var x struct {
			Revision int64 `json:"revision"`
			AppendTo int64 `json:"appendTo"`
		}
		if !body(w, r, &x) {
			return
		}
		if x.Revision < 1 || x.AppendTo < 0 {
			apiErr(w, core.ErrInvalid)
			return
		}
		n, e := a.Core.Confirm(ctx, s.Actor, p[1], x.AppendTo, x.Revision)
		if e != nil {
			apiErr(w, e)
			return
		}
		reply(w, 200, map[string]int64{"ticketId": n})
	case (len(p) == 2 || len(p) == 3) && p[0] == "tickets":
		n, e := strconv.ParseInt(p[1], 10, 64)
		if e != nil || n < 1 {
			apiErr(w, core.ErrMissing)
			return
		}
		if len(p) == 2 && r.Method == "GET" {
			t, recs, e := a.Core.Get(ctx, s.Actor, n)
			if e != nil {
				apiErr(w, e)
				return
			}
			role, e := a.Core.Role(ctx, t.ProjectID, s.Actor)
			if e != nil {
				apiErr(w, e)
				return
			}
			reply(w, 200, map[string]any{"ticket": jt(t), "records": recordsJSON(recs), "role": role})
			return
		}
		if len(p) == 3 && p[2] == "update" && r.Method == "POST" {
			var x struct {
				Status, Priority string
				Assignee         *string
			}
			if !body(w, r, &x) {
				return
			}
			if e = a.Core.Update(ctx, s.Actor, n, x.Status, x.Priority, x.Assignee); e != nil {
				apiErr(w, e)
				return
			}
			reply(w, 200, map[string]bool{"ok": true})
			return
		}
		reply(w, 405, map[string]string{"error": "当前方法不支持"})
	default:
		apiErr(w, core.ErrMissing)
	}
}
