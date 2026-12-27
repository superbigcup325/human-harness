# Feishu bot command reference

English · [简体中文](commands.zh-CN.md) · [Back to the README](../README.md)

In a project group, select the bot with Feishu's mention picker. Typing the literal text `@Bot` does not count as a mention. The examples use `PROJECT_ID`, `DRAFT_ID`, and `SUMMARY_ID` as placeholders; replace them with the IDs returned by your bot or workbench.

## Group chat

| Command | What it does |
| --- | --- |
| `@Bot /help` | Shows the commands for this group. |
| `@Bot /ticket Login times out after sign-in` | Drafts a ticket for this group's bound project. Confirm on the card to create or append a ticket. |
| `@Bot /summary` | Summarizes the current topic, or recent messages in this group if there is no topic. The project must enable `summary_history` and the Feishu app must have history access. |
| `@Bot /summary TEXT` | Summarizes only the text you provide. It does not read history. |
| `@Bot /summary fill DRAFT_ID DETAILS` | Adds details to a draft created from a summary action. Only the draft owner can use it in the source group. If draft extraction is disabled, edit the draft in the web workbench. |
| `@Bot /summary show SUMMARY_ID` | Shows a saved summary in the source group. History-based topic summaries can only be shown inside their original topic. |

To turn a discussion into a ticket, select an action on the summary card, complete the draft, then confirm. The summary and draft steps do not create a ticket.

## Direct message

| Command | What it does |
| --- | --- |
| `/help` | Shows the commands available in DMs. |
| `/ticket PROJECT_ID DESCRIPTION` | Drafts a ticket in the specified project. |
| `/projects` | Lists your locally accessible projects with a workbench binding, without calling a provider. |
| `/projects PROJECT_ID [CURSOR]` | Looks up that project on its configured provider. |
| `/work [PROJECT_ID] [CURSOR]` | Lists your assigned work for one project. You can omit the ID if only one project is available. |

These [read-only workbench queries](workbench-v1.md) are DM-only. Use the local project ID and follow the bot's continuation command for the next page. If your deployment still uses the single `workbench_provider` setting, use `/projects [CURSOR]` or `/work [CURSOR]` as before.

For test setup or operational commands, see [test bot pairing](feishu-pair.md) and [discussion intake and recovery](feishu-discussion-inbox.md).

## Project memory (Feishu, opt-in)

Set `memory.enabled` to true at both the top level and on each participating project, then restart. In the bound group, mention the bot and use these commands.

- A project lead can propose `/memory add decision Only query the bound workbench`. Other types are `knowledge` and `open` (unresolved). Keep the text within 500 characters. Only submit material suitable for the entire group.
- The same lead must mention the bot with the exact `/memory confirm TOKEN` in that group within five minutes. Restarting invalidates pending previews. Summaries never count as confirmation.
- Use `/memory find workbench` or `查记忆 workbench` for literal matches on current decisions and knowledge. Use `/memory list open` for unresolved questions and `/memory show 1` for the current version and source message ID.
- Lists show ten entries per page, newest ID first. Follow the suggested command, for example `/memory list open 12` for open questions with IDs below 12.
- Use `/memory history 1` to see up to ten versions, newest first, with UTC timestamps, sources and expiry markers. Follow the suggested command to page back. For example, `/memory history 1 4` shows versions before v4. The same access and source restrictions as `show` apply.
- To turn open question #1 into a decision, a lead can send `/memory resolve 1 Use the bound workbench` in the original group. Optionally put `until YYYY-MM-DD` before the decision text. Review the question and proposed decision, then confirm within five minutes. If the question changed, start again. Confirmation keeps the ID and audience, removes the question from `list open`, and preserves earlier versions as `open` in history.
- Leads can preview `/memory edit 1 Replacement text` or `/memory delete 1` and confirm separately. Versions remain in SQLite until deletion. Deletion removes all versions from memory, but cannot recall chat messages or backups.

Group entries stay in the original project and chat. Direct messages are read-only and require a project ID after `/memory`. The global `memory.defaults` and project `memory.overrides` maps accept `group.lookup` and `direct.lookup` (read), and `group.record` (preview). Use `off` to disable an action. Project settings take precedence. Lookup never calls an external model.

### Shared collections and optional prompts

Example top-level setting for two enabled projects with bound chats:

```json
{"memory":{"enabled":true,"defaults":{"group.discussion":"suggest","group.ticket_draft":"cite"},"collections":[
  {"id":"mobile","owner_project":"android","bindings":[{"project":"android","group":true},{"project":"ios","group":false}]}
]}}
```

In the Android group, a lead can mention the bot with `/memory publish mobile Use version tags` and confirm the audience. Write a standalone, shareable note. Both projects' members can search it in private with e.g. `/memory ios find tags`. Only the Android group can display it. The owner must have group access. Shared notes expose the collection and publication time to readers, without the original message ID. Only the owner group can edit or delete. Edits retain the original audience. Reload by restarting. Removing a binding blocks access. Adding a new destination does not grant historical access, but restoring an original binding restores access. Never reuse IDs for unrelated projects or collections.

Both optional prompts default to off and support project overrides. With an explicit mention, `suggest` adds a manual save hint to discussion summaries containing decisions. With `cite`, a completed group draft preview can cite one current record matching its title if group lookup is enabled. The reference stays out of ticket fields and model input.

### Checklists, dated values and expiration

Use these arguments after `/memory` in the bound group. Adds and edits use the same lead confirmation as decisions.

| Example | Result |
| --- | --- |
| `add item release todo Check exports` | Add one local checklist item. Use `edit 1 release done Check exports` to mark item 1 complete. |
| `items release todo` | Count matching items against the whole list. Use the suggested next page, e.g. `items release todo 11`. Filters are `all`, `todo`, and `done`. |
| `add data export-latency ms 2026-12-25 1.50` | Store a decimal snapshot with a metric, unit, observation date and source. |
| `data export-latency ms 2026-12-25` | Match all three fields exactly. Multiple observations are flagged for review. The newest ten entries are shown. |
| `add decision until 2027-03-31 Use the pilot workflow` | Include through that UTC date. Expired decisions and knowledge are omitted from searches and lists but marked when opened by ID. Repeat the date when editing to retain it. |

Use single tokens for list names, metric names, and units. Pages reflect current permissions and data, so restart a listing after concurrent edits. Local items and observations do not replace live workbench queries. Search matches all space-separated terms in any order, with decisions first and up to ten results. In a new group message, mention the bot and ask `之前工作台怎么定的？` to search for `工作台`. Synonyms are not inferred.
