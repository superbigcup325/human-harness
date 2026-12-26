# Telegram private chats

[简体中文](telegram.zh-CN.md) · [Overview](../README.md)

Telegram is off by default. The adapter uses [Bot API long polling](https://core.telegram.org/bots/api#getupdates). Run one poller per token with no active webhook. It needs outbound HTTPS only.

1. Create a bot with @BotFather. Set `TELEGRAM_BOT_TOKEN` in the process environment or set `TELEGRAM_BOT_TOKEN_FILE` to a readable secret file. Keep tokens out of JSON and version control.
2. For Telegram alone, save the following as `config.json` and run `go run ./cmd/workbench` from the repository root. No Feishu credentials, model or web listener are needed. For Compose use `/data/workbench.db` and supply the token in the private environment file.
3. Send `/start` privately to see your member ID. Verify the user's identity independently before adding an ID such as `telegram:123456789` to the project's `members` or `leads` array. Restart to reload. Usernames and Feishu group membership grant no Telegram access.

```json
{
  "telegram": {"enable_bot": true},
  "projects": [
    {"id": "demo", "name": "Demo", "membership": "list", "members": []}
  ]
}
```

For an existing Feishu deployment, add the same top-level `telegram` setting and member IDs. Both adapters share local tickets. The isolated Feishu direct lab cannot run alongside Telegram.

## Try a private chat

```text
/projects
/list demo
/new demo Export fails | Tap Export and nothing happens | P2 | 2027-01-31 | CSV downloads
/append demo 123 Android | Reproduced on Android | Verify on device
```

Use spaces after commands and project IDs. Separate fields with `|`. Priorities range from P0 to P3. Use `不限` for no deadline. Replace 123 with an open ticket ID. Review the preview and press the button to submit. An append adds a record and preserves the ticket's priority and deadline. Send a corrected command for a new preview. Earlier previews remain actionable until confirmed or invalidated.

`/projects` shows up to 40 accessible project IDs. `/list` shows the ten newest local tickets. Group chats, media, model routing and external workbench queries are outside this adapter. If a receipt is lost, retry the same button to get the ticket number without writing twice.
