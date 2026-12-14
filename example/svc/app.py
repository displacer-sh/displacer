# A tiny HTTP service for the demo. Every GET answers with JSON naming the
# service and its container. With UPSTREAM set it also calls that URL and
# includes the answer. With DB set (host:port) it says whether it can open
# a TCP connection there.
import os, socket, json, urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

NAME = os.environ.get("NAME", "svc")

class H(BaseHTTPRequestHandler):
    def do_GET(self):
        out = {"service": NAME, "container": socket.gethostname()}
        if os.environ.get("UPSTREAM"):
            try:
                with urllib.request.urlopen(os.environ["UPSTREAM"], timeout=5) as r:
                    out["upstream"] = json.loads(r.read())
            except Exception as e:
                out["upstream"] = "error: %s" % e
        if os.environ.get("DB"):
            host, port = os.environ["DB"].split(":")
            try:
                socket.create_connection((host, int(port)), timeout=3).close()
                out["db"] = "reachable"
            except Exception as e:
                out["db"] = "error: %s" % e
        b = json.dumps(out).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b)
    def log_message(self, *a):
        print("%s %s" % (NAME, a[0] % a[1:]))

ThreadingHTTPServer(("", 8080), H).serve_forever()
