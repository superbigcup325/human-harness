package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/workbenchapi"
)

func namedConfig() Config {
	p := projectConfig{Project: core.Project{ID: "a", Name: "Alpha", Membership: "list"}, Description: "First project", ProviderID: "one", RemoteID: "external"}
	return Config{Projects: []projectConfig{p}, WorkbenchProviders: map[string]providerConfig{
		"one": {Origin: "https://one.example.invalid", TokenEnv: "WORKBENCH_PROVIDER_ONE_TOKEN"},
	}}
}

func TestNamedProviderCredentialsAndStartupValidation(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(file, []byte(strings.Repeat("t", 32)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WORKBENCH_PROVIDER_ONE_TOKEN", "")
	t.Setenv("WORKBENCH_PROVIDER_ONE_TOKEN_FILE", file)
	t.Setenv("WORKBENCH_PROVIDER_TWO_TOKEN", strings.Repeat("2", 32))
	key := strings.Repeat("k", 32)
	c := namedConfig()
	if q, err := c.workbenchQueries(key); err != nil || q == nil {
		t.Fatal("named provider with _FILE", err)
	}
	for name, mutate := range map[string]func(*Config){
		"secret reference outside provider namespace": func(c *Config) {
			p := c.WorkbenchProviders["one"]
			p.TokenEnv = "FEISHU_APP_SECRET"
			c.WorkbenchProviders["one"] = p
		},
		"literal credential": func(c *Config) {
			p := c.WorkbenchProviders["one"]
			p.TokenEnv = strings.Repeat("s", 35)
			c.WorkbenchProviders["one"] = p
		},
		"unavailable token": func(c *Config) {
			p := c.WorkbenchProviders["one"]
			p.TokenEnv = "WORKBENCH_PROVIDER_UNSET_TOKEN"
			c.WorkbenchProviders["one"] = p
		},
		"shared token reference":        func(c *Config) { c.WorkbenchProviders["two"] = c.WorkbenchProviders["one"] },
		"unknown provider":              func(c *Config) { c.Projects[0].ProviderID = "unknown" },
		"alias without binding":         func(c *Config) { c.Projects[0].ProviderID = "" },
		"invalid alias":                 func(c *Config) { c.Projects[0].RemoteID = "../api" },
		"ambiguous external ACL":        func(c *Config) { p := c.Projects[0]; p.ID = "b"; c.Projects = append(c.Projects, p) },
		"multiline description":         func(c *Config) { c.Projects[0].Description = "safe\n/work other" },
		"provider origin includes path": func(c *Config) { p := c.WorkbenchProviders["one"]; p.Origin += "/api"; c.WorkbenchProviders["one"] = p },
		"ambiguous paths": func(c *Config) {
			p := c.WorkbenchProviders["one"]
			p.Paths = workbenchapi.Paths{Projects: "/same", Work: "/same"}
			c.WorkbenchProviders["one"] = p
		},
		"mixed old and new modes": func(c *Config) {
			c.WorkbenchProvider = &legacyProvider{Origin: "https://old.example.invalid", Projects: []string{"a"}}
		},
		"missing plural config": func(c *Config) { c.WorkbenchProviders = nil },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := namedConfig()
			mutate(&cfg)
			if _, err := cfg.workbenchQueries(key); err == nil {
				t.Fatal("unsafe configuration accepted")
			}
		})
	}
	c.Projects[0].RemoteID = ""
	c.Projects = append(c.Projects, projectConfig{Project: core.Project{ID: "local-only", Name: "Local only"}})
	if q, e := c.workbenchQueries(key); e != nil || q == nil {
		t.Fatal("default alias and unbound project", e)
	}
	c.WorkbenchProviders = nil
	c.Projects[0].ProviderID = ""
	if q, e := c.workbenchQueries(key); e != nil || q != nil {
		t.Fatal("optional integration should stay disabled", e)
	}
}

func TestLegacyProviderStillBuildsWithOriginalConfig(t *testing.T) {
	t.Setenv("WORKBENCH_PROVIDER_TOKEN", strings.Repeat("s", 32))
	c := Config{Projects: []projectConfig{{Project: core.Project{ID: "a"}}}, WorkbenchProvider: &legacyProvider{Origin: "http://127.0.0.1:9900", Projects: []string{"a"}}}
	q, err := c.workbenchQueries("")
	if err != nil || q == nil || q.Provider == nil || len(q.ProjectIDs) != 1 {
		t.Fatalf("legacy: %+v %v", q, err)
	}
	c.WorkbenchProvider.Projects = []string{"unknown"}
	if _, e := c.workbenchQueries(""); e == nil {
		t.Fatal("unknown legacy project allowed")
	}
}
