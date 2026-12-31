#!/usr/bin/env python3
"""Real stdio protocol smoke test for the hello template."""
import base64
import json
import os
import pathlib
import subprocess
import tempfile

root = pathlib.Path(__file__).resolve().parents[1]
with tempfile.TemporaryDirectory() as tmp:
    binary = pathlib.Path(tmp) / "dockyard-plugin-hello"
    subprocess.run(
        ["go", "build", "-buildvcs=false", "-trimpath", "-ldflags=-s -w", "-o", str(binary), "."],
        cwd=root,
        check=True,
    )
    env = dict(os.environ, DOCKYARD_PLUGIN_DATA_DIR=tmp)
    proc = subprocess.Popen([str(binary)], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, env=env)

    def call(id, method, params=None):
        proc.stdin.write(json.dumps({"jsonrpc": "2.0", "id": id, "method": method, "params": params}) + "\n")
        proc.stdin.flush()
        reply = json.loads(proc.stdout.readline())
        assert reply["id"] == id, reply
        return reply

    assert call(1, "rpc.ping")["result"]["pong"]
    assert call(2, "hello.greet", {})["result"]["message"] == "Hello, world!"
    assert call(3, "hello.greet", {"name": "Dockyard"})["result"]["message"] == "Hello, Dockyard!"
    assert call(4, "hello.greet", [])["error"]["code"] == -32602
    assert call(5, "hello.echo", {"message": "hi"})["result"]["echo"] == {"message": "hi"}
    assert call(6, "ui.info", {})["result"]["protocol"] == "dockyard-ui/1"
    asset = call(7, "ui.read", {"path": "index.html"})["result"]
    html = base64.b64decode(asset["content_base64"])
    assert asset["size"] == len(html) and b"dockyard-bridge.js" in html
    assert call(8, "ui.read", {"path": "../plugin.json"})["error"]["code"] == -32004
    for n in range(10, 30):
        proc.stdin.write(json.dumps({"jsonrpc": "2.0", "id": n, "method": "rpc.ping"}) + "\n")
    proc.stdin.flush()
    replies = [json.loads(proc.stdout.readline()) for _ in range(20)]
    assert {r["id"] for r in replies} == set(range(10, 30))
    proc.stdin.close()
    assert proc.wait(timeout=10) == 0
print("stdio, greet/echo, invalid params, UI resources, concurrent IDs and EOF: OK")
