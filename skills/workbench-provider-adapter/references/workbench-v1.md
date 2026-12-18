# Workbench v1 integration checklist

[简体中文](workbench-v1.zh-CN.md)

Use this quick reference offline. For full schemas and maintained examples, see the [protocol](https://github.com/superbigcup325/human-harness/blob/main/docs/workbench-v1.md), [OpenAPI](https://github.com/superbigcup325/human-harness/blob/main/docs/workbench-v1.openapi.json), and [two-provider configuration](https://github.com/superbigcup325/human-harness/blob/main/docs/workbench-v1.multi.example.json).

## Request and response

Both operations use authenticated, side-effect-free POST with JSON. The default paths are `/workbench/v1/projects` and `/workbench/v1/work`. The caller sends a dedicated bearer token and:

```json
{"subject":{"tenant":"demo-tenant","app_id":"demo-app","open_id":"ou_demo"},"project_ids":["mobile"],"limit":10,"cursor":""}
```

Return a JSON object containing an `items` array and an optional `next_cursor`. Each project item has `id` and `name`. Each work item has `id`, `project_id`, `title`, `assignee`, and `status` (`todo`, `in_progress`, or `done`). The returned `assignee` is the request subject's Feishu `open_id`, after mapping and verifying that it corresponds to the workbench assignee. Use `items: []` and no next cursor at the end. Do not add response fields or emit rows outside the request scope.

Authenticate the caller, look up the full identity tuple using trusted data, and intersect the supplied project IDs with that account's current permissions. For `work`, filter by the mapped assignee as well. **Apply filters before pagination**, not to a page of unscoped work. Limit is 1–10. Bind the opaque cursor to the account, operation and project scope; recheck permissions on every page. Use 400 for malformed input or an unusable cursor, 401 for bad credentials, 403 for unknown/unauthorized identity, 429 for rate limits, and 503 for temporary outages. Do not serialize provider diagnostics back to the bot.

## Bind the result

Merge this fragment into the existing authorized deployment configuration, not into real credentials or production secrets:

```json
{
  "workbench_providers": {
    "mobile-desk": {
      "origin": "https://desk.example.invalid",
      "token_env": "WORKBENCH_PROVIDER_MOBILE_TOKEN",
      "path_prefix": "/integrations",
      "paths": {"projects": "/visible-projects", "work": "/my-work"}
    }
  },
  "projects": [{
    "id": "android",
    "name": "Android",
    "description": "Android releases and app regressions",
    "membership": "list",
    "members": ["ou_demo"],
    "workbench_provider_id": "mobile-desk",
    "workbench_project_id": "mobile"
  }]
}
```

The resulting work URL is `https://desk.example.invalid/integrations/my-work`. Omit overrides to keep the default operation paths. Set the provider's dedicated token through the nominated environment variable or its `_FILE` variant. `workbench_project_id` is optional when local and remote IDs match. The old single-provider configuration is still supported; do not mix it with named providers.

## Report a useful verdict

For each operation, identify the current method/path or internal query, the target method/path, identity and permission evidence, fields/status/cursor transforms, and which code would change. Then show the local project binding, no-fan-out behavior if applicable, and a short test ledger: **passed**, **failed**, **not run**, or **blocked**. If authorization or pre-pagination scoping cannot be shown, the result is not ready.

When handing back acceptance, use a compact record: **scenario**, **confirmed or proposed expectation**, **actual result and evidence**, **verdict**. Example with synthetic data: “Alice asks for Android work; expected only Alice's Android tasks and zero calls to Ops; mock returned one matching task, Android called once, Ops called zero times; passed locally, live tenant not tested.”
