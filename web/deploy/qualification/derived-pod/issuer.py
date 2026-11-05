#!/usr/bin/env python3
"""Private OIDC discovery only; deliberately cannot authenticate anyone."""
import http.server
import json
import os
import ssl

ISSUER = "https://127.0.0.1:18443"

class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/.well-known/openid-configuration":
            self.send_error(404)
            return
        data = json.dumps({"issuer": ISSUER, "authorization_endpoint": ISSUER + "/auth", "token_endpoint": ISSUER + "/token", "jwks_uri": ISSUER + "/keys", "response_types_supported": ["code"], "subject_types_supported": ["public"], "id_token_signing_alg_values_supported": ["RS256"]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, *args):
        pass

if __name__ == "__main__":
    server = http.server.HTTPServer(("127.0.0.1", 18443), Handler)
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.load_cert_chain(os.environ.get("QUALIFICATION_OIDC_CERT", "/oidc/tls.crt"), os.environ.get("QUALIFICATION_OIDC_KEY", "/oidc/tls.key"))
    server.socket = ctx.wrap_socket(server.socket, server_side=True)
    server.serve_forever()
