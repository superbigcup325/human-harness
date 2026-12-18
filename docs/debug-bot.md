# Local Bot debugging

English · [简体中文](debug-bot.zh-CN.md)

To test conversation behavior and workbench routing without Feishu, run the dedicated `debug-bot` command. It is **not** registered on the regular HTTP server. It listens on a numeric loopback address only, requires a separate bearer token, and creates a temporary SQLite database. It refuses live Feishu settings, external provider addresses, and non-debug provider credential references. No real model is called.

## One-command smoke test

Build once, then let the smoke test start two loopback workbench fixtures and the debug process. It verifies different endpoint paths and credentials, project selection, cursor isolation, group/DM boundaries and permissions:

```sh
out="$(mktemp -d)"
go build -o "$out/workbench" ./cmd/workbench
python3 examples/debug-bot/smoke.py "$out/workbench"
```

The automated failure-path tests also cover missing credentials, malformed input, an unavailable provider, and drafts that do not create tickets:

```sh
go test -race -count=1 -v ./cmd/workbench -run '^Test(DebugBot|ConfiguredWorkbenchRoutingThroughBot)'
```

## Send a fixture by hand

Use the [synthetic configuration](../examples/debug-bot/config.json), which has no workbench provider by default:

```sh
export WORKBENCH_DEBUG_TOKEN="$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')"
go run ./cmd/workbench debug-bot --config examples/debug-bot/config.json
```

In another shell with the same token:

```sh
curl -fsS http://127.0.0.1:18093/debug/bot/messages \
  -H "Authorization: Bearer $WORKBENCH_DEBUG_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"chat":"group","project":"alpha","mention_bot":true,"text":"What did we decide?","intent":"summarize","history":["行动：补一条导出回归测试"]}'
```

The JSON response contains the generated message ID and the bot's `outputs` (text or cards). Use `"chat":"p2p"` without a project for a DM, and `"actor":"outsider"` to test permission denial. An optional `id` gives repeatable message IDs. Natural-language tests specify a simulated `intent`; draft tests can supply a fake `draft` object. This is an inbound-message harness, not a card callback or Feishu transport test. Keep it local and use only fixture data.
