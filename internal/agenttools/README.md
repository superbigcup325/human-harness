# Ticket card previews

English · [简体中文](README.zh-CN.md)

Both bots use `internal/richtext` to mark headings and commands. Feishu sends these spans as styled text nodes in a `post`. Telegram uses `TelegramMessage` to calculate UTF-16 entity offsets and leaves `parse_mode` unset. User and model text stays literal. The Telegram bot uses this renderer for draft previews. Feishu ticket confirmations still use the existing interactive card and callback format.

`Registry` exposes only `preview_card` to models. The tool accepts a title and body and rejects unknown or duplicate fields. A `Preview` cannot send, look up, or modify anything. The application still redacts and limits content and checks project and conversation access.

The trusted host can call `Render(Feishu|Telegram|Text, preview, actions)`. Output has no destination. Buttons require an opaque host-created action reference: Feishu uses `agent_card_ref`; Telegram uses `wb1:` followed by the same reference, within 64 bytes total. Plain-text fallback contains no reference, command, or confirmation action.

For future integration, bind short server-side references to actor, conversation, project, draft revision, and action. Reuse the existing confirmation mechanism. Audit local previews separately from real delivery. `go test ./internal/agenttools` covers rendering, fallback, limits, and the allowlist without network or credentials.

References: [Feishu interactive cards](https://open.feishu.cn/document/uAjLw4CM/ukzMukzMukzM/feishu-cards/quick-start), [Telegram Bot API](https://core.telegram.org/bots/api#inlinekeyboardbutton), and [go-telegram/bot example](https://github.com/go-telegram/bot/blob/main/examples/inline_keyboard/main.go). The references informed data shapes; this module includes no Telegram SDK or copied sample code.
