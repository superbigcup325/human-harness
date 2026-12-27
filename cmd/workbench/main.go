package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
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
	"team-workbench-bot/internal/memory"
	"team-workbench-bot/internal/model"
	"team-workbench-bot/internal/telegram"
	"team-workbench-bot/internal/web"
)

type Config struct {
	Memory    memory.Config `json:"memory"`
	Listen    string        `json:"listen"`
	Database  string        `json:"database"`
	PublicURL string        `json:"public_url"`
	Tenant    string        `json:"tenant"`
	Web       struct {
		Enabled bool `json:"enabled"`
	} `json:"web"`
	Telegram struct {
		EnableBot bool `json:"enable_bot"`
	} `json:"telegram"`
	Feishu struct {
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
	Projects           []projectConfig           `json:"projects"`
	WorkbenchProvider  *legacyProvider           `json:"workbench_provider"`
	WorkbenchProviders map[string]providerConfig `json:"workbench_providers"`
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
	if c.Web.Enabled {
		u, e := url.Parse(c.PublicURL)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(c.PublicURL, "#") || (u.Path != "" && u.Path != "/") {
			return c, errors.New("启用网页工作台时 public_url 必须是 HTTPS 站点根地址")
		}
	}

	telegramOnly := c.Telegram.EnableBot && !c.Web.Enabled && !c.Feishu.EnableBot
	if len(c.Projects) == 0 || (!telegramOnly && (c.Tenant == "" || c.Feishu.AppID == "")) || (c.Feishu.EnableBot && c.Feishu.BotOpenID == "") {
		return c, errors.New("缺少飞书租户、应用、Bot 身份或项目配置")
	}
	if b := c.Feishu.DirectLab; b != nil {
		if c.Telegram.EnableBot {
			return c, errors.New("飞书测试模式不能同时启用 Telegram")
		}
		if !c.Feishu.EnableBot || !strings.HasPrefix(b.Chat, "oc_") || !strings.HasPrefix(b.Owner, "ou_") || (c.Web.Enabled && !strings.HasPrefix(c.Listen, "127.0.0.1:")) {
			return c, errors.New("飞书测试模式须绑定私聊和唯一用户；若启用网页，只允许回环监听")
		}
		if !validateLabProjects(*b, c.coreProjects()) {
			return c, errors.New("飞书测试项目与授权会话不一致")
		}
		b.Bot = c.Feishu.BotOpenID
	}
	for _, p := range c.Projects {
		if !configID.MatchString(p.ID) {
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
	if !c.Web.Enabled && !c.Feishu.EnableBot && !c.Telegram.EnableBot {
		return errors.New("未启用任何服务：请配置 feishu.enable_bot、telegram.enable_bot 或 web.enabled")
	}
	key := secret("WORKBENCH_SESSION_KEY")
	publicURL := c.enabledWebURL()
	var client *feishu.Client
	var membership core.MembershipCheck
	if c.Web.Enabled || c.Feishu.EnableBot {
		appSecret := secret("FEISHU_APP_SECRET")
		if len(key) < 32 || appSecret == "" {
			return errors.New("须配置 WORKBENCH_SESSION_KEY（至少 32 字符）和 FEISHU_APP_SECRET")
		}
		var callback string
		if publicURL != "" {
			callback = publicURL + "/oauth/callback"
		}
		client, e = feishu.New(feishu.Config{AppID: c.Feishu.AppID, AppSecret: appSecret, TenantKey: c.Tenant, BotOpenID: c.Feishu.BotOpenID, RedirectURI: callback})
		if e != nil {
			return e
		}
		membership = func(ctx context.Context, chat, actor string) (bool, error) {
			if strings.HasPrefix(actor, "telegram:") {
				return false, nil
			}
			return client.IsChatMember(ctx, chat, actor)
		}
	}
	queries, e := c.workbenchQueries(key)
	if e != nil {
		return e
	}
	service, e := core.Open(c.Database, c.coreProjects(), membership)
	if e != nil {
		return e
	}
	defer service.DB.Close()
	memories, memErr := c.openMemory(service)
	if memErr != nil {
		return memErr
	}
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
	var server *http.Server
	if c.Web.Enabled {
		h := (&web.App{Core: service, OAuth: oauth{client}, Tenant: c.Tenant, Secret: []byte(key), SecureCookie: true, FrontendDir: os.Getenv("WORKBENCH_FRONTEND_DIR")}).Handler()
		server = &http.Server{Addr: c.Listen, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 32 << 10}
	}
	var runBot func(context.Context) error
	if c.Feishu.EnableBot {
		bot := &intake.Bot{Memory: memories, MemoryRedact: redactPatterns, Queries: queries, Core: service, IM: client, Model: extractor, Tenant: c.Tenant, OpenID: c.Feishu.BotOpenID, PublicURL: publicURL, ReactionEmoji: c.Feishu.ReactionEmoji}
		if b := c.Feishu.DirectLab; b != nil {
			bot.HelpPrivateProject = b.Project
		}
		handlers := feishu.Handlers{Message: bot.Message, Reaction: bot.Reaction, Card: bot.Card}
		if c.Feishu.DirectLab != nil {
			handlers = restrictLab(handlers, *c.Feishu.DirectLab)
		}
		runBot = func(ctx context.Context) error {
			if durable == nil {
				return client.Run(ctx, handlers)
			}
			policy := feishu.DurablePolicy{
				ScrubText: func(text string) string { return model.Redact(text, redactPatterns) },
				AllowMessage: func(ctx context.Context, m feishu.Message) (bool, error) {
					return durableAdmission(ctx, service, c.Feishu.BotOpenID, c.Feishu.DirectLab, m)
				},
				AllowReference: func(ctx context.Context, r inbox.Reference) (bool, error) {
					return durableReferenceAdmission(ctx, service, c.Tenant, c.Feishu.DirectLab, r)
				},
			}
			return client.RunDurable(ctx, handlers, durable, policy)
		}
	}
	if c.Telegram.EnableBot {
		tg, err := telegram.New(secret("TELEGRAM_BOT_TOKEN"), service)
		if err != nil {
			return err
		}
		return serveComponents(ctx, server, runBot, tg.Run)
	}
	return serveComponents(ctx, server, runBot)
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if len(os.Args) > 1 && os.Args[1] == "debug-bot" {
		if err := debugBotCommand(ctx, os.Args[2:]); err != nil && !errors.Is(err, flag.ErrHelp) {
			slog.Error("bot_debug_stopped", "error", err.Error())
			os.Exit(1)
		}
		return
	}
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
