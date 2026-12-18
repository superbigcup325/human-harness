# TypeScript workbench frontend

English · [简体中文](README.zh-CN.md)

The UI uses React, Vite, semantic HTML, CSS, and Lucide icons. There is no runtime CDN; the workbench serves the UI and static assets from its own origin.

## Three views

- **Records:** A compact sortable list for looking up tickets and scanning by priority, date, or recent ticket number.
- **Board:** Three status columns with summary, assignee, and deadline. Use the permission-checked details form to change status, not drag-and-drop.
- **Desk:** Keep the queue on the left while opening successive tickets on the right. Read acceptance criteria and audit history in the detail pane.

The URL records the selected view. On narrow screens the board stacks, records become readable blocks, and the desk queue moves above the details. All three views share search, status filters, draft review, and audit data.

## Run locally

```sh
npm ci
npm run build
npm run dev
```

The build writes `dist/`, served at `/app/`. Vite proxies sign-in, sign-out, and `/api` to `127.0.0.1:8080` in development. The regular entry requires Feishu sign-in; the Go server checks permissions and draft confirmation.

`/app/?demo=1` opens a clearly labeled local demo. Append `&view=records`, `&view=board`, or `&view=desk`. Search, status changes, and draft confirmation in the demo make no API requests; reload to reset its data.

## Check the demo

1. Switch between the three views and both demo projects.
2. Search and sort tickets, change one status, and inspect the audit trail.
3. Create a draft with missing fields; confirmation should not appear. Supply a priority, a date or explicit no-deadline value, and acceptance criteria, then confirm.
4. Verify that the demo never calls `/api`; at 390 px, check for horizontal overflow. The build also runs TypeScript checks.
