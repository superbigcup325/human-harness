// Package workbenchapi implements the outbound, read-only Workbench v1 contract.
// Only operator configuration supplies the origin and the per-provider project set.
package workbenchapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const PageSize = 10
const maxResponse = 64 << 10

type Operation string

const (
	Projects Operation = "projects"
	Work     Operation = "work"
)

// Subject is derived from the verified Feishu event, never message text.
type Subject struct {
	Tenant string `json:"tenant"`
	AppID  string `json:"app_id"`
	OpenID string `json:"open_id"`
}
type Request struct {
	Subject    Subject  `json:"subject"`
	ProjectIDs []string `json:"project_ids"`
	Cursor     string   `json:"cursor"`
	Limit      int      `json:"limit"`
}
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type Item struct {
	ID       string `json:"id"`
	Project  string `json:"project_id"`
	Title    string `json:"title"`
	Assignee string `json:"assignee"`
	Status   string `json:"status"`
}
type Result struct {
	Projects []Project
	Work     []Item
	Next     string
}
type Reader interface {
	Query(context.Context, Operation, Request) (Result, error)
}

// Paths selects the two fixed read-only operations. Empty fields use the v1 defaults.
type Paths struct {
	Projects string `json:"projects"`
	Work     string `json:"work"`
}

type Client struct {
	origin, token string
	routes        Paths
	http          *http.Client
}

var cursorPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var projectIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,48}$`)
var itemIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)

func ValidCursor(s string) bool { return s == "" || cursorPattern.MatchString(s) }
func singleLine(s string, max int) bool {
	return s != "" && strings.TrimSpace(s) == s && utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && !strings.ContainsAny(s, "\u2028\u2029") && strings.IndexFunc(s, unicode.IsControl) < 0
}

// New constructs a client using the canonical Workbench v1 routes.
func New(origin, token string) (*Client, error) {
	return NewWithRoutes(origin, token, "", Paths{})
}

var staticPath = regexp.MustCompile(`^/[A-Za-z0-9._~-]+(/[A-Za-z0-9._~-]+)*$`)

func validStaticPath(path string) bool {
	if !staticPath.MatchString(path) {
		return false
	}
	for _, part := range strings.Split(path[1:], "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

// NewWithRoutes prepends the optional static prefix to each operation path.
// HTTPS only, except numeric loopback HTTP. Auth is never forwarded on redirects.
func NewWithRoutes(origin, token, prefix string, paths Paths) (*Client, error) {
	u, e := url.Parse(origin)
	if e != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || strings.Contains(origin, "#") || (u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return nil, errors.New("workbench provider: invalid origin")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
		return nil, errors.New("workbench provider: use HTTPS or numeric loopback HTTP")
	}
	if len(token) < 32 || strings.IndexFunc(token, func(r rune) bool { return r <= 32 || r >= 127 }) >= 0 {
		return nil, errors.New("workbench provider: missing or invalid dedicated token")
	}
	if prefix != "" && !validStaticPath(prefix) {
		return nil, errors.New("workbench provider: invalid path_prefix")
	}
	if paths.Projects == "" {
		paths.Projects = "/workbench/v1/projects"
	}
	if paths.Work == "" {
		paths.Work = "/workbench/v1/work"
	}
	if !validStaticPath(paths.Projects) {
		return nil, errors.New("workbench provider: invalid paths.projects")
	}
	if !validStaticPath(paths.Work) {
		return nil, errors.New("workbench provider: invalid paths.work")
	}
	if paths.Projects == paths.Work {
		return nil, errors.New("workbench provider: routes must differ")
	}
	paths.Projects = prefix + paths.Projects
	paths.Work = prefix + paths.Work
	return &Client{routes: paths, origin: u.Scheme + "://" + u.Host, token: token, http: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type page[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next_cursor"`
}

func decode[T any](buf []byte, q Request, valid func(T) (string, bool)) (page[T], error) {
	var p page[T]
	d := json.NewDecoder(bytes.NewReader(buf))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || d.Decode(new(any)) != io.EOF || p.Items == nil || len(p.Items) > q.Limit || !ValidCursor(p.Next) || (p.Next != "" && (p.Next == q.Cursor || len(p.Items) == 0)) {
		return p, failure(FailureProtocol, "invalid provider page")
	}
	seen := map[string]bool{}
	for _, x := range p.Items {
		key, ok := valid(x)
		if !ok || seen[key] {
			return p, failure(FailureProtocol, "invalid or out-of-scope provider item")
		}
		seen[key] = true
	}
	return p, nil
}

func (c *Client) Query(ctx context.Context, op Operation, q Request) (Result, error) {
	var empty Result
	if op != Projects && op != Work || !singleLine(q.Subject.Tenant, 160) || !singleLine(q.Subject.AppID, 160) || !singleLine(q.Subject.OpenID, 160) || len(q.ProjectIDs) == 0 || !ValidCursor(q.Cursor) || q.Limit < 1 || q.Limit > PageSize {
		return empty, failure(FailureQuery, "invalid provider request")
	}
	scope := map[string]bool{}
	for _, id := range q.ProjectIDs {
		if !projectIDPattern.MatchString(id) || scope[id] {
			return empty, failure(FailureQuery, "invalid project scope")
		}
		scope[id] = true
	}
	body, e := json.Marshal(q)
	if e != nil {
		return empty, failure(FailureQuery, "cannot encode provider request")
	}
	if len(body) > 32<<10 {
		return empty, failure(FailureQuery, "provider request too large")
	}
	route := c.routes.Work
	if op == Projects {
		route = c.routes.Projects
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+route, bytes.NewReader(body))
	if e != nil {
		return empty, failure(FailureQuery, "invalid provider request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, e := c.http.Do(req)
	if e != nil {
		return empty, failure(FailureUnavailable, "workbench provider unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return empty, httpFailure(res.StatusCode)
	}
	mt, _, e := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if e != nil || mt != "application/json" {
		return empty, failure(FailureProtocol, "invalid provider content type")
	}
	buf, e := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if e != nil {
		return empty, failure(FailureUnavailable, "workbench provider response interrupted")
	}
	if len(buf) > maxResponse || !utf8.Valid(buf) {
		return empty, failure(FailureProtocol, "invalid provider response")
	}
	if op == Projects {
		p, e := decode(buf, q, func(x Project) (string, bool) { return x.ID, scope[x.ID] && singleLine(x.Name, 160) })
		if e != nil {
			return empty, e
		}
		return Result{Projects: p.Items, Next: p.Next}, nil
	}
	p, e := decode(buf, q, func(x Item) (string, bool) {
		return x.Project + ":" + x.ID, scope[x.Project] && itemIDPattern.MatchString(x.ID) && singleLine(x.Title, 160) && x.Assignee == q.Subject.OpenID && (x.Status == "todo" || x.Status == "in_progress" || x.Status == "done")
	})
	if e != nil {
		return empty, e
	}
	return Result{Work: p.Items, Next: p.Next}, nil
}
