---
name: workbench-provider-adapter
description: Assess or implement a read-only adapter from an existing workbench, ticket system, or internal API to Human Harness Workbench v1. Use to map existing endpoints, choose configuration-only routing versus a thin adapter, or add the missing project and assigned-work queries. Not for ticket writes or Feishu bot deployment.
---

# Adapt an existing workbench

[简体中文](SKILL.zh-CN.md)

Work in the user's target workbench. Keep its UI, storage, and business rules. Human Harness is the caller; the target workbench or its adapter is the provider. Read [the v1 integration checklist](references/workbench-v1.md) before recommending or changing an interface.

## Inspect before choosing an approach

Read the current OpenAPI or routes, service-level authorization, user/project mapping, and query tests. Prefer code and sanitized fixtures to a live endpoint. Work out:

- Which queries already return visible projects or work assigned to one user?
- How could a trusted lookup map Feishu `(tenant, app_id, open_id)` to the caller's real account? Which layer enforces project permissions and assignee filters?
- Do the HTTP method, request fields, response fields, and pagination semantics actually match v1?

Record a path, symbol, test, or documented contract for each conclusion. If no source or contract is available, say what is missing; do not label the interface compatible by guessing.

## Agree on the behavior before implementation

While clarifying the request, describe what should happen after the change: who triggers it, under what conditions, what they see or receive, and what must stay unchanged. Confirm any consequential assumption about routing, access, fields, or failure behavior with the user before implementing it. Keep inspecting unaffected parts while waiting.

- When a measurable outcome would help decide whether the change meets the request, ask for the target during this same conversation. Ask about the measure and its conditions, not just the number: for example, how many provider calls one lookup may make, or what response time is acceptable under a stated workload. Do not invent a threshold or force a number where an observable example is enough.
- If the user has already specified the behavior and any relevant target, restate them briefly and proceed without asking again. If a target is still open, label it as proposed or unresolved; do not treat existing behavior, silence, or a passing fixture as agreement.
- After implementation, compare the observed result against the agreed behavior and targets. A fixture can verify the implementation under test; it cannot replace requirements confirmation or prove behavior in a live tenant.

For example: “When Alice asks for her Android work, should the bot return only her Android assignments and contact only the Android provider? For one page, should we expect exactly one Android provider call and zero Ops calls?”

## Pick the smallest valid change

| Evidence | Recommendation |
| --- | --- |
| Same two read-only POST operations, same authentication, fields, access rules and paging; only paths differ | **Configuration only.** Set `path_prefix`, `paths.projects` and/or `paths.work`. Do not change the target repository. |
| Existing services already cover both queries, but the verbs, identity exchange, field names, status values or cursor shape differ | **Thin adapter.** Add two v1-facing handlers, map data at that boundary, and call the existing authorized query services. Preserve the current API. |
| A query is missing but authoritative access controls and identity mapping exist | **Add the missing read route.** Reuse the existing access rules; do not rebuild the workbench. |
| There is no trusted identity mapping or no way to scope/filter before pagination | **Blocked.** Identify the missing authority or query capability; do not expose the workspace under a shared token. |

A path alias cannot fix a GET/POST, request body, identity, field, or authorization mismatch. Do not report “config only” if an existing endpoint merely returns a list that looks similar.

## Deliver and verify

- For an assessment, return the recommendation, a two-row mapping table (existing route/service → v1 operation, identity/scope, transforms, remaining gaps), and an example Human Harness binding with placeholders. Don't change files unless implementation was requested.
- For implementation, mock the provider or use an authorized isolated instance. Verify correct project/assignee filtering, unknown or revoked identity, denied projects, stable pagination, invalid cursors, and a failed provider response. When more than one provider is configured, verify one query reaches only the selected provider with its own credential.
- Keep classification, routing and access separate: the model does not choose addresses, credentials, account mappings, or an authorized scope. No ticket creation or state changes belong to v1. Do not probe a production endpoint, send real customer data, or deploy an adapter merely to assess compatibility.
- Report which cases were actually run and which require access to the real deployment. Never put tokens in configuration examples, logs or chat.
