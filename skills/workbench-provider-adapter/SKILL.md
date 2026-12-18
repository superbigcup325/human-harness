---
name: workbench-provider-adapter
description: Assess or implement a read-only adapter from an existing workbench, ticket system, or internal API to Human Harness Workbench v1. Use to map existing endpoints, choose configuration-only routing versus a thin adapter, or add the missing project and assigned-work queries. Not for ticket writes or Feishu bot deployment.
---

# Adapt an existing workbench

Work in the user's target workbench. Keep its UI, storage, and business rules. Human Harness is the caller; the target workbench or its adapter is the provider. Read [the v1 integration checklist](references/workbench-v1.md) before recommending or changing an interface.

## Inspect before choosing an approach

Read the current OpenAPI or routes, service-level authorization, user/project mapping, and query tests. Prefer code and sanitized fixtures to a live endpoint. Work out:

- Which queries already return visible projects or work assigned to one user?
- How could a trusted lookup map Feishu `(tenant, app_id, open_id)` to the caller's real account? Which layer enforces project permissions and assignee filters?
- Do the HTTP method, request fields, response fields, and pagination semantics actually match v1?

Record a path, symbol, test, or documented contract for each conclusion. If no source or contract is available, say what is missing; do not label the interface compatible by guessing.

## Confirm the expected behavior

Before recommending edits, state the caller-visible behavior in one or two concrete examples: who asks, for which project, what returns, and what must not happen. Check that it is clear whether the user wants assessment or implementation, what stays unchanged, and how they will recognize success.

- If an unresolved choice would change the route, authorized audience, visible fields, or acceptance criteria, ask one focused question with concrete options. Keep inspecting unaffected parts; do not implement the disputed behavior until confirmed.
- If the expected behavior is already clear, don't introduce a confirmation round just for the process. Verify it with a sanitized fixture when possible, then show **expected vs. observed** and the resulting verdict. If a result still needs the user's judgment, show it in the same conversation and ask them to confirm that specific result.
- Do not treat existing behavior, a passing mock, or silence as approval of a changed requirement. Clearly separate **confirmed expectation**, **observed result**, and **not yet verified**.

For example: “When Alice asks for her Android work, query only the Android provider, return only her Android assignments, and make no request to the ops provider. Does that match your expectation?” If the user already specified this, run the equivalent fixture and show the actual rows and provider call counts rather than asking again.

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
