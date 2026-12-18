package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"team-workbench-bot/internal/core"
	"team-workbench-bot/internal/feishu"
	"team-workbench-bot/internal/inbox"
	"team-workbench-bot/internal/intake"
	"team-workbench-bot/internal/model"
	"team-workbench-bot/internal/web"
	"team-workbench-bot/internal/workbenchapi"
)

type Config struct {
	Listen    string `json:"listen"`
	Database  string `json:"database"`
	PublicURL string `json:"public_url"`
	Tenant    string `json:"tenant"`
	Feishu    struct {
		AppID         string     `json:"app_id"`
		BotOpenID     string     `json:"bot_open_id"`
		ReactionEmoji string     `json:"reaction_emoji"`
		EnableBot     bool       `json:"enable_bot"`
		DirectLab     *directLab `json:"direct_lab"`
		InboxPath     string     `json:"inbox_path"`
	} `json:"feishu"`
	OpenAICompatible *struct {
		Base   string   `json:"base"`
		Model  string   `json:"model"`
		Redact []string `json:"redact"`
	} `json:"openai_compatible"`
	Claude struct {
		Base   string   `json:"base"`
		Model  string   `json:"model"`
		Redact []string `json:"redact"`
	} `json:"claude"`
	Projects          []core.Project `json:"projects"`
	WorkbenchProvider *struct {
		Origin   string   `json:"origin"`
		Projects []string `json:"projects"`
	} `json:"workbench_provider"`
}
type oauth struct{ client *feishu.Client }

func (o oauth) AuthorizeURL(s, c string) (string, error) { return o.client.AuthorizeURL(s, c) }
func (o oauth) Exchange(ctx context.Context, c, v string) (web.Identity, error) {
	u, e := o.client.Exchange(ctx, c, v)
	return web.Identity{Actor: u.OpenID, Tenant: u.TenantKey}, e
}
func secret(name string) string {
	if x := os.Getenv(name); x != "" {
		return x
	}
	if p := os.Getenv(name + "_FILE"); p != "" {
		b, e := os.ReadFile(p)
		if e == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}
func env(name, defaultValue string) string {
	if x := os.Getenv(name); x != "" {
		return x
	}
	return defaultValue
}
func load(path string) (Config, error) {
	var c Config
	f, e := os.Open(path)
	if e != nil {
		return c, e
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, 1<<20))
	d.DisallowUnknownFields()
	if e = d.Decode(&c); e != nil {
		return c, e
	}
	var x any
	if e = d.Decode(&x); e != io.EOF {
		return c, errors.New("配置文件只能有一个 JSON 对象")
	}
	u, e := url.Parse(c.PublicURL)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return c, errors.New("public_url 必须是 HTTPS 站点根地址")
	}
	if c.Tenant == "" || c.Feishu.AppID == "" || c.Feishu.EnableBot && c.Feishu.BotOpenID == "" || len(c.Projects) == 0 {
		return c, errors.New("缺少飞书租户、应用、Bot 身份或项目配置")
	}
	if b := c.Feishu.DirectLab; b != nil {
		if !c.Feishu.EnableBot || !strings.HasPrefix(b.Chat, "oc_") || !strings.HasPrefix(b.Owner, "ou_") || !strings.HasPrefix(c.Listen, "127.0.0.1:") {
			return c, errors.New("飞书测试模式须绑定一个回环监听、私聊和唯一用户")
		}
		if !validateLabProjects(*b, c.Projects) {
			return c, errors.New("飞书测试项目与授权会话不一致")
		}
		b.Bot = c.Feishu.BotOpenID
	}
	for _, p := range c.Projects {
		if ok, _ := regexp.MatchString(`^[A-Za-z0-9_-]{1,48}$`, p.ID); !ok {
			return c, fmt.Errorf("项目 ID 格式不合法：%q", p.ID)
		}
	}
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.Database == "" {
		c.Database = "workbench.db"
	}
	if c.Claude.Base == "" {
		c.Claude.Base = "https://api.anthropic.com"
	}
	return c, nil
}
func run(ctx context.Context) error {
	c, e := load(env("WORKBENCH_CONFIG", "config.json"))
	if e != nil {
		return e
	}
	key := secret("WORKBENCH_SESSION_KEY")
	appSecret := secret("FEISHU_APP_SECRET")
	if len(key) < 32 || appSecret == "" {
		return errors.New("须配置 WORKBENCH_SESSION_KEY（至少 32 字符）和 FEISHU_APP_SECRET")
	}
	client, e := feishu.New(feishu.Config{AppID: c.Feishu.AppID, AppSecret: appSecret, TenantKey: c.Tenant, BotOpenID: c.Feishu.BotOpenID, RedirectURI: strings.TrimRight(c.PublicURL, "/") + "/oauth/callback"})
	if e != nil {
		return e
	}
	service, e := core.Open(c.Database, c.Projects, client.IsChatMember)
	if e != nil {
		return e
	}
	defer service.DB.Close()
	var extractor model.Adapter
	var redactPatterns []*regexp.Regexp
	compileRedactions := func(patterns []string) ([]*regexp.Regexp, error) {
		var extra []*regexp.Regexp
		for _, pattern := range patterns {
			x, err := regexp.Compile(pattern)
			if err != nil {
				return nil, errors.New("脱敏规则不是有效正则表达式")
			}
			extra = append(extra, x)
		}
		return extra, nil
	}
	if c.OpenAICompatible != nil {
		extra, err := compileRedactions(c.OpenAICompatible.Redact)
		if err != nil {
			return err
		}
		redactPatterns = extra
		extractor, err = model.NewOpenAICompatible(c.OpenAICompatible.Base, secret("OPENAI_COMPATIBLE_API_KEY"), c.OpenAICompatible.Model, extra)
		if err != nil {
			return err
		}
	} else if token := secret("ANTHROPIC_API_KEY"); token != "" && c.Claude.Model != "" {
		extra, err := compileRedactions(c.Claude.Redact)
		if err != nil {
			return err
		}
		redactPatterns = extra
		extractor = model.Claude{Base: c.Claude.Base, Model: c.Claude.Model, Token: token, Extra: extra}
	}

	var queries *intake.WorkbenchQueries
	if p := c.WorkbenchProvider; p != nil {
		if len(p.Projects) == 0 {
			return errors.New("workbench provider requires an explicit project list")
		}
		seen := map[string]bool{}
		for _, id := range p.Projects {
			if _, ok := service.Project(id); !ok || seen[id] {
				return errors.New("workbench provider has unknown or duplicate projects")
			}
			seen[id] = true
		}
		provider, err := workbenchapi.New(p.Origin, secret("WORKBENCH_PROVIDER_TOKEN"))
		if err != nil {
			return err
		}
		queries = &intake.WorkbenchQueries{Provider: provider, AppID: c.Feishu.AppID, ProjectIDs: p.Projects}
	}
	var durable *inbox.Inbox
	if c.Feishu.InboxPath != "" {
		if !c.Feishu.EnableBot {
			return errors.New("配置飞书收件库前需启用 Bot")
		}
		durable, e = openInbox(c)
		if e != nil {
			return e
		}
		defer durable.Close()
	}
	h := (&web.App{Core: service, OAuth: oauth{client}, Tenant: c.Tenant, Secret: []byte(key), SecureCookie: true, FrontendDir: os.Getenv("WORKBENCH_FRONTEND_DIR")}).Handler()
	server := http.Server{Addr: c.Listen, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 32 << 10}
	errc := make(chan error, 2)
	botCtx, stopBot := context.WithCancel(ctx)
	botDone := make(chan struct{})
	defer func() {
		stopBot()
		if durable != nil {
			select {
			case <-botDone:
			case <-time.After(3 * time.Second):
				slog.Warn("feishu_worker_shutdown_timeout")
			}
		}
	}()
	go func() { slog.Info("http_listening", "address", c.Listen); errc <- server.ListenAndServe() }()
	if c.Feishu.EnableBot {
		bot := &intake.Bot{Queries: queries, Core: service, IM: client, Model: extractor, Tenant: c.Tenant, OpenID: c.Feishu.BotOpenID, PublicURL: c.PublicURL, ReactionEmoji: c.Feishu.ReactionEmoji}
		if b := c.Feishu.DirectLab; b != nil {
			bot.HelpPrivateProject = b.Project
		}
		go func() {
			defer close(botDone)
			handlers := feishu.Handlers{Message: bot.Message, Reaction: bot.Reaction, Card: bot.Card}
			if c.Feishu.DirectLab != nil {
				handlers = restrictLab(handlers, *c.Feishu.DirectLab)
			}
			if durable != nil {
				policy := feishu.DurablePolicy{
					ScrubText: func(text string) string { return model.Redact(text, redactPatterns) },
					AllowMessage: func(ctx context.Context, m feishu.Message) (bool, error) {
						return durableAdmission(ctx, service, c.Feishu.BotOpenID, c.Feishu.DirectLab, m)
					},
					AllowReference: func(ctx context.Context, r inbox.Reference) (bool, error) {
						return durableReferenceAdmission(ctx, service, c.Tenant, c.Feishu.DirectLab, r)
					},
				}
				errc <- client.RunDurable(botCtx, handlers, durable, policy)
				return
			}
			errc <- client.Run(botCtx, handlers)
		}()
	}
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	case e = <-errc:
		if errors.Is(e, http.ErrServerClosed) || errors.Is(e, context.Canceled) {
			return nil
		}
		return e
	}
}
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if len(os.Args) > 1 && os.Args[1] == "inbox" {
		cfg, err := load(env("WORKBENCH_CONFIG", "config.json"))
		if err == nil {
			err = inboxCommand(ctx, cfg, os.Args[2:])
		}
		if err != nil {
			slog.Error("inbox_command_failed", "error", err.Error())
			os.Exit(1)
		}
		return
	}
	if e := run(ctx); e != nil {
		slog.Error("workbench_stopped", "error", e.Error())
		os.Exit(1)
	}
}
