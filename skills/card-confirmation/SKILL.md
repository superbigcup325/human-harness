---
name: card-confirmation
description: Prepare a clear, portable ticket preview while keeping rendering, authorized delivery, and human confirmation separate.
---

# Card previews and human confirmation

[简体中文](SKILL.zh-CN.md)

1. Models may use the pure local `preview_card` tool to validate a title and body. It does not accept identity, project, conversation, platform, buttons, or tokens. It cannot send or modify anything.
2. Only the trusted application may turn a preview into an authorized Feishu or Telegram message. Resolve destinations from verified events or configuration and check the tenant, project, conversation, and allowlist. Never take a destination from chat or model output. Do not silently enable live delivery for a new platform.
3. Generate a random, short, opaque action reference on the host. Bind it server-side to the requester, tenant, project, source conversation, draft revision, action, candidate ticket, and expiry. Other readers may see the button but cannot use it on the requester's behalf.
4. On callback, verify the actor and platform context, then recheck access and draft revision. Reject stale, expired, and unauthorized actions. Repeat clicks return the original outcome. Creation and append are distinct actions; only an unfinished ticket in the same project can receive an append.
5. For Telegram, use an inline keyboard, plain-text content, and a callback of at most 64 bytes. A future live integration should call `answerCallbackQuery` to dismiss the spinner, not treat it as business success. Text-only channels show a preview and direct the user to the original draft without executable references.
6. Reuse the existing Feishu adapter and event verification. Platform user IDs are not interchangeable; do not bind identities by display name.
7. Return the ticket number only after the trusted business service reports success. Never log tokens or full group transcripts.

References: [Feishu interactive cards](https://open.feishu.cn/document/uAjLw4CM/ukzMukzMukzM/feishu-cards/quick-start), [Telegram InlineKeyboardButton](https://core.telegram.org/bots/api#inlinekeyboardbutton), and [answerCallbackQuery](https://core.telegram.org/bots/api#answercallbackquery).
