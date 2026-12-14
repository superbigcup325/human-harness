// Package rollout contains a candidate, in-memory gate for an optional card
// preview rollout. It does not send messages or mutate tickets.
package rollout

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"sync"
	"time"
)

var (
	ErrUnavailable   = errors.New("card reference unavailable")
	ErrConfiguration = errors.New("invalid confirmation gate configuration")
)

const (
	MaxTTL     = 10 * time.Minute
	nonceBytes = 16
	tagBytes   = 16
	maxPending = 4096
)

// Destination has canonical, provider-scoped IDs. Use the installed bot
// identity as well as the tenant and chat so deployments cannot share grants.
type Destination struct {
	Platform, Bot, Tenant, Chat string
}

// Binding identifies an exact draft preview and intended actor. Action is
// deliberately restricted to opening the canonical draft, never approval.
type Binding struct {
	Destination           Destination
	Project, Draft, Actor string
	Revision              uint64
}

// Callback is produced by a trusted service after platform webhook and sender
// authentication and after resolving the current draft and its actor access.
// Do not deserialize it directly from model arguments or button values.
type Callback struct {
	Destination           Destination
	Project, Draft, Actor string
	CurrentRevision       uint64
	CanAccessDraft        bool
}

type record struct {
	binding Binding
	expires time.Time
}

type Gate struct {
	key     []byte
	allowed map[Destination]map[string]struct{}
	pending map[[nonceBytes]byte]record
	now     func() time.Time
	random  io.Reader
	mu      sync.Mutex
}

// New copies deployment-controlled routes. Each registered destination is
// explicitly paired with the set of projects it may receive previews for.
func New(key []byte, routes map[Destination][]string) (*Gate, error) {
	if len(key) < sha256.Size || len(routes) == 0 {
		return nil, ErrConfiguration
	}
	g := &Gate{
		key:     append([]byte(nil), key...),
		allowed: make(map[Destination]map[string]struct{}, len(routes)),
		pending: make(map[[nonceBytes]byte]record),
		now:     time.Now,
		random:  rand.Reader,
	}
	for d, projects := range routes {
		if (d.Platform != "telegram" && d.Platform != "feishu") || d.Bot == "" || d.Tenant == "" || d.Chat == "" || len(projects) == 0 {
			return nil, ErrConfiguration
		}
		g.allowed[d] = make(map[string]struct{}, len(projects))
		for _, project := range projects {
			if project == "" {
				return nil, ErrConfiguration
			}
			g.allowed[d][project] = struct{}{}
		}
	}
	return g, nil
}

func (g *Gate) permits(d Destination, project string) bool {
	_, ok := g.allowed[d][project]
	return ok
}

func (g *Gate) sign(nonce []byte) []byte {
	h := hmac.New(sha256.New, g.key)
	h.Write([]byte("team-workbench/card-open-draft/v1\x00"))
	h.Write(nonce)
	return h.Sum(nil)[:tagBytes]
}

// Mint must only be called in trusted code, after determining the actor is
// allowed to receive this exact preview. No actor, chat or project is inferred.
func (g *Gate) Mint(b Binding, ttl time.Duration) (string, error) {
	if !g.permits(b.Destination, b.Project) || b.Draft == "" || b.Actor == "" || b.Revision == 0 || ttl <= 0 || ttl > MaxTTL {
		return "", ErrUnavailable
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	for nonce, r := range g.pending {
		if !now.Before(r.expires) {
			delete(g.pending, nonce)
		}
	}
	if len(g.pending) >= maxPending {
		return "", ErrUnavailable
	}
	var nonce [nonceBytes]byte
	if _, err := io.ReadFull(g.random, nonce[:]); err != nil {
		return "", ErrUnavailable
	}
	if _, used := g.pending[nonce]; used {
		return "", ErrUnavailable
	}
	g.pending[nonce] = record{binding: b, expires: now.Add(ttl)}
	return base64.RawURLEncoding.EncodeToString(append(nonce[:], g.sign(nonce[:])...)), nil
}

// Redeem consumes one handle and returns the target for browser navigation.
// It does not authorize any mutation, and arbitrary callback values cannot
// supply destination, actor, or draft authorization. Mismatches are deliberately
// indistinguishable and do not let the wrong actor burn a valid reference.
func (g *Gate) Redeem(ref string, callback Callback) (Binding, error) {
	if len(ref) != base64.RawURLEncoding.EncodedLen(nonceBytes+tagBytes) || !callback.CanAccessDraft || !g.permits(callback.Destination, callback.Project) {
		return Binding{}, ErrUnavailable
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(ref)
	if err != nil || len(raw) != nonceBytes+tagBytes || !hmac.Equal(raw[nonceBytes:], g.sign(raw[:nonceBytes])) {
		return Binding{}, ErrUnavailable
	}
	nonce := [nonceBytes]byte(raw[:nonceBytes])
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.pending[nonce]
	if !ok {
		return Binding{}, ErrUnavailable
	}
	if !g.now().Before(r.expires) {
		delete(g.pending, nonce)
		return Binding{}, ErrUnavailable
	}
	b := r.binding
	if callback.Destination != b.Destination || callback.Project != b.Project || callback.Draft != b.Draft ||
		callback.Actor != b.Actor || callback.CurrentRevision != b.Revision {
		return Binding{}, ErrUnavailable
	}
	delete(g.pending, nonce)
	return b, nil
}
