# 本机 Bot 调试

[English](debug-bot.md) · 简体中文

不接飞书也能测试会话行为和工作台路由。专用 `debug-bot` 不注册到普通 HTTP 服务，只监听数字回环地址，需要独立 bearer token，使用临时 SQLite。它拒绝真实飞书配置、外部工作台地址和非调试凭据，不调用真实模型。

## 一次跑完联调

```sh
out="$(mktemp -d)"
go build -o "$out/workbench" ./cmd/workbench
python3 examples/debug-bot/smoke.py "$out/workbench"
go test -race -count=1 -v ./cmd/workbench -run '^Test(DebugBot|ConfiguredWorkbenchRoutingThroughBot)'
```

脚本启动两家回环 Mock 工作台和调试进程，检查不同路径和凭据、项目选择、翻页隔离、群聊和私聊权限。Go 测试还覆盖缺凭据、畸形输入、工作台暂不可用和草稿不会建单。

## 手动发一条模拟消息

```sh
export WORKBENCH_DEBUG_TOKEN="$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')"
go run ./cmd/workbench debug-bot --config examples/debug-bot/config.json
```

在另一个终端设好同一 token 后运行：

```sh
curl -fsS http://127.0.0.1:18093/debug/bot/messages \
  -H "Authorization: Bearer $WORKBENCH_DEBUG_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"chat":"group","project":"alpha","mention_bot":true,"text":"刚才定了什么？","intent":"summarize","history":["行动：补一条导出回归测试"]}'
```

JSON 返回消息 ID 和文字或卡片 `outputs`。设 `"chat":"p2p"` 且不指定项目可以试私聊；`"actor":"outsider"` 用来试拒绝授权；可传 `id` 固定消息 ID。自然语言用模拟 `intent`，草拟工单可传合成 `draft`。入口只模拟入站消息，不测试卡片回调或真实飞书传输，只使用测试数据。
