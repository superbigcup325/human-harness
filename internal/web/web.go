package web

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"team-workbench-bot/internal/core"
)

type Identity struct{ Actor, Tenant string }
type OAuth interface {
	AuthorizeURL(string, string) (string, error)
	Exchange(context.Context, string, string) (Identity, error)
}
type App struct {
	Core         core.Workbench
	OAuth        OAuth
	Tenant       string
	Secret       []byte
	SecureCookie bool
	FrontendDir  string
}
type signed struct {
	Kind, Actor, Nonce, Verifier string
	T                            int64
}

func random() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic("random source unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func (a *App) pack(p signed) string {
	b, _ := json.Marshal(p)
	x := base64.RawURLEncoding.EncodeToString(b)
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte(x))
	return x + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
func (a *App) unpack(r *http.Request, name, kind string) (signed, bool) {
	var p signed
	c, e := r.Cookie(name)
	if e != nil || len(c.Value) > 4096 {
		return p, false
	}
	x, y, ok := strings.Cut(c.Value, ".")
	if !ok {
		return p, false
	}
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte(x))
	b, e := base64.RawURLEncoding.DecodeString(y)
	if e != nil || !hmac.Equal(b, m.Sum(nil)) {
		return p, false
	}
	body, e := base64.RawURLEncoding.DecodeString(x)
	if e != nil || json.Unmarshal(body, &p) != nil || p.Kind != kind || p.T < time.Now().Unix() {
		return signed{}, false
	}
	return p, true
}
func (a *App) cookie(w http.ResponseWriter, key string, p signed, max int) {
	value := a.pack(p)
	if max < 0 {
		value = ""
	}
	http.SetCookie(w, &http.Cookie{Name: key, Value: value, Path: "/", HttpOnly: true, Secure: a.SecureCookie, MaxAge: max, SameSite: http.SameSiteLaxMode})
}
func (a *App) login(w http.ResponseWriter, r *http.Request) {
	if a.OAuth == nil {
		http.Error(w, "飞书登录未配置", 503)
		return
	}
	p := signed{Kind: "oauth", Nonce: random(), Verifier: random(), T: time.Now().Add(5 * time.Minute).Unix()}
	b := sha256.Sum256([]byte(p.Verifier))
	u, e := a.OAuth.AuthorizeURL(p.Nonce, base64.RawURLEncoding.EncodeToString(b[:]))
	if e != nil {
		http.Error(w, "无法打开飞书登录", 502)
		return
	}
	a.cookie(w, "wb_oauth", p, 300)
	http.Redirect(w, r, u, 303)
}
func (a *App) callback(w http.ResponseWriter, r *http.Request) {
	p, ok := a.unpack(r, "wb_oauth", "oauth")
	a.cookie(w, "wb_oauth", signed{}, -1)
	if !ok || a.OAuth == nil || !hmac.Equal([]byte(p.Nonce), []byte(r.URL.Query().Get("state"))) || r.URL.Query().Get("code") == "" {
		http.Error(w, "登录请求已失效", 400)
		return
	}
	u, e := a.OAuth.Exchange(r.Context(), r.URL.Query().Get("code"), p.Verifier)
	if e != nil || u.Actor == "" || u.Tenant != a.Tenant {
		http.Error(w, "登录失败或不在本工作台租户", 403)
		return
	}
	a.cookie(w, "wb_session", signed{Kind: "session", Actor: u.Actor, Nonce: random(), T: time.Now().Add(8 * time.Hour).Unix()}, 28800)
	target := "/"
	if a.FrontendDir != "" {
		target = "/app/"
	}
	http.Redirect(w, r, target, 303)
}
func f(r *http.Request) core.Fields {
	return core.Fields{Title: r.PostFormValue("title"), Description: r.PostFormValue("description"), Priority: r.PostFormValue("priority"), Due: r.PostFormValue("due"), Acceptance: r.PostFormValue("acceptance")}
}
func (a *App) Handler() http.Handler {
	if len(a.Secret) < 32 {
		panic("workbench session key must have at least 32 bytes")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if e := a.Core.Health(r.Context()); e != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /login", a.login)
	mux.HandleFunc("GET /oauth/callback", a.callback)
	mux.HandleFunc("/api/v1/", a.api)
	if a.FrontendDir != "" {
		mux.Handle("GET /app/", http.StripPrefix("/app/", http.FileServer(http.Dir(a.FrontendDir))))
		mux.HandleFunc("GET /app", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/app/", 308) })
	}
	mux.HandleFunc("/", a.page)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		mux.ServeHTTP(w, r)
	})
}

type data struct {
	Page, Actor, CSRF, Project, Role, Status string
	Projects                                 []core.Project
	Tickets, Matches                         []core.Ticket
	Ticket                                   core.Ticket
	Draft                                    core.Draft
	Records                                  []core.Record
	Missing                                  []string
}

func render(w http.ResponseWriter, d data) {
	w.Header().Set("content-type", "text/html; charset=utf-8")
	_ = page.Execute(w, d)
}
func fail(w http.ResponseWriter, e error) {
	code := 500
	msg := "暂时无法处理"
	switch {
	case errors.Is(e, core.ErrMissing):
		code, msg = 404, "找不到该工单"
	case errors.Is(e, core.ErrDenied):
		code, msg = 403, "没有操作权限"
	case errors.Is(e, core.ErrInvalid):
		code, msg = 400, "输入或当前状态不允许此操作"
	}
	http.Error(w, msg, code)
}
func (a *App) page(w http.ResponseWriter, r *http.Request) {
	u, ok := a.unpack(r, "wb_session", "session")
	if !ok {
		if r.URL.Path == "/" && r.Method == "GET" {
			render(w, data{Page: "login"})
			return
		}
		http.Error(w, "请先登录", 401)
		return
	}
	d := data{Actor: u.Actor, CSRF: u.Nonce, Project: r.URL.Query().Get("project")}
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if e := r.ParseForm(); e != nil || !hmac.Equal([]byte(r.PostForm.Get("csrf")), []byte(u.Nonce)) {
			http.Error(w, "无效的提交", 403)
			return
		}
	}
	ctx := r.Context()
	switch {
	case r.Method == "POST" && r.URL.Path == "/logout":
		a.cookie(w, "wb_session", signed{}, -1)
		http.Redirect(w, r, "/", 303)
	case r.Method == "POST" && r.URL.Path == "/draft":
		d.Project = r.PostFormValue("project")
		x, e := a.Core.Begin(ctx, u.Actor, d.Project, core.Source{Platform: "web"}, f(r), "")
		if e != nil {
			fail(w, e)
			return
		}
		http.Redirect(w, r, "/draft/"+x.ID, 303)
	case strings.HasPrefix(r.URL.Path, "/draft/"):
		id := path.Base(r.URL.Path)
		if len(id) != 48 {
			http.NotFound(w, r)
			return
		}
		x, e := a.Core.Draft(ctx, id, u.Actor)
		if e != nil {
			fail(w, e)
			return
		}
		if x.TicketID > 0 {
			http.Redirect(w, r, "/ticket/"+strconv.FormatInt(x.TicketID, 10), 303)
			return
		}
		if r.Method == "POST" {
			switch r.PostFormValue("action") {
			case "edit":
				if _, e = a.Core.Edit(ctx, id, u.Actor, f(r)); e != nil {
					fail(w, e)
					return
				}
				http.Redirect(w, r, r.URL.Path, 303)
				return
			case "create", "append":
				var to int64
				if r.PostFormValue("action") == "append" {
					to, e = strconv.ParseInt(r.PostFormValue("append"), 10, 64)
					if e != nil || to < 1 {
						fail(w, core.ErrInvalid)
						return
					}
				}
				revision, e := strconv.ParseInt(r.PostFormValue("revision"), 10, 64)
				if e != nil {
					fail(w, core.ErrInvalid)
					return
				}
				n, e := a.Core.Confirm(ctx, u.Actor, id, to, revision)
				if e != nil {
					fail(w, e)
					return
				}
				http.Redirect(w, r, "/ticket/"+strconv.FormatInt(n, 10), 303)
				return
			default:
				fail(w, core.ErrInvalid)
				return
			}
		}
		if r.Method != "GET" {
			http.Error(w, "方法不支持", 405)
			return
		}
		d.Draft = x
		d.Page = "draft"
		d.Missing = x.Fields.Missing()
		if len(d.Missing) == 0 {
			d.Matches, e = a.Core.Suggest(ctx, x)
			if e != nil {
				fail(w, e)
				return
			}
		}
		render(w, d)
	case strings.HasPrefix(r.URL.Path, "/ticket/"):
		id, e := strconv.ParseInt(path.Base(r.URL.Path), 10, 64)
		if e != nil || id < 1 {
			http.NotFound(w, r)
			return
		}
		if r.Method == "POST" {
			var as *string
			if r.PostForm.Get("change_assignee") == "yes" {
				p := r.PostForm.Get("assignee")
				as = &p
			}
			if e = a.Core.Update(ctx, u.Actor, id, r.PostForm.Get("status"), r.PostForm.Get("priority"), as); e != nil {
				fail(w, e)
				return
			}
			http.Redirect(w, r, r.URL.Path, 303)
			return
		}
		if r.Method != "GET" {
			http.Error(w, "方法不支持", 405)
			return
		}
		d.Ticket, d.Records, e = a.Core.Get(ctx, u.Actor, id)
		if e != nil {
			fail(w, e)
			return
		}
		d.Role, e = a.Core.Role(ctx, d.Ticket.ProjectID, u.Actor)
		if e != nil {
			fail(w, e)
			return
		}
		d.Page = "ticket"
		render(w, d)
	case r.Method == "GET" && (r.URL.Path == "/" || r.URL.Path == "/new"):
		d.Projects = a.Core.Visible(ctx, u.Actor)
		if d.Project == "" && len(d.Projects) > 0 {
			d.Project = d.Projects[0].ID
		}
		if r.URL.Path == "/new" {
			d.Page = "new"
		} else {
			d.Page = "list"
		}
		if d.Project != "" && d.Page == "list" {
			d.Status = r.URL.Query().Get("status")
			xs, e := a.Core.List(ctx, u.Actor, d.Project)
			if e != nil {
				fail(w, e)
				return
			}
			for _, x := range xs {
				if d.Status == "" || x.Status == d.Status {
					d.Tickets = append(d.Tickets, x)
				}
			}
		}
		render(w, d)
	default:
		http.NotFound(w, r)
	}
}
