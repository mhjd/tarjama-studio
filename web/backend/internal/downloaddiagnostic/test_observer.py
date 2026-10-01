import http.client
import importlib.util
import json
from pathlib import Path
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from unittest.mock import patch

spec = importlib.util.spec_from_file_location("observer", Path(__file__).with_name("main.py"))
observer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(observer)


class ObserverTest(unittest.TestCase):
    def test_player_api_reason_is_distinct_from_tunnel_error(self):
        try:
            from yt_dlp.extractor.youtube import YoutubeIE
        except ImportError:
            self.skipTest("pinned yt-dlp image required")
        with patch.object(YoutubeIE, "_extract_player_response", return_value={"playabilityStatus": {"status": "LOGIN_REQUIRED", "reason": "Sign in to confirm you're not a bot. secret-token"}}):
            observer.install_player_observer()
            result = YoutubeIE()._extract_player_response("web")
        self.assertIn("secret-token", result["playabilityStatus"]["reason"])
        self.assertEqual(observer.players[-1], {"event": "player", "client": "web", "status": "LOGIN_REQUIRED", "category": "youtube_bot_check"})
        self.assertNotIn("secret-token", json.dumps(list(observer.players)))

    def test_real_response_redirect_and_tunnel_are_distinguished_without_consuming_body(self):
        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                self.send_response(302)
                self.send_header("Location", "https://www.google.com/sorry/index?token=secret-signature")
                self.end_headers()
                self.wfile.write(b"unchanged-body")

            def log_message(self, *args):
                pass

        originals = {name: getattr(http.client.HTTPConnection, name) for name in ("putrequest", "getresponse", "_tunnel")}
        server = HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            with patch.object(http.client.HTTPConnection, "_tunnel", side_effect=OSError("Tunnel connection failed: 403 Forbidden")):
                observer.install_http_observer()
                conn = http.client.HTTPConnection("127.0.0.1", server.server_port)
                conn.request("GET", "/watch?v=secret-video")
                response = conn.getresponse()
                self.assertEqual(response.status, 302)
                self.assertEqual(response.read(), b"unchanged-body")
                conn.close()
                try:
                    import requests
                except ImportError:
                    requests = None
                if requests is not None:
                    session = requests.Session()
                    session.trust_env = False
                    response = session.get(f"http://127.0.0.1:{server.server_port}/watch?v=secret-video", allow_redirects=False)
                    self.assertEqual(response.status_code, 302)
                    self.assertEqual(response.content, b"unchanged-body")
                    session.close()
                conn = http.client.HTTPConnection("127.0.0.1", server.server_port)
                conn.set_tunnel("www.google.com", 443)
                with self.assertRaises(OSError):
                    conn._tunnel()
            event = observer.redirects[-1]
            self.assertEqual(event["target"], "www.google.com")
            self.assertEqual(event["class"], "anti_bot")
            self.assertEqual(event["code"], 302)
            self.assertEqual(observer.network[-1], {"event": "connect", "host": "www.google.com", "code": 403})
            raw = json.dumps([list(observer.network), list(observer.redirects)])
            for secret in ("secret-signature", "secret-video", "unchanged-body", "/sorry", "/watch", "127.0.0.1"):
                self.assertNotIn(secret, raw)
        finally:
            for name, method in originals.items():
                setattr(http.client.HTTPConnection, name, method)
            server.shutdown()
            server.server_close()
            thread.join()

    def test_host_and_destination_normalization(self):
        self.assertEqual(observer.host_name("https://token.googlevideo.com/media?secret=1"), "googlevideo.com")
        self.assertEqual(observer.destination("https://consent.google.com/m?token=secret"), "consent")
        self.assertEqual(observer.host_name("https://www.google.com.evil.example/"), "other_host")


if __name__ == "__main__":
    unittest.main()
