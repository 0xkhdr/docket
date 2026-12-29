"""Check the actual stdio entry point using a disposable workspace."""

import json
from pathlib import Path
import selectors
import subprocess
import sys
import tempfile


def check(binary, root):
    prefix = [binary, "--workspace", str(root / "workspace")]

    def cli(*args):
        return json.loads(subprocess.check_output(prefix + list(args), timeout=15))

    project = cli("project", "add", "--path", str(root))
    docket = cli("create", "--project", project["id"], "--title", "Packaged MCP check")
    base = f"docket://dockets/{docket['id']}"

    def request(number, method, params=None):
        message = {"jsonrpc": "2.0", "method": method}
        if number is not None:
            message["id"] = number
        if params is not None:
            message["params"] = params
        return message

    messages = [
        request(1, "initialize", {"protocolVersion": "2025-06-18",
                                "clientInfo": {"name": "docket-check", "version": "1"},
                                "capabilities": {}}),
        request(None, "notifications/initialized"),
        request(2, "tools/list"),
        request(3, "resources/read", {"uri": base + "/summary"}),
        request(4, "prompts/get", {"name": "resume", "arguments": {"docket_id": docket["id"]}}),
    ]

    # Keep the connection open until the last response; EOF cancels active work.
    with subprocess.Popen(prefix + ["mcp", "serve", "--project", project["id"]],
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                          text=True) as proc:
        try:
            with selectors.DefaultSelector() as selector:
                selector.register(proc.stdout, selectors.EVENT_READ)
                results = {}
                for message in messages:
                    proc.stdin.write(json.dumps(message) + "\n")
                    proc.stdin.flush()
                    if "id" in message:
                        assert selector.select(timeout=10), f"No response to {message['method']}"
                        response = json.loads(proc.stdout.readline())
                        assert response.get("id") == message["id"] and "result" in response, response
                        results[message["id"]] = response["result"]
        finally:
            proc.stdin.close()
        assert proc.wait(timeout=10) == 0, proc.stderr.read()
    assert {tool["name"] for tool in results[2]["tools"]} == {
        "list_dockets", "show_docket", "get_docket_context"
    }
    assert "Packaged MCP check" in results[3]["contents"][0]["text"]
    assert results[4]["messages"]


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="docket-mcp-") as directory:
        check(str(Path(sys.argv[1]).resolve(strict=True)), Path(directory))
