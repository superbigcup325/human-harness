package memory

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"team-workbench-bot/internal/core"
)

type Collection struct {
	ID       string    `json:"id"`
	Owner    string    `json:"owner_project"`
	Bindings []Binding `json:"bindings"`
}
type Binding struct {
	Project string `json:"project"`
	Group   bool   `json:"group"`
}

var collectionID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,48}$")

func validateCollections(db *core.Service, items []Collection) error {
	seen := map[string]bool{}
	for _, c := range items {
		if !collectionID.MatchString(c.ID) || seen[c.ID] {
			return fmt.Errorf("invalid or duplicate memory collection %q", c.ID)
		}
		seen[c.ID] = true
		bound := map[string]bool{}
		for _, b := range c.Bindings {
			p, ok := db.Project(b.Project)
			if !ok || bound[b.Project] || b.Group && p.ChatID == "" {
				return fmt.Errorf("invalid memory binding in %q", c.ID)
			}
			bound[b.Project] = true
			if b.Project == c.Owner && !b.Group {
				return fmt.Errorf("memory owner must allow group publication in %q", c.ID)
			}
		}
		if !bound[c.Owner] {
			return fmt.Errorf("missing memory owner binding in %q", c.ID)
		}
	}
	return nil
}
func (c Collection) audience(db *core.Service) []string {
	var scopes []string
	for _, b := range c.Bindings {
		scopes = append(scopes, scope(Request{Project: b.Project, Direct: true}))
		if b.Group {
			p, _ := db.Project(b.Project)
			scopes = append(scopes, scope(Request{Project: b.Project, Chat: p.ChatID}))
		}
	}
	return scopes
}
func (s *Service) publish(r Request, arg string) string {
	name, body := split(arg)
	for _, c := range s.cfg.Collections {
		if c.ID == name && r.Project == c.Owner && valid("knowledge", body) {
			return s.preview(r, change{Collection: name, Kind: "knowledge", Body: body, Audience: c.audience(s.db)})
		}
	}
	return unavailable
}

// Intersect current bindings with the audience captured at publication.
// Neither adding a binding nor changing a chat can reveal earlier publications.
func (s *Service) allowed(r Request) string {
	allowed := make(map[string]string)
	for _, c := range s.cfg.Collections {
		if slices.Contains(c.audience(s.db), scope(r)) {
			allowed[c.ID] = c.Owner
		}
	}
	data, _ := json.Marshal(allowed)
	return string(data)
}
func (c change) destination() string {
	if c.Collection == "" {
		return "仅本群"
	}
	var names []string
	for _, key := range c.Audience {
		var pair [2]string
		if json.Unmarshal([]byte(key), &pair) != nil {
			continue
		}
		channel := "成员私聊"
		if pair[1] != "" {
			channel = "项目群"
		}
		names = append(names, pair[0]+" "+channel)
	}
	return "共享 " + c.Collection + " · " + strings.Join(names, "、")
}
