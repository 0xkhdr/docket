#!/bin/sh
# Synthetic MCP stdio acceptance; no Codex client, model, or network required.
set -eu

if [ "$#" -ne 1 ] || [ ! -x "$1" ]; then
    echo "Usage: $0 /path/to/built/docket" >&2
    exit 2
fi

exec python3 - "$1" <<'PY'
import json
from pathlib import Path
import signal
import sqlite3
import subprocess
import sys
import tempfile

cli = str(Path(sys.argv[1]).resolve())
absent = "0" * 32

with tempfile.TemporaryDirectory() as scratch:
    root = Path(scratch) / "workspace"
    base = [cli, "--workspace", str(root)]

    def run(*args, body=None):
        p = subprocess.run(base + ["--json", *args], input=body, text=True,
                           capture_output=True, check=True, timeout=10)
        return json.loads(p.stdout)

    def rejected(command, code):
        p = subprocess.run(command, input="", text=True, capture_output=True, timeout=10)
        assert (p.returncode, p.stdout) == (code, ""), p
        assert p.stderr.startswith("docket mcp:"), p

    serve = ["mcp", "serve"]
    rejected(base + serve, 2)
    rejected(base + serve + ["--project", absent], 4)
    assert not root.exists()
    root.mkdir()
    rejected(base + serve + ["--project", absent], 4)
    assert not list(root.iterdir())

    run("init")
    project = run("project", "create", "Visible project")["id"]
    foreign = run("project", "create", "Foreign project")["id"]
    task = run("task", "create", project, "Visible Docket")["id"]
    empty = run("task", "create", project, "Docket without a note")["id"]
    other = run("task", "create", foreign, "Foreign Docket")["id"]
    run("note", "save", "--expected", "0", task, "-", body="Old synthetic note\n")
    note = "Current synthetic note\n"
    run("note", "save", "--expected", "1", task, "-", body=note)
    run("spec", "save", "--expected", "0", task, "-", body="x" * 8193)
    run("note", "save", "--expected", "0", other, "-", body="PRIVATE FOREIGN FIXTURE\n")
    rejected(base + serve + ["--project", absent], 4)
    rejected(base + serve + ["--project", task], 4)
    rejected(base + serve + ["--project", "bad"], 2)
    launch = serve + ["--project", project]
    rejected(base + ["--json"] + launch, 2)
    rejected(base + launch + ["--allow-writes"], 2)

    with tempfile.TemporaryFile(mode="w+t") as stderr:
        with subprocess.Popen(base + launch, text=True, stdin=subprocess.PIPE,
                              stdout=subprocess.PIPE, stderr=stderr) as proc:
            # Bound protocol reads, including failures that never emit a frame.
            def timed_out(*_):
                proc.kill()
                raise TimeoutError("MCP stdio session did not complete")

            signal.signal(signal.SIGALRM, timed_out)
            signal.alarm(20)
            request_id = 0

            def send(method, params, notification=False):
                global request_id
                message = {"jsonrpc": "2.0", "method": method, "params": params}
                if not notification:
                    request_id += 1
                    message["id"] = request_id
                proc.stdin.write(json.dumps(message) + "\n")
                proc.stdin.flush()
                if not notification:
                    line = proc.stdout.readline()
                    assert "PRIVATE FOREIGN FIXTURE" not in line and "Foreign Docket" not in line, line
                    response = json.loads(line)
                    assert response["id"] == request_id, response
                    return response

            def call(name, **arguments):
                return send("tools/call", {"name": name, "arguments": arguments})["result"]

            def content(name, **arguments):
                result = call(name, **arguments)
                assert not result.get("isError"), result
                return result["structuredContent"]

            try:
                init = send("initialize", {
                    "protocolVersion": "2025-06-18", "capabilities": {},
                    "clientInfo": {"name": "synthetic-acceptance", "version": "1"},
                })["result"]
                assert init["serverInfo"]["name"] == "docket", init
                assert "tools" in init["capabilities"], init
                assert set(init["capabilities"]) <= {"tools", "logging"}, init
                send("notifications/initialized", {}, notification=True)
                tools = send("tools/list", {})["result"]["tools"]
                assert {t["name"] for t in tools} == {"get_project", "get_docket_context"}, tools
                assert all(t["annotations"]["readOnlyHint"] for t in tools), tools
                assert content("get_project") == {"id": project, "name": "Visible project"}
                metadata = {"id": task, "project_id": project, "name": "Visible Docket"}
                assert content("get_docket_context", docket_id=task) == metadata
                assert content("get_docket_context", docket_id=task, document="note") == {
                    **metadata, "document": {"kind": "note", "revision": 2, "body": note},
                }
                assert content("get_docket_context", docket_id=empty, document="note") == {
                    "id": empty, "project_id": project, "name": "Docket without a note",
                }
                oversized = call("get_docket_context", docket_id=task, document="spec")
                assert oversized["isError"] and "size limit" in oversized["content"][0]["text"], oversized
                missing = call("get_docket_context", docket_id=absent, document="note")
                assert missing["isError"] and "not found" in missing["content"][0]["text"], missing
                assert call("get_docket_context", docket_id=other, document="note") == missing

                # A foreign revision that would fail if opened is still indistinguishable
                # from an absent Docket; the selected project's note remains readable.
                foreign_body, = (root / "documents" / other / "note").glob("*/body.md")
                foreign_body.unlink()
                assert call("get_docket_context", docket_id=other, document="note") == missing
                assert content("get_docket_context", docket_id=task, document="note")["document"]["body"] == note
                proc.stdin.close()
                assert proc.wait(timeout=5) == 0
                assert proc.stdout.read() == ""
            except BaseException:
                proc.kill()
                raise
            finally:
                signal.alarm(0)
            stderr.seek(0)
            assert not stderr.read(), "unexpected MCP stderr output"

    with tempfile.TemporaryFile(mode="w+t") as stderr:
        with subprocess.Popen(base + launch + ["--contributor", "codex-fixture"],
                              text=True, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                              stderr=stderr) as proc:
            signal.alarm(20)
            try:
                send("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                                    "clientInfo": {"name": "fixture", "version": "1"}})
                send("notifications/initialized", {}, notification=True)
                tools = send("tools/list", {})["result"]["tools"]
                assert {t["name"] for t in tools} == {
                    "get_project", "get_docket_context", "save_docket_note"}
                def save(docket=task, request="retry-1", expected=2, body="MCP contribution\n"):
                    return call("save_docket_note", docket_id=docket, request_id=request,
                                expected_revision=expected, body=body)
                assert save(docket=other) == save(docket=absent)
                assert save(docket=other)["isError"]
                first = save()
                assert first["structuredContent"] == {"revision": 3}, first
                run("note", "save", "--expected", "3", task, "-", body="CLI update\n")
                assert save() == first
                assert "already used" in save(body="different")["content"][0]["text"]
                assert "stale" in save(request="retry-2")["content"][0]["text"]
                assert save(request="oversize", expected=4, body="x" * 8193)["isError"]
                assert run("note", "show", task)["body"] == "CLI update\n"
                proc.stdin.close()
                assert proc.wait(timeout=5) == 0
            except BaseException:
                proc.kill()
                raise
            finally:
                signal.alarm(0)
        stderr.seek(0)
        assert not stderr.read()
    with sqlite3.connect(root / "docket.sqlite") as db:
        assert db.execute("""
            SELECT project_id,actor,request_id,owner_id,revision FROM note_contributions
            """).fetchall() == [(project, "codex-fixture", "retry-1", task, 3)]

print("Read-only and opt-in MCP stdio acceptance passed (synthetic fixtures, no model calls).")
PY
