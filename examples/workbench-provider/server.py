#!/usr/bin/env python3
"""Runnable Workbench v1 template. Synthetic, read-only data; stdlib only."""
import argparse
import hashlib
import hmac
import json
import os
import re
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

# Replace this lookup with the provider's own identity mapping and per-project ACL.
# An open_id alone is not portable across Feishu apps or tenants.
ACL = {("demo-tenant", "demo-app", "ou_demo"): {"sample", "ops"},
       ("demo-tenant", "demo-app", "ou_other"): {"sample"}}
PROJECTS = {"sample": "示例项目", "ops": "交付项目", "private": "未授权项目"}
WORK = [
    {"id": "10", "project_id": "sample", "assignee": "ou_demo", "title": "核对需求", "status": "todo"},
    {"id": "11", "project_id": "ops", "assignee": "ou_demo", "title": "检查部署清单", "status": "in_progress"},
    {"id": "12", "project_id": "sample", "assignee": "ou_other", "title": "同事的任务", "status": "done"},
    {"id": "13", "project_id": "private", "assignee": "ou_demo", "title": "无权查看的任务", "status": "todo"},
]
ROUTES = ("/workbench/v1/projects", "/workbench/v1/work")


def query(route, body):
    if type(body) is not dict or body.keys() != {"subject", "project_ids", "cursor", "limit"}:
        raise ValueError
    sub, ids, cursor, limit = (body[k] for k in ("subject", "project_ids", "cursor", "limit"))
    if type(sub) is not dict or sub.keys() != {"tenant", "app_id", "open_id"} or not all(type(v) is str and 0 < len(v) <= 160 for v in sub.values()):
        raise ValueError
    if type(ids) is not list or not ids or not all(type(x) is str and re.fullmatch(r"[A-Za-z0-9_-]{1,48}", x) for x in ids) or len(ids) != len(set(ids)):
        raise ValueError
    if type(limit) is not int or not 1 <= limit <= 10 or type(cursor) is not str or not re.fullmatch(r"[A-Za-z0-9_-]{0,128}", cursor):
        raise ValueError
    local_acl = ACL.get((sub["tenant"], sub["app_id"], sub["open_id"]))
    if local_acl is None:
        raise PermissionError
    scope = local_acl.intersection(ids)  # Never trust the bot-supplied scope by itself.
    query_key = [route, sub["tenant"], sub["app_id"], sub["open_id"], sorted(scope)]

    def page_cursor(row):
        # A position, not a credential. Keep it within the wire format even
        # when work IDs contain dots, reach their size limit or repeat by project.
        key = [query_key, row.get("project_id"), row["id"]]
        return hashlib.sha256(json.dumps(key, separators=(",", ":")).encode()).hexdigest()

    if route == ROUTES[0]:
        rows = [{"id": p, "name": PROJECTS[p]} for p in sorted(scope)]
    else:
        rows = sorted((w for w in WORK if w["project_id"] in scope and w["assignee"] == sub["open_id"]), key=lambda w: (w["id"], w["project_id"]))
    start = 0
    if cursor:
        start = next((i + 1 for i, row in enumerate(rows) if page_cursor(row) == cursor), None)
        if start is None:
            raise ValueError  # Stale position or a cursor for a different query.
    page = rows[start:start + limit]
    return {"items": page, "next_cursor": page_cursor(page[-1]) if start + len(page) < len(rows) else ""}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass  # Do not log credentials or user queries.

    def answer(self, code, obj):
        data = json.dumps(obj, ensure_ascii=False).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Length", str(len(data)))
        if code == 405:
            self.send_header("Allow", "POST")
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        self.answer(405, {"error": "method_not_allowed"})

    def do_POST(self):
        if self.path not in ROUTES:
            return self.answer(404, {"error": "not_found"})
        expected = b"Bearer " + self.server.token
        if not hmac.compare_digest(self.headers.get("Authorization", "").encode(), expected):
            return self.answer(401, {"error": "unauthorized"})
        if self.headers.get_content_type() != "application/json":
            return self.answer(415, {"error": "unsupported_media_type"})
        try:
            n = int(self.headers.get("Content-Length", "0"))
            if not 0 < n <= 32768:
                return self.answer(413, {"error": "invalid_size"})
            data = json.loads(self.rfile.read(n).decode("utf-8"))
            page = query(self.path, data)
        except (ValueError, RecursionError):
            return self.answer(400, {"error": "bad_request"})
        except PermissionError:
            return self.answer(403, {"error": "forbidden"})
        self.answer(200, page)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", default=8091, type=int)
    args = parser.parse_args()
    token = os.environ.get("WORKBENCH_PROVIDER_TOKEN", "")
    if not re.fullmatch(r"[!-~]{32,}", token):
        parser.error("Set WORKBENCH_PROVIDER_TOKEN to a dedicated token (32+ printable ASCII characters without spaces)")
    with ThreadingHTTPServer(("127.0.0.1", args.port), Handler) as srv:
        srv.token = token.encode()
        print(f"http://127.0.0.1:{srv.server_port}", flush=True)
        srv.serve_forever()


if __name__ == "__main__":
    main()
