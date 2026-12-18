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
| `/projects` | Lists projects you can access through the configured workbench provider. |
| `/work` | Lists work assigned to you through the configured provider. |
| `/projects CURSOR` or `/work CURSOR` | Continues the same query with the cursor returned on the previous page. |

The last three entries require a [read-only workbench provider](workbench-v1.md). These queries are DM-only.

For test setup or operational commands, see [test bot pairing](feishu-pair.md) and [discussion intake and recovery](feishu-discussion-inbox.md).
