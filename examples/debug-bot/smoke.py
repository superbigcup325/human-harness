#!/usr/bin/env python3
"""Exercise the compiled local debug-bot against two synthetic providers."""
import argparse
import json
import os
from pathlib import Path
import queue
import secrets
import subprocess
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from tempfile import TemporaryDirectory
from threading import Thread
from urllib.error import HTTPError
from urllib.request import Request, urlopen


class Fixture:
    def __init__(self, path, project):
        self.path, self.project = path, project
        self.token = secrets.token_urlsafe(32)
        self.calls = []
        self.fail = False

    def __enter__(self):
        fixture = self

        class Handler(BaseHTTPRequestHandler):
            def do_POST(self):
                if self.path != fixture.path:
                    self.send_error(404)
                    return
                if self.headers.get("Authorization") != "Bearer " + fixture.token:
                    self.send_error(401)
                    return
                data = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                if (
                    data["project_ids"] != [fixture.project]
                    or data["subject"]
                    != {"tenant": "debug-tenant", "app_id": "debug-app", "open_id": "ou_debug_user"}
                ):
                    self.send_error(403)
                    return
                cursor = data["cursor"]
                fixture.calls.append(cursor)
                if fixture.fail:
                    self.send_error(503, "private fixture diagnostic")
                    return
                item = {
                    "id": "1",
                    "project_id": fixture.project,
                    "title": fixture.project + " work",
                    "assignee": "ou_debug_user",
                    "status": "todo",
                }
                body = json.dumps({"items": [item], "next_cursor": "" if cursor else "page2"}).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, *_):
                pass

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.worker = Thread(target=self.server.serve_forever, daemon=True)
        self.worker.start()
        self.origin = f"http://127.0.0.1:{self.server.server_port}"
        return self

    def __exit__(self, *_):
        self.server.shutdown()
        self.server.server_close()
        self.worker.join()


def run(binary, config_path, alpha, beta):
    config = json.loads(Path(__file__).with_name("config.json").read_text(encoding="utf-8"))
    definitions = {
        "alpha": {"origin": alpha.origin, "token_env": "WORKBENCH_PROVIDER_DEBUG_ALPHA_TOKEN",
                  "path_prefix": "/api/a", "paths": {"work": "/assigned"}},
        "beta": {"origin": beta.origin, "token_env": "WORKBENCH_PROVIDER_DEBUG_BETA_TOKEN"},
    }
    config["workbench_providers"] = definitions
    for project, fixture in zip(config["projects"], (alpha, beta)):
        project["workbench_provider_id"] = project["id"]
        project["workbench_project_id"] = fixture.project
    config_path.write_text(json.dumps(config), encoding="utf-8")
    token = secrets.token_urlsafe(32)
    env = {**os.environ, definitions["alpha"]["token_env"]: alpha.token,
           definitions["beta"]["token_env"]: beta.token, "WORKBENCH_DEBUG_TOKEN": token}
    proc = subprocess.Popen(
        [binary, "debug-bot", "--config", str(config_path), "--listen", "127.0.0.1:0"],
        env=env, stderr=subprocess.PIPE, text=True,
    )
    try:
        startup = queue.Queue()
        Thread(target=lambda: startup.put(proc.stderr.readline()), daemon=True).start()
        info = json.loads(startup.get(timeout=8))
        assert info["msg"] == "bot_debug_listening", info
        url = "http://" + info["address"] + "/debug/bot/messages"

        def call(auth=token, **body):
            request = Request(url, data=json.dumps(body).encode(),
                              headers={"Content-Type": "application/json", "Authorization": "Bearer " + auth})
            with urlopen(request, timeout=5) as response:
                return json.load(response)["outputs"]

        try:
            call(auth="wrong", chat="p2p", text="/projects")
        except HTTPError as err:
            assert err.code == 401
        else:
            raise AssertionError("debug endpoint accepted a bad token")

        listing = call(chat="p2p", text="/projects")[0]["text"]
        assert "Alpha" in listing and "Beta" in listing and not alpha.calls and not beta.calls
        page = call(chat="p2p", text="What am I assigned in Alpha?", intent="assigned_work")[0]["text"]
        assert "REMOTE_A work" in page and alpha.calls == [""] and not beta.calls
        cmd = page.split("下一页：", 1)[1].strip()
        rejected = call(chat="p2p", text=cmd.replace("/work alpha", "/work beta"))[0]["text"]
        assert "游标" in rejected and not beta.calls
        assert "REMOTE_B work" in call(chat="p2p", text="/work beta")[0]["text"]
        assert alpha.calls == [""] and beta.calls == [""]
        print("PASS: two mock providers, custom/default paths, credentials and cursor isolation")

        assert call(chat="group", project="alpha", text="刚才定了什么", intent="summarize") == []
        out = call(chat="group", project="alpha", mention_bot=True, text="刚才定了什么",
                   intent="summarize", history=["行动：补一条回归测试"])
        assert "补一条回归测试" in out[0]["card"]["Text"]
        private_only = call(chat="group", project="alpha", mention_bot=True,
                            text="查 Beta 私人任务", intent="assigned_work")
        assert "私聊" in private_only[0]["text"] and beta.calls == [""]
        denied = call(chat="p2p", actor="outsider", text="/work alpha")
        assert "没有可" in denied[0]["text"] and alpha.calls == [""]
        print("PASS: real mention metadata, group summary, DM-only lookup and project authorization")
        beta.fail = True
        result = call(chat="p2p", text="/work beta")[0]["text"]
        assert "稍后重试" in result and "private fixture diagnostic" not in result
        print("PASS: upstream error is localized and its body is not exposed")
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=8)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()
        proc.stderr.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", help="path to the built workbench binary")
    args = parser.parse_args()
    with TemporaryDirectory() as directory,          Fixture("/api/a/assigned", "REMOTE_A") as alpha,          Fixture("/workbench/v1/work", "REMOTE_B") as beta:
        run(str(Path(args.binary).resolve()), Path(directory) / "fixture.json", alpha, beta)


if __name__ == "__main__":
    main()
