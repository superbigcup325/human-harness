# Turn Feishu discussions into tickets

English · [简体中文](feishu-discussion-inbox.zh-CN.md)

For everyday commands, see the [command reference](commands.md).

In a bound project group, use a real @ mention and say `@Bot /summary` or `@Bot What did we decide?`. History reads require `summary_history: true` for the project:

- Inside a topic, read only that topic and reply there.
- Outside a topic, read only messages from this group in the preceding 30 minutes.
- Fetch at most 30 messages without paging or downloading attachments. Filter bot messages, recalls, messages from other tenants, and messages after the request. Store selected excerpts and source IDs, not the full transcript. Do not collect history in the background.
- The [Feishu message history API](https://open.feishu.cn/document/uAjLw4CM/ukTMukTMukTM/reference/im-v1/message/list) requires `im:message.group_msg` and the base message-read permission required by that API. Permission to receive @ events is not enough. If scope or permission is missing, explain the limitation without falling back to another conversation. Inform group members before enabling history and decide per project whether redacted excerpts may go to an external model. `no_external_model` still prevents external model use.

You can paste the text directly after `/summary` instead:

```text
@Bot /summary 已定：Keep the existing notification entry point.
待确认：Who will verify the change?
行动项：Run an Android regression check.
```

The labels above are literal input markers for the local parser. When text is pasted, the bot summarizes only that text, with no history read. Both paths list decisions, open questions, and actions. Projects with `no_external_model` can use the explicit categories above.

Selecting an action creates a draft, not a ticket. Fill in missing information on the draft page, or have the draft owner send `@Bot /summary fill DRAFT_ID DETAILS` in the original group. Priority, due date, and acceptance criteria are still required; only the confirmation card creates or appends to a ticket. The ticket audit records the summary ID. Authorized members can use `@Bot /summary show SUMMARY_ID` in the original group to see the source.

## Optional durable Feishu inbox

For a bot deployment, add a dedicated writable data file to the existing `feishu` object, e.g. `"inbox_path": "/data/feishu-inbox.db"`. Inject a unique deployment key: 32 random bytes encoded as 64 hex characters in `FEISHU_INBOX_KEY` or via `FEISHU_INBOX_KEY_FILE`. Do not reuse the session key or commit the real configuration. Only the service account should be able to write the directory. Leave the path unset to keep the in-memory mode.

The durable mode stores explicitly authorized messages only, not ordinary group traffic. It redacts and encrypts the input before storing it and does not require history-read permission. Reaction triggers are not processed in this mode; card confirmation stays synchronous. Acknowledgment means this instance persisted receipt, not that Feishu guarantees redelivery or that a ticket exists.

With the same configuration and deployment key, operators can use:

```sh
workbench inbox list
workbench inbox replay EVENT_ID
workbench inbox resolve EVENT_ID --discard
workbench inbox resolve EVENT_ID --retry-confirmed-not-sent
```

Listing shows metadata for failed and uncertain events only. Ordinary replay is restricted to events that did not reach processing with possible side effects. If delivery is uncertain, verify both Feishu delivery and ticket state; retry only after confirming nothing was sent or committed. An uncertain event holds later work in that conversation, not in unrelated conversations. See [retention and capacity](../internal/inbox/README.md).
