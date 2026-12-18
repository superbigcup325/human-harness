package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	larkcore "github.com/larksuite/oapi-sdk-go/v3/core"
	"github.com/larksuite/oapi-sdk-go/v3/event/dispatcher"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	larkws "github.com/larksuite/oapi-sdk-go/v3/ws"

	"team-workbench-bot/internal/feishu"
)

type dmBinding struct {
	Tenant string `json:"tenant_key"`
	User   string `json:"owner_open_id"`
	Chat   string `json:"chat_id"`
}
type silentLogger struct{}

func (silentLogger) Debug(context.Context, ...interface{}) {}
func (silentLogger) Info(context.Context, ...interface{})  {}
func (silentLogger) Warn(context.Context, ...interface{})  {}
func (silentLogger) Error(context.Context, ...interface{}) {}
func val(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func bindRequest(event *larkim.P2MessageReceiveV1, app, owner, code string) (dmBinding, bool) {
	if code == "" || owner == "" || event == nil || event.EventV2Base == nil || event.EventV2Base.Header == nil || event.Event == nil || event.Event.Sender == nil || event.Event.Message == nil {
		return dmBinding{}, false
	}
	h, s, m := event.EventV2Base.Header, event.Event.Sender, event.Event.Message
	if h.AppID != app || h.TenantKey == "" || h.EventID == "" || s.SenderId == nil || val(s.SenderType) != "user" || val(s.SenderId.OpenId) != owner ||
		(val(s.TenantKey) != "" && val(s.TenantKey) != h.TenantKey) || val(m.ChatType) != "p2p" || val(m.MessageType) != "text" || !strings.HasPrefix(val(m.ChatId), "oc_") {
		return dmBinding{}, false
	}
	var text struct {
		Text string `json:"text"`
	}
	if json.Unmarshal([]byte(val(m.Content)), &text) != nil {
		return dmBinding{}, false
	}
	a := strings.Fields(text.Text)
	if len(a) != 2 || a[0] != "/bind" || subtle.ConstantTimeCompare([]byte(a[1]), []byte(code)) != 1 {
		return dmBinding{}, false
	}
	return dmBinding{h.TenantKey, owner, val(m.ChatId)}, true
}

func readLocal(dir, name string, limit int64) ([]byte, os.FileInfo, error) {
	p := filepath.Join(dir, name)
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0600 || fi.Size() < 1 || fi.Size() > limit {
		return nil, nil, errors.New("缺少安全的本机扫码凭据或绑定码")
	}
	b, err := os.ReadFile(p)
	return b, fi, err
}

func bindDM(ctx context.Context, dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("请输入绝对会话目录")
	}
	d, err := os.Lstat(dir)
	if err != nil || !d.IsDir() || d.Mode().Perm() != 0700 {
		return errors.New("绑定需要独立私有会话目录")
	}
	if _, err = os.Lstat(filepath.Join(dir, "dm-binding.json")); !os.IsNotExist(err) {
		return errors.New("本会话已经绑定，不覆盖")
	}
	b, _, err := readLocal(dir, "app-profile.json", 8192)
	if err != nil {
		return err
	}
	var p pairingProfile
	if json.Unmarshal(b, &p) != nil || p.AppSecret == "" || !strings.HasPrefix(p.AppID, "cli_") || !strings.HasPrefix(p.Owner, "ou_") || p.Brand == "lark" {
		return errors.New("不是可用的飞书测试应用配置")
	}
	raw, fi, err := readLocal(dir, "bind-code", 128)
	if err != nil {
		return err
	}
	code := strings.TrimSpace(string(raw))
	if len(code) != 24 {
		return errors.New("绑定码格式错误")
	}
	expires := fi.ModTime().Add(10 * time.Minute)
	if !time.Now().Before(expires) {
		return errors.New("绑定码过期")
	}
	ctx, cancel := context.WithDeadline(ctx, expires)
	defer cancel()
	c, err := feishu.New(feishu.Config{AppID: p.AppID, AppSecret: p.AppSecret})
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	var mu sync.Mutex
	complete := false
	dpt := dispatcher.NewEventDispatcher("", "")
	dpt.InitConfig(func(c *larkcore.Config) { c.Logger = silentLogger{} })
	dpt.OnP2MessageReceiveV1(func(eventCtx context.Context, e *larkim.P2MessageReceiveV1) error {
		order, ok := bindRequest(e, p.AppID, p.Owner, code)
		if !ok {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		if complete || !time.Now().Before(expires) {
			return nil
		}
		data, err := json.Marshal(order)
		if err == nil {
			err = writePrivate(dir, "dm-binding.json", data)
		}
		if err != nil {
			return errors.New("绑定未能写入本机")
		}
		complete = true
		_ = os.Remove(filepath.Join(dir, "bind-code"))
		sendCtx, stop := context.WithTimeout(eventCtx, 8*time.Second)
		defer stop()
		if c.SendText(sendCtx, order.Chat, "Human Harness 测试私聊已绑定。此应用还没有绑定任何群。") != nil {
			fmt.Fprintln(os.Stderr, "绑定已写入本机，但飞书回执发送失败")
		}
		done <- nil
		return nil
	})
	w := larkws.NewClient(p.AppID, p.AppSecret, larkws.WithEventHandler(dpt), larkws.WithLogger(silentLogger{}))
	wsErr := make(chan error, 1)
	go func() { wsErr <- w.Start(ctx) }()
	fmt.Println("DM_BIND_WAITING")
	select {
	case <-done:
		fmt.Println("DM_BOUND")
		return nil
	case <-wsErr:
		return errors.New("飞书长连接未建立，请核对应用发布状态和长连接订阅")
	case <-ctx.Done():
		return errors.New("私聊绑定未完成或已过期")
	}
}
