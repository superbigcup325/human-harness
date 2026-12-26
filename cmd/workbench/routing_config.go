package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/intake"
	"team-workbench-bot/internal/memory"
	"team-workbench-bot/internal/workbenchapi"
)

// The domain only receives core.Project: credential lookup, remote IDs and HTTP
// routing belong to deployment, never to a ticket, model, or Feishu payload.
type projectConfig struct {
	Memory memory.Policy `json:"memory"`
	core.Project
	Description string `json:"description,omitempty"`
	ProviderID  string `json:"workbench_provider_id,omitempty"`
	RemoteID    string `json:"workbench_project_id,omitempty"`
}
type legacyProvider struct {
	Origin   string   `json:"origin"`
	Projects []string `json:"projects"`
}
type providerConfig struct {
	Origin   string             `json:"origin"`
	TokenEnv string             `json:"token_env"`
	Prefix   string             `json:"path_prefix,omitempty"`
	Paths    workbenchapi.Paths `json:"paths,omitempty"`
}

func (c Config) coreProjects() []core.Project {
	out := make([]core.Project, 0, len(c.Projects))
	for _, p := range c.Projects {
		out = append(out, p.Project)
	}
	return out
}

var configID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,48}$`)
var providerTokenEnv = regexp.MustCompile(`^WORKBENCH_PROVIDER_[A-Z0-9]+(_[A-Z0-9]+)*_TOKEN$`)

func catalogText(s string) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= 160 && strings.TrimSpace(s) == s && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) < 0
}

// Resolve the closed, deployment-owned binding table before connecting to Feishu.
func (c Config) workbenchQueries(sessionKey string) (*intake.WorkbenchQueries, error) {
	known := make(map[string]bool, len(c.Projects))
	for _, p := range c.Projects {
		if !configID.MatchString(p.ID) || known[p.ID] {
			return nil, errors.New("invalid or duplicate local project ID")
		}
		known[p.ID] = true
		if !catalogText(p.Description) {
			return nil, fmt.Errorf("invalid project description: %s", p.ID)
		}
		if p.ProviderID == "" && p.RemoteID != "" || p.ProviderID != "" && c.WorkbenchProviders == nil {
			return nil, fmt.Errorf("project %s requires a named workbench provider", p.ID)
		}
	}
	if p := c.WorkbenchProvider; p != nil {
		if c.WorkbenchProviders != nil {
			return nil, errors.New("choose either workbench_provider or workbench_providers, not both")
		}
		if len(p.Projects) == 0 {
			return nil, errors.New("workbench provider requires an explicit project list")
		}
		seen := map[string]bool{}
		for _, id := range p.Projects {
			if !known[id] || seen[id] {
				return nil, errors.New("workbench provider has unknown or duplicate projects")
			}
			seen[id] = true
		}
		client, e := workbenchapi.New(p.Origin, secret("WORKBENCH_PROVIDER_TOKEN"))
		if e != nil {
			return nil, e
		}
		return &intake.WorkbenchQueries{Provider: client, AppID: c.Feishu.AppID, ProjectIDs: p.Projects}, nil
	}
	if c.WorkbenchProviders == nil {
		return nil, nil
	}

	clients := map[string]*workbenchapi.Client{}
	usedEnvs, usedSecrets := map[string]bool{}, map[string]bool{}
	for id, p := range c.WorkbenchProviders {
		if !configID.MatchString(id) || !providerTokenEnv.MatchString(p.TokenEnv) {
			return nil, errors.New("invalid workbench provider ID or credential reference")
		}
		token := secret(p.TokenEnv)
		if usedEnvs[p.TokenEnv] || usedSecrets[token] {
			return nil, errors.New("each workbench provider needs a separate token and credential reference")
		}
		client, e := workbenchapi.NewWithRoutes(p.Origin, token, p.Prefix, p.Paths)
		if e != nil {
			return nil, fmt.Errorf("workbench provider %s: %w", id, e)
		}
		usedEnvs[p.TokenEnv], usedSecrets[token] = true, true
		clients[id] = client
	}
	var bindings []intake.ProjectBinding
	seen := map[[2]string]bool{}
	for _, p := range c.Projects {
		if p.ProviderID == "" {
			continue
		}
		cfg, ok := c.WorkbenchProviders[p.ProviderID]
		if !ok {
			return nil, fmt.Errorf("unknown workbench provider on project %s", p.ID)
		}
		if p.Name == "" || !catalogText(p.Name) {
			return nil, fmt.Errorf("invalid catalog name on project %s", p.ID)
		}
		remote := p.RemoteID
		if remote == "" {
			remote = p.ID
		}
		pair := [2]string{p.ProviderID, remote}
		if !configID.MatchString(remote) || seen[pair] {
			return nil, errors.New("invalid or duplicate external project ID for this provider")
		}
		seen[pair] = true
		// An operator changing a destination invalidates cursors for the old deployment.
		routeTag := strings.Join([]string{p.ProviderID, cfg.Origin, cfg.Prefix, cfg.Paths.Projects, cfg.Paths.Work}, "\x00")
		bindings = append(bindings, intake.ProjectBinding{ID: p.ID, Name: p.Name, Description: p.Description, RemoteID: remote, RouteTag: routeTag, Provider: clients[p.ProviderID]})
	}
	if len(bindings) == 0 {
		return nil, errors.New("workbench_providers requires at least one bound project")
	}
	return intake.NewRoutedWorkbench(c.Feishu.AppID, sessionKey, bindings)
}

func (c Config) openMemory(service *core.Service) (*memory.Service, error) {
	policies := map[string]memory.Policy{}
	for _, p := range c.Projects {
		policies[p.ID] = p.Memory
	}
	return memory.New(service, c.Memory, policies)
}
