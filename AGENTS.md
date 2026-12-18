# Human Harness repository guide

## Language

- Use English for commit messages, issue and pull request titles and bodies, source identifiers, maintainer-facing comments, and canonical repository documentation.
- Maintain a Simplified Chinese counterpart for user and developer documentation (except AGENTS.md and SKILL.md instruction files) using the same filename stem and a `.zh-CN.md` suffix. Link both directions. When changing behavior, commands, defaults, or deployment guidance, update both versions in the same change. Examples may intentionally show localized input.
- Repository language does not change the bot's reply language or existing UI localization. Do not translate runtime strings or test fixtures just to satisfy a documentation rule. Treat changes to model prompts, parser keywords, and user-visible text as behavior changes, not translation-only work.

## Behavior and boundaries

- Before implementation, state what triggers the change, what the user should see afterward, and what must stay unchanged. Ask about unresolved choices and, when useful, agree on a measurable target and its conditions before writing code.
- Keep classification, authorization, and action separate. Resolve identities, project membership, destinations, and credentials from trusted application context. Do not leak private messages into groups or data across projects.
- Workbench v1 is read-only. Select one configured provider, enforce permission before querying, and do not fan out. A ticket create or append requires the requester's confirmation. Keep the web listener opt-in.
- Use isolated fixture data by default. Do not grant real Feishu scopes, send live bot messages, or use production credentials to validate a change without explicit authorization. Never commit tokens, real setup profiles, or private notes.

## Checks

- For Go changes, run relevant packages first, then `go test -race ./...` and `go vet ./...` as appropriate.
- For setup changes, run `bash scripts/feishu-pair-smoke.sh`; for routing, see [the local debug harness](docs/debug-bot.md). For UI changes, run `npm ci && npm run build` in `frontend/`.
- Report what was actually verified. A mock, syntax check, or local build is not live Feishu acceptance.
