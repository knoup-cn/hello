#!/usr/bin/env python3
"""Local development host for the real hello plugin UI/RPC (not a production server)."""
import argparse
import base64
import http.server
import json
import os
import pathlib
import secrets
import subprocess
import tempfile
import threading

root = pathlib.Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser()
parser.add_argument("--port", type=int, default=4173)
args = parser.parse_args()
with tempfile.TemporaryDirectory() as tmp:
    binary = pathlib.Path(tmp) / "dockyard-plugin-hello"
    subprocess.run(["go", "build", "-buildvcs=false", "-o", str(binary), "."], cwd=root, check=True)
    proc = subprocess.Popen(
        [str(binary)],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        text=True,
        env=dict(os.environ, DOCKYARD_PLUGIN_DATA_DIR=tmp),
    )
    lock = threading.Lock()
    token = secrets.token_hex(24)

    def rpc(method, params=None):
        with lock:
            proc.stdin.write(json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}) + "\n")
            proc.stdin.flush()
            return json.loads(proc.stdout.readline())

    html = """<!doctype html><html><body style="margin:0"><iframe style="display:block;width:100%;height:100vh;border:0" sandbox="allow-scripts allow-forms" src="/ui/index.html"></iframe><script>
const frame=document.querySelector('iframe'),token=TOKEN,protocol='dockyard-ui/1';
frame.onload=()=>frame.contentWindow.postMessage({type:'dockyard:init',token,protocol},'*');
window.addEventListener('message',async event=>{const msg=event.data;if(event.source!==frame.contentWindow||msg.token!==token||msg.protocol!==protocol)return;
if(msg.type==='dockyard:rpc-request'){const res=await fetch('/rpc',{method:'POST',headers:{'Content-Type':'application/json','X-Preview-Token':token},body:JSON.stringify({method:msg.method,params:msg.params})}).then(r=>r.json());
frame.contentWindow.postMessage({type:res.error?'dockyard:rpc-error':'dockyard:rpc-response',id:msg.id,token,protocol,result:res.result,error:res.error},'*')}
});</script></body></html>""".replace("TOKEN", json.dumps(token))

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path == "/":
                body = html.encode()
                ctype = "text/html"
            elif self.path.startswith("/ui/"):
                reply = rpc("ui.read", {"path": self.path[4:]})
                if "error" in reply:
                    self.send_error(404)
                    return
                body = base64.b64decode(reply["result"]["content_base64"])
                ctype = reply["result"]["content_type"]
            else:
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header("Content-Type", ctype)
            self.end_headers()
            self.wfile.write(body)

        def do_POST(self):
            if self.headers.get("X-Preview-Token") != token:
                self.send_error(403)
                return
            request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            reply = rpc(request["method"], request.get("params"))
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(json.dumps(reply).encode())

    print(f"Preview http://127.0.0.1:{args.port}", flush=True)
    try:
        http.server.ThreadingHTTPServer(("127.0.0.1", args.port), Handler).serve_forever()
    finally:
        proc.stdin.close()
        proc.wait(timeout=5)
