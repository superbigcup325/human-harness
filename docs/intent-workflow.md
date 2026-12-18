# Intent routing workflow

[Back to the README](../README.md) · [Command reference](commands.md)

Natural language is an alternative to slash commands, not a replacement for them.

| Request | Result |
| --- | --- |
| In a project group: “@Bot What did we decide?” | Summarize the current topic or a bounded slice of recent group messages, if history is enabled. |
| In a project group: “@Bot Draft a ticket for that Android export bug.” | Prepare a draft. If it refers to the current discussion, the bot can pull authorized context when history is enabled. A person still confirms creation or an append. |
| In a direct message: “What work is assigned to me?” | Run the existing read-only workbench query. The configured provider and project access rules still apply. |
| In a project group: “@Bot Can you follow up on this?” | Offer “Summarize” and “Draft a ticket” without doing either. Only the original requester can choose, once, within five minutes. |

## Two stages

1. **Recognize.** The bundled [intent routing skill](../skills/intent-routing/SKILL.md) classifies the current, redacted request only. For example, it returns `{"intent":"summarize"}`. The application rejects unknown or duplicate fields and unrecognized values. Models receive no chat history or tools during classification. The JSON is internal, not a message posted into the group.
2. **Execute.** The host checks membership and the bound conversation, then invokes the existing summary, draft, or query path. It never takes a project, account, destination, or write permission from model output. Clear read-only requests run immediately; writing a ticket still needs the draft owner's confirmation.

Natural requests to the bot in a group require a real mention. Existing explicit commands, direct replies to one's own draft, and configured legacy intake paths are unchanged. Group requests for project or personal work lists are redirected to DMs. Projects with `no_external_model: true` do not call the intent classifier. History remains opt-in. The standalone test bot can opt into natural group requests with `feishu.direct_lab.natural_intents: true`; the configured owner, test group and mention boundaries still apply. An unresolved choice is local to its running instance, so after a restart the user must ask again.
