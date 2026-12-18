package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"team-workbench-bot/internal/inbox"
)

func openInbox(c Config) (*inbox.Inbox, error) {
	p := c.Feishu.InboxPath
	dbPath, err := filepath.Abs(c.Database)
	if err != nil || !filepath.IsAbs(p) || filepath.Clean(p) == "/" || filepath.Clean(p) == dbPath {
		return nil, errors.New("feishu.inbox_path 必须是独立 SQLite 文件的绝对路径")
	}
	if a, err := os.Stat(p); err == nil {
		if b, err := os.Stat(c.Database); err == nil && os.SameFile(a, b) {
			return nil, errors.New("飞书收件库不能与工作台数据库共用文件")
		}
	}
	key, err := hex.DecodeString(secret("FEISHU_INBOX_KEY"))
	if err != nil || len(key) != 32 {
		return nil, errors.New("FEISHU_INBOX_KEY 须为独立的 32 字节十六进制密钥")
	}
	return inbox.Open(p, inbox.Config{Key: key})
}

var replayID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,180}$`)

// Only available on the host, never on the HTTP API or bot command surface.
func inboxCommand(ctx context.Context, c Config, args []string) error {
	if len(args) == 0 {
		return errors.New("用法：workbench inbox list | replay EVENT_ID | resolve EVENT_ID --discard 或 --retry-confirmed-not-sent")
	}
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return errors.New("用法：workbench inbox list")
		}
	case "replay":
		if len(args) != 2 || !replayID.MatchString(args[1]) {
			return errors.New("用法：workbench inbox replay EVENT_ID")
		}
	case "resolve":
		if len(args) != 3 || !replayID.MatchString(args[1]) || (args[2] != "--discard" && args[2] != "--retry-confirmed-not-sent") {
			return errors.New("用法：workbench inbox resolve EVENT_ID --discard 或 --retry-confirmed-not-sent")
		}
	default:
		return errors.New("未知 inbox 管理命令")
	}
	if _, err := os.Stat(c.Feishu.InboxPath); err != nil {
		return errors.New("找不到已配置的飞书收件库")
	}
	q, err := openInbox(c)
	if err != nil {
		return err
	}
	defer q.Close()
	switch args[0] {
	case "list":
		records, err := q.List(ctx, c.Tenant, 50)
		if err != nil {
			return err
		}
		if records == nil {
			records = []inbox.Status{}
		}
		return json.NewEncoder(os.Stdout).Encode(records)
	case "replay":
		if err = q.Replay(ctx, c.Tenant, args[1], time.Now()); err != nil {
			return err
		}
	case "resolve":
		if err = q.ResolveUncertain(ctx, c.Tenant, args[1], args[2] == "--retry-confirmed-not-sent", time.Now()); err != nil {
			return err
		}
	}
	fmt.Println("已更新当前收件记录。")
	return nil
}
