# Acceptance checklist

English · [简体中文](acceptance.zh-CN.md)

The default deployment runs the configured bot without listening for web requests. For web testing, set `web.enabled: true` and use both Compose files (`-f compose.yaml -f compose.web.yaml`). The Docker smoke script uses isolated fixtures and enables the web explicitly. Offline tests do not sign in to Feishu, use real model accounts, or send to groups.

## Local checks

```sh
go test -race ./...
go vet ./...
(cd frontend && npm ci && npm run build)
bash scripts/feishu-pair-smoke.sh
```

- **Web:** Unauthenticated API access asks the user to sign in. Writes require a request token and server-side project permission. A draft is not a ticket. An edited draft invalidates old confirmation cards, and repeated confirmation creates only one ticket.
- **Bot:** Ordinary group discussion is not processed by default. Even complete requests require the requester's confirmation; missing priority or deadline is clarified. When external models are disabled, test manual web capture if enabled. Group access depends on the actual bound conversation and does not require unnecessary history permissions.
- **Retries:** In legacy intake, an @ mention and a configured reaction on the same message produce only one draft. Duplicate edits do not advance the version. After the draft and pending prompt are persisted, a redelivery can resume a failed reply without another model call or automatic ticket creation.
- **Tickets:** Do not leak data across projects or append without confirmation. An authorized owner or assignee can update status. Only the owner can change assignment or priority.
- **Card previews:** Check Feishu, Telegram, and text fallback locally. Preview tools cannot send or modify tickets. No real Telegram bot runs.
- **QR wizard:** Check new registration, failed binding, resume, and exit with mocks. This does not verify a live Feishu tenant.

## Containers and persistence

```sh
sh scripts/docker-smoke.sh
```

The script checks the health endpoint, built TypeScript assets, and volume persistence across container replacement with a synthetic configuration. `--config-only` checks Compose syntax when Docker is unavailable; it is not a container pass. The host HTTP port binds to loopback; the deployer owns HTTPS ingress.

## Dedicated Feishu test tenant

1. If testing web, configure the real HTTPS callback and exercise login, logout, and re-login. Check membership using two test accounts. Use the same app for OAuth, bot, and membership queries because `open_id` is scoped to the app.
2. Pair the test bot and verify DM `/help`. Add it to the bound test group and exercise an @ mention, command, and, in legacy mode, the configured reaction. Test stale and repeated confirmations, a different user clicking, and malformed input.
3. Remove a group member and wait for membership refresh. Group-derived permission should disappear while explicitly granted access remains. A membership lookup failure must not grant access.
4. Use synthetic model inputs, including email, phone, and credential-like text, to verify redaction. Confirm projects that disable external models make no outbound model request.
5. Record platform delivery, model/draft processing, and confirmed ticket creation separately for default, explicit-trigger, and opt-in full-group modes. The project setting does not govern Feishu delivery itself.
6. Test restart and retry in the mode in use. The default bounded in-memory queue can lose received but unprocessed events. With the optional [durable inbox](feishu-discussion-inbox.md), accepted eligible events survive a restart, but Feishu may not redeliver unaccepted ones. An uncertain reply can show a duplicate confirmation prompt; it must not create a second ticket.

## Separate or future behavior

The records, board, and desk views share accounts and data. The `candidate/card-rollout` short-lived draft link does not change default behavior. Project notification policies and exportable audit records are not part of this checklist.
