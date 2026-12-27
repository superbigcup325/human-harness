# Intent routing workflow

English · [简体中文](intent-workflow.zh-CN.md) · [Back to the README](../README.md) · [Command reference](commands.md)

Natural language is an alternative to slash commands, not a replacement for them.

| Request | Result |
| --- | --- |
| In a project group: “@Bot What did we decide?” | Summarize the current topic or a bounded slice of recent group messages, if history is enabled. |
| In a project group: “@Bot Draft a ticket for that Android export bug.” | Prepare a draft. If it refers to the current discussion, the bot can pull authorized context when history is enabled. A person still confirms creation or an append. |
| In a direct message: “What work is assigned to me?” | In multi-workbench mode, offer the accessible projects without contacting any provider. Naming a local project, e.g. “What is assigned to me in Research Desk?”, selects only that project. The legacy single-provider configuration keeps its original scope. |
| In a project group: “@Bot Can you follow up on this?” | Offer “Summarize” and “Draft a ticket” without doing either. Only the original requester can choose, once, within five minutes. |

## Two stages

1. **Recognize.** The bundled [intent routing skill](../skills/intent-routing/SKILL.md) classifies the current, redacted request only. For example, it returns `{"intent":"summarize"}`. The application rejects unknown or duplicate fields and unrecognized values. Models receive no chat history or tools during classification. The JSON is internal, not a message posted into the group.
2. **Execute.** The host checks membership and the bound conversation, then invokes the existing summary, draft, or query path. It never takes a project, account, destination, or write permission from model output. Clear read-only requests run immediately; writing a ticket still needs the draft owner's confirmation.

Natural requests to the bot in a group require a real mention. Existing explicit commands, direct replies to one's own draft, and configured legacy intake paths are unchanged. Group requests for project or personal work lists are redirected to DMs. Projects with `no_external_model: true` do not call the intent classifier. History remains opt-in. The standalone test bot can opt into natural requests from its paired owner in the pinned DM and test group with `feishu.direct_lab.natural_intents: true`; the configured owner, test group and mention boundaries still apply. An unresolved choice is local to its running instance, so after a restart the user must ask again.

## Conversation capabilities

| Capability | Private message | Project group |
| --- | --- | --- |
| Summarize project history | No; direct the requester to the source group | Yes after a real mention, with project opt-in and Feishu permission |
| Prepare a draft | Yes, for an authorized project; no history reads | Yes, in the bound project; eligible requests may use its history |
| Query accessible projects or personal assignments | Yes; list local authorized bindings, then query only the selected read-only workbench | No; redirect the requester to private chat |
| Clarify an ambiguous request | Ask whether they want projects, assignments, or a draft | Offer a one-time summary/draft choice card |

There is one classifier and no per-channel model profile. The host's intent tool catalog binds each recognized intent to a permitted handler based on verified chat type. To add a capability, register its handler only in the allowed conversation types and test both allowed and denied paths. The private draft handler uses only the text provided in that DM and does not call the group-history adapter.

### Optional memory routing

[Project memory](commands.md#project-memory-feishu-opt-in) uses local commands and a narrow question pattern before intent classification. It sends no memory to the classifier. Summary hints require explicit confirmation to save anything. Draft references are display-only. Neither can change the provider, destination, or ticket confirmation rules.

Explicit `/memory` and `查记忆` commands stay local even when memory is disabled. They never trigger ticket extraction.
