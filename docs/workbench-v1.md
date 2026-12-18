# Workbench v1: external query contract

English · [简体中文](workbench-v1.zh-CN.md)

Human Harness is the **caller**. A ticket system, spreadsheet backend, or workbench can be the **provider**, regardless of its language, UI, or database. The contract offers two read-only operations, for projects and personal assignments. It does not create tickets, update status, or let a model select an endpoint. The web UI and local `/ticket` confirmation workflow are unchanged.

## Connect multiple providers

1. Implement both read-only POST operations. Start with the [standalone Python standard-library example](../examples/workbench-provider/server.py) and replace its fixture identities, access rules, and queries. The example listens on `127.0.0.1` at the default routes. For custom paths, either forward through a reverse proxy or implement a thin adapter.
2. Use the [two-provider configuration](workbench-v1.multi.example.json). Name each entry in `workbench_providers`; on each local project set `workbench_provider_id`, optionally `workbench_project_id` (defaults to the local ID), and optionally `description`. The local project still controls access.
3. Give each provider a separate random token, at least 32 characters without spaces. Set `token_env` to an environment variable **name** matching `WORKBENCH_PROVIDER_*_TOKEN`. Supply the token through that variable or its `_FILE` equivalent outside JSON. Never reuse a Feishu or session secret. The Python example reads its own matching token from `WORKBENCH_PROVIDER_TOKEN`. No configured provider means no external requests.

| Local project | Provider | Remote project ID | Actual project / work paths |
| --- | --- | --- | --- |
| `ops` | `ops-desk` | `operations` | `/workbench/v1/projects` / `/workbench/v1/work` |
| `research` | `lab-desk` | `research` | `/gateway/catalog/projects` / `/gateway/tasks/assigned` |

Use an HTTPS origin. For development, numeric loopback HTTP is allowed; loopback inside a container is the container itself. An optional `path_prefix` precedes either whole operation path; `paths.projects` and `paths.work` replace their default paths. They are not alias lists, and the bot does not discover routes. Paths use nonempty ASCII segments separated by slashes, with letters, digits, and `._~-` in each segment. A path must start with `/`. Reject duplicate slashes, trailing slashes, absolute URLs, standalone dot segments, percent escapes, backslashes, query strings, fragments, and identical operation paths.

### Feishu direct messages

- `/projects` lists permitted local projects with a provider binding, without a network request. Use `/projects PROJECT_ID [CURSOR]` for a scoped remote lookup.
- `/work [PROJECT_ID] [CURSOR]` lists assignments, including completed work, for one authorized project. Only bare `/work` can select a single visible candidate automatically. When the project is ambiguous, ask for a selection. Never fan out or reveal unauthorized projects. To page, repeat the original operation with the project and cursor shown by the bot.
- Natural-language queries match one authorized local name or ID explicitly; an unknown or misspelled name falls back to visible choices, not a provider call. Models never receive addresses or credentials. Groups cannot query personal assignments. Ticket creation remains local and requires confirmation.

### Legacy configuration

The original single `workbench_provider` with `origin` and a `projects` allowlist still works. Every ID must exist in local `projects`. Use `WORKBENCH_PROVIDER_TOKEN` or its `_FILE` equivalent. The original `/projects [CURSOR]` and `/work [CURSOR]` behavior is unchanged. Do not mix the two configuration modes.

## HTTP operations

| Read-only operation | Default route | Example `items` entry |
| --- | --- | --- |
| List projects visible to the caller | `POST /workbench/v1/projects` | `{"id":"sample","name":"Example project"}` |
| List work assigned to the caller | `POST /workbench/v1/work` | `{"id":"10","project_id":"sample","title":"Check requirements","assignee":"ou_demo","status":"todo"}` |

POST keeps identity and scope out of the URL; both operations must be side-effect free. Send a dedicated bearer token and `Content-Type: application/json` and `Accept: application/json`. Example legacy request (multi-provider mode sends the single mapped remote project ID):

```json
{"subject":{"tenant":"demo-tenant","app_id":"demo-app","open_id":"ou_demo"},"project_ids":["sample","ops"],"limit":10,"cursor":""}
```

Authenticate the service, then map the full `(tenant, app_id, open_id)` tuple to a real account. A Feishu `open_id` is app scoped. Intersect the requested IDs with current permissions, filter work by mapped assignee, **then** paginate. A valid token alone never authorizes access to an account or project.

Return `200 application/json`, with `{"items":[]}` for an empty result. Omit `next_cursor` or return an empty string on the final page. Do not duplicate keys or return empty intermediate pages. Page size is 1–10. Bind opaque cursors to the subject, operation, and project scope and recheck access on each page. Cursors use 1–128 letters, digits, underscores or hyphens; they cannot contain secrets or serve as credentials. A work ID is unique only within a project and is not itself a cursor. Reject invalid or stale cursors with 400; retry without a cursor to restart paging.

Project IDs use the same character set as cursors, length 1–48. Work IDs allow dots as well, length 1–80. Names and titles are single-line plain text, length 1–160 characters. Valid statuses are `todo`, `in_progress`, and `done`. Do not return executable actions, link buttons, or destinations. Maximum request and response sizes are 32 KiB and 64 KiB respectively. Return 400 for bad input, 401 for bad credentials, 403 for unknown or forbidden subjects, 429 for rate limits, and 503 for outages.

The caller rejects redirects, out-of-scope or malformed results, and timeouts (five seconds), without echoing the provider body or falling back to another system. Check credentials on a 401, account mapping and permissions on a 403, and paths and data shape on a 404, redirect, or invalid response. Retry temporary outages later. No chat body, message or group ID, draft, or Feishu token is sent. Both local and provider authorizations apply. Keep v1 fields closed; use a new versioned path for incompatible changes.

## Try the loopback example

```sh
export WORKBENCH_PROVIDER_TOKEN="$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')"
python3 examples/workbench-provider/server.py --port 8091 &
pid=$!
printf 'Authorization: Bearer %s\n' "$WORKBENCH_PROVIDER_TOKEN" | \
  curl --retry 4 --retry-connrefused --retry-delay 1 --fail-with-body -sS http://127.0.0.1:8091/workbench/v1/work \
  -H @- -H 'Content-Type: application/json' \
  --data '{"subject":{"tenant":"demo-tenant","app_id":"demo-app","open_id":"ou_demo"},"project_ids":["sample","ops"],"limit":1,"cursor":""}'
kill "$pid"
```

Expect one matching assignment and a cursor. The demo identity is synthetic. `go test ./internal/workbenchapi ./internal/intake` covers loopback and scope boundaries. See the [OpenAPI schema](workbench-v1.openapi.json) and [local bot debugging](debug-bot.md) for end-to-end routing with two fixtures.
