package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/larksuite/oapi-sdk-go/v3/scene/registration"
)

type pairingProfile struct {
	AppID     string `json:"app_id"`
	AppSecret string `json:"app_secret"`
	Owner     string `json:"owner_open_id"`
	Brand     string `json:"brand"`
}

func writePrivate(dir, name string, contents []byte) error {
	f, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(contents); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Link(f.Name(), filepath.Join(dir, name))
}

func qrURL(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Port() != "" || u.Fragment != "" || u.RawQuery == "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "accounts.feishu.cn", "open.feishu.cn", "accounts.larksuite.com", "open.larksuite.com":
		return true
	}
	return false
}

func pair(ctx context.Context, dir, name string, existing *pairingProfile, terminalQR bool) error {
	if !filepath.IsAbs(dir) {
		return errors.New("请使用绝对路径保存扫码会话")
	}
	if _, err := exec.LookPath("qrencode"); err != nil {
		return errors.New("缺少 qrencode")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return errors.New("扫码会话目录须是尚未存在的独立目录")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Minute)
	defer cancel()
	var qrErr error
	minimal := false
	opts := &registration.Options{
		Source:     "human-harness-test",
		CreateOnly: true,
		AppPreset:  &registration.AppPreset{Name: name, Desc: "独立测试应用，仅用于 Human Harness 工单联调"},
		Addons: &registration.AppAddons{
			Preset:    &minimal,
			Scopes:    registration.AppAddonsScopes{Tenant: []string{"im:message.p2p_msg:readonly", "im:message:send_as_bot"}},
			Events:    registration.AppAddonsEvents{Items: registration.AppAddonsEventItems{Tenant: []string{"im.message.receive_v1"}}},
			Callbacks: registration.AppAddonsCallbacks{Items: []string{"card.action.trigger"}},
		},
		OnQRCode: func(info *registration.QRCodeInfo) {
			if info == nil || info.ExpireIn <= 0 || !qrURL(info.URL) {
				qrErr = errors.New("飞书未返回可用的官方扫码链接")
				cancel()
				return
			}
			cmd := exec.CommandContext(ctx, "qrencode", "-t", "PNG", "-s", "7", "-m", "4", "-o", "-")
			cmd.Stdin = strings.NewReader(info.URL)
			var png []byte
			png, qrErr = cmd.Output()
			if qrErr == nil {
				qrErr = writePrivate(dir, "feishu-pair.png", png)
			}
			if qrErr == nil {
				qrErr = writePrivate(dir, "expires-at", []byte(time.Now().Add(time.Duration(info.ExpireIn)*time.Second).Format(time.RFC3339)+"\n"))
			}
			if qrErr != nil {
				cancel()
				return
			}
			fmt.Println("QR_READY")
			if terminalQR {
				display := exec.CommandContext(ctx, "qrencode", "-t", "ANSIUTF8", "-m", "4", "-o", "-")
				display.Stdin = strings.NewReader(info.URL)
				display.Stdout = os.Stdout
				if err := display.Run(); err != nil {
					fmt.Fprintln(os.Stderr, "无法在终端显示二维码，请打开 feishu-pair.png")
				}
			}
		},
	}
	if existing != nil {
		opts.CreateOnly = false
		opts.AppID = existing.AppID
		opts.AppPreset = nil
		opts.Addons = &registration.AppAddons{
			Scopes: registration.AppAddonsScopes{Tenant: []string{"im:message.group_at_msg:readonly"}},
		}
	}
	result, err := registration.RegisterApp(ctx, opts)
	if qrErr != nil {
		return qrErr
	}
	if err != nil {
		var remote *registration.RegisterAppError
		if errors.As(err, &remote) {
			switch remote.Code {
			case "access_denied", "expired_token", "invalid_response":
				return fmt.Errorf("飞书扫码未完成（%s）", remote.Code)
			}
		}
		return errors.New("无法完成飞书扫码注册；可能未确认、已超时，或网络/平台有错误")
	}
	if result == nil || !strings.HasPrefix(result.ClientID, "cli_") || result.ClientSecret == "" || result.UserInfo == nil || !strings.HasPrefix(result.UserInfo.OpenID, "ou_") {
		return errors.New("飞书未返回可验证的应用及扫码者身份")
	}
	profile := pairingProfile{result.ClientID, result.ClientSecret, result.UserInfo.OpenID, result.UserInfo.TenantBrand}
	if existing != nil && (profile.AppID != existing.AppID || profile.Owner != existing.Owner) {
		return errors.New("群权限确认人或应用不是原扫码绑定的测试账号")
	}
	data, err := json.Marshal(profile)
	if err != nil {
		return err
	}
	if err = writePrivate(dir, "app-profile.json", data); err != nil {
		return err
	}
	var nonce [12]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return err
	}
	if err = writePrivate(dir, "bind-code", []byte(strings.ToUpper(hex.EncodeToString(nonce[:]))+"\n")); err != nil {
		return err
	}
	fmt.Println("APP_REGISTERED")
	return nil
}
func main() {
	dir := flag.String("dir", "", "new private session directory")
	name := flag.String("name", "Human Harness 联调 Bot", "test app name")
	extend := flag.String("group-grant-from", "", "approved registration directory of the existing test app")
	fromDM := flag.String("bound-dm-from", "", "existing paired DM directory for binding one authorized test group")
	terminalQR := flag.Bool("terminal-qr", false, "also render the QR code in a private terminal")
	bind := flag.Bool("bind", false, "bind the approved owner via Feishu direct message")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var existing *pairingProfile
	if *extend != "" {
		if !filepath.IsAbs(*extend) || *bind || *fromDM != "" {
			fmt.Fprintln(os.Stderr, "授权来源须为绝对路径，不能与绑定同时运行")
			os.Exit(1)
		}
		raw, _, err := readLocal(*extend, "app-profile.json", 8192)
		prior := &pairingProfile{}
		if err != nil || json.Unmarshal(raw, prior) != nil || !strings.HasPrefix(prior.AppID, "cli_") || !strings.HasPrefix(prior.Owner, "ou_") || prior.Brand == "lark" {
			fmt.Fprintln(os.Stderr, "没有找到已授权的飞书测试应用")
			os.Exit(1)
		}
		existing = prior
	}
	run := func() error { return pair(ctx, *dir, *name, existing, *terminalQR) }
	if *bind || *fromDM != "" {
		run = func() error { return bindConversation(ctx, *dir, *fromDM) }
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
