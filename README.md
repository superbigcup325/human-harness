# Human Harness

English · [简体中文](README.zh-CN.md)

A Feishu bot that turns project discussions into tickets people can review and track. Run the bot on its own, enable the built-in web workbench if you need one, or connect the workbenches your teams already use.

[Telegram private chats](docs/telegram.md) also support local ticket commands and confirmation buttons. Run Telegram alone or alongside Feishu.

Both bots read formatted messages as plain text and discard incoming styles. Feishu also reads post titles, paragraphs and link labels, skipping attachments and hidden link targets. Help highlights commands on both platforms. Feishu workbench results, Telegram ticket lists and Telegram draft previews use bold headings.

[Project memory](docs/commands.md#project-memory-feishu-opt-in) is opt-in on Feishu. Leads can confirm group decisions, publish shared notes, and maintain checklists and dated observations.

## See it in action

**In a project group**, select the bot using Feishu's mention picker:

| Say this | What happens |
| --- | --- |
| `@Bot What did we decide, and what's still open?` | Summarizes the current topic, or recent messages in the same group. Reading history requires project opt-in and Feishu permission. |
| `@Bot Draft a ticket: tapping Export on Android does nothing.` | Prepares a draft for the bound project. Add missing details and explicitly confirm a new ticket or an append. |
| `@Bot Can you follow up on this?` | Offers **Summarize** or **Draft a ticket** instead of guessing. |

You can take a recap to a ticket by selecting an action item, reviewing the draft, and confirming it. **A summary or draft never creates a ticket by itself.**

**In a DM**, no mention is needed. Ask “What work is assigned to me in Android?” or use `/work android`. Use `/projects` to see your available projects. When multiple projects are possible, the bot asks you to choose. Personal results stay in the DM, and DMs do not read group history.

Natural-language routing needs a configured model. Slash commands still work; see the [command reference](docs/commands.md) and [intent workflow](docs/intent-workflow.md).

## Start with the Bot only

For a fresh Feishu test app, run `bash scripts/feishu-pair.sh` for [guided QR setup and DM pairing](docs/feishu-pair.md). For an existing app, use the manual setup below.

1. Copy `config.example.json` to `config.json` and `.env.example` to `.env`. Set the Feishu app, tenant, project membership and group binding. Supply `FEISHU_APP_SECRET` and a random `WORKBENCH_SESSION_KEY` of at least 32 characters.
2. Enable the bot and its WebSocket event subscriptions in a Feishu test tenant. Add it to the bound group, then run:

   ```sh
   docker compose up --build -d
   ```

The built-in web workbench is **off by default**. Bot-only mode opens no HTTP port; verify it with a Feishu DM or group mention instead of `/healthz`. See the [acceptance guide](docs/acceptance.md).

## Choose your workbench

**Built-in web workbench.** Set `"web": {"enabled": true}` and an HTTPS `public_url`. Register its `/oauth/callback` in Feishu, then run:

```sh
docker compose -f compose.yaml -f compose.web.yaml up --build -d
curl -fsS http://127.0.0.1:8080/healthz
```

Existing web deployments must opt in on upgrade. The data volume stays the same.

**External workbenches.** One bot can connect projects to different backends. Give each project a description and a provider ID. Each provider has its own origin, credential reference, and optional `path_prefix` and `paths` overrides. For example, a prefix of `/api/v2` and a work path of `/issues/assigned` produce `POST /api/v2/issues/assigned`, with the same request and response contract.

External providers are **read-only**. Queries go to the selected provider, not to all of them. Confirmed tickets still belong to Human Harness; the bot does not create or update tickets in the external system. See the [provider contract](docs/workbench-v1.md) and [two-provider configuration example](docs/workbench-v1.multi.example.json).

## Documentation

- [Feishu setup and QR pairing](docs/feishu-pair.md)
- [Command reference](docs/commands.md) and [intent routing](docs/intent-workflow.md)
- [Discussion summaries and the durable inbox](docs/feishu-discussion-inbox.md)
- [External workbench API](docs/workbench-v1.md) and [adapter skill](skills/workbench-provider-adapter/SKILL.md)
- [Acceptance checklist](docs/acceptance.md) and [repository guide](AGENTS.md)

## Configure and test

- **Model:** choose Claude or an [OpenAI-compatible API](docs/model-api.md). The sample project disables external models; enable them only where appropriate.
- **History:** [enable on-demand history](docs/feishu-discussion-inbox.md) only for the projects that need it. The bot does not collect messages in the background. You can pass text to `/summary` without history access.
- **Debug:** run the [loopback-only Bot harness](docs/debug-bot.md) to send fixture messages and check replies or cards against mock providers, without using a real Feishu account.

Source available for noncommercial use under the [PolyForm Noncommercial 1.0.0 license](LICENSE).
