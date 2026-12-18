# Human Harness

English · [简体中文](README.zh-CN.md)

Draft tickets in Feishu or create them manually in the web workbench. Both paths use the same project permissions, duplicate checks, confirmation flow, and audit log. The source is available for noncommercial use under the [PolyForm Noncommercial 1.0.0 license](LICENSE).

## Example workflows

In a project group, use a real mention and ask naturally, for example, “@Bot What did we decide?” or “@Bot Draft a ticket for that Android export bug.” See the [intent workflow](docs/intent-workflow.md). Slash commands still work.

- **Capture a bug while it is being discussed.** In the project group, send `@Bot /ticket The export button does nothing on Android`. Add reproduction steps and acceptance criteria to the draft. If there is a matching open ticket, confirm an append instead of creating a duplicate.
- **Turn a planning thread into follow-up work.** With on-demand history enabled, send `@Bot /summary` in the thread. Review what was decided and what is still open, select one action, then complete and confirm its draft.
- **Check what you own before stand-up.** DM the bot with `/work` to see assigned work, or `/projects` to see accessible projects. Both use the configured external workbench, without posting personal results to a group.
- **Log work without a bot or model.** Open the web workbench, select a project, and create a ticket manually. The same permission and audit rules apply.

See the [Feishu bot command reference](docs/commands.md) for exact syntax and which commands need configuration.

## Using the workbench

- The bot handles explicit mentions and supported ticket triggers in bound project groups, as well as direct messages. In the default intake mode, set `listen_all: true` and grant the corresponding Feishu permission to process ordinary messages without a mention. A reaction can trigger intake only on your own original message. The web workbench does not require the bot to be in the group.
- To select a project in a DM, send `/ticket PROJECT_ID DESCRIPTION`. The bot lists the available IDs if you have multiple projects. To add details, reply to your original message or edit the linked draft.
- A draft needs a description, verifiable acceptance criteria, a priority from P0 to P3, and a due date. Use `YYYY-MM-DD` or explicitly enter `不限` for no deadline.
- Review the draft before creating a ticket or appending to one. Edits invalidate old confirmation cards. Confirming the same draft again returns the same ticket number. The bot uses local character-bigram similarity to suggest up to three open tickets in the same project; it never appends automatically.
- Choose an explicit project roster (`membership: "list"`) or Feishu group membership (`"chat"`). Group membership is checked at the time of access. Leaving the group revokes access derived from that group; explicit member or lead access is unaffected. Signing in to Feishu does not grant project access by itself.
- Project leads can reassign tickets and change priority. Leads and assignees can move tickets between To Do, In Progress, and Done. Assignees are identified by Feishu Open ID.
- Projects with `no_external_model: true` do not call external models and can use the web workbench for manual intake. Other projects redact text before sending it to a model. Models extract draft fields; they do not access the database or decide permissions. Built-in redaction covers common email, phone, and credential formats, and can be extended in configuration. It is not a guarantee that every secret will be detected.

## Feishu discussion summaries and durable intake

In a bound project group with `summary_history: true`, use `@Bot /summary` to summarize the current topic or recent group messages on demand. Adding text after the command summarizes only that text. Turn an action item into a draft, then confirm before it becomes a new ticket or an addition to one. The bot does not collect history in the background. On-demand history requires a separate Feishu grant; durable intake itself does not require it and does not process reaction triggers. See the [usage and recovery guide (Chinese)](docs/feishu-discussion-inbox.md).

## Connecting another workbench (optional)

In a Feishu DM, use `/projects` to list projects and `/work` to see work assigned to you. The bot calls the provider you configure; the provider does not need this repository's UI or database. See the [read-only API contract and setup guide (Chinese)](docs/workbench-v1.md) and the [standalone reference server](examples/workbench-provider/server.py).

## Running locally

1. Copy `config.example.json` to `config.json`. Configure your projects, tenant, Feishu app, and HTTPS `public_url`. Web sign-in and the bot use the same Feishu app. Set the OAuth callback to `https://your-domain/oauth/callback` and have an HTTPS reverse proxy forward to local port 8080.
2. Copy `.env.example` to `.env`. Supply `FEISHU_APP_SECRET` and a random `WORKBENCH_SESSION_KEY` of at least 32 characters. For optional model extraction, configure Claude with `ANTHROPIC_API_KEY` or use a [OpenAI-compatible Chat Completions API](docs/model-api.md). Secrets can also be read from files via the corresponding `_FILE` variables. Do not commit real configuration or credentials.
3. To use the bot, enable it in the Feishu Open Platform and set up WebSocket event subscriptions. Enable message and card callbacks, plus reaction events if applicable. Grant message-send, individual-message read, and group-membership permissions as needed. Do not grant access to all group messages unless you enable that intake mode. Publish to a test tenant and add the bot to a group explicitly bound to a project.
4. Run `docker compose up --build -d`, then `curl -f http://127.0.0.1:8080/healthz` to check SQLite access. Data lives in a Compose volume by default. Without a configured domain and a real Feishu app you can test local behavior, but not the Feishu integration. See the [acceptance guide (Chinese)](docs/acceptance.md).

With Go 1.25+ and Python 3 (used by the provider reference tests), run `go test ./...` without production credentials. In a test tenant, verify sign-in, real group mentions, DMs, reactions where enabled, repeated clicks, cross-project access, access revocation after leaving a group, and persistence after restart.

## Architecture and references

- `internal/core`: Tickets, drafts, project permissions, duplicate checks, transactions, and auditing. Projects and group bindings are configured locally. Sharing one SQLite database across multiple service instances is not supported.
- `internal/feishu`: Feishu WebSocket events, APIs, and sign-in, built with the [official Go SDK](https://github.com/larksuite/oapi-sdk-go). See Feishu's docs on [WebSocket subscriptions](https://open.feishu.cn/document/ukTMukTMukTM/uYDNxYjL2QTM24iN0EjN/event-subscription-configure-) and [web sign-in](https://open.feishu.cn/document/ukTMukTMukTM/uETOwYjLxkDM24SM5AjN?lang=zh-CN).
- `internal/intake`: Bot triggers and confirmation cards. The Claude adapter follows [structured outputs](https://platform.claude.com/docs/en/build-with-claude/structured-outputs). Alternative adapters must return the same draft fields. Models do not grant access.
- `internal/web`: JSON API with a React and TypeScript frontend. It provides ledger, board, and duty-desk views, with server-rendered pages as a fallback. The organization of tickets and projects takes inspiration from [Plane](https://github.com/makeplane/plane), without copying its code.
- PostgreSQL, Telegram, automatic assignment, reminders, in-group permission management, general chat retention, and a dedicated role management UI are outside the initial scope. Administrators manage project permissions through versioned deployment configuration. Ticket changes are written to the audit log, which regular members cannot edit.

Third-party dependencies retain their own licenses. This repository's license does not grant commercial-use rights.
