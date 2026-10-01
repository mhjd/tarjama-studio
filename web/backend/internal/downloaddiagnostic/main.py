"""Pinned yt-dlp observer. No request rewriting or free-text diagnostic output."""

import collections
import http.client
import json
import re
import sys
from urllib.parse import urljoin, urlsplit

network = collections.deque(maxlen=12)
redirects = collections.deque(maxlen=6)
players = collections.deque(maxlen=4)


def host_name(value):
    try:
        host = (urlsplit(value).hostname if "://" in value else value).lower()
    except (ValueError, AttributeError):
        return "other_host"
    if host in {"www.google.com", "google.com", "www.youtube.com", "youtube.com", "youtubei.googleapis.com"}:
        return host
    for family in ("googlevideo.com", "ytimg.com", "youtube.com", "google.com"):
        if host == family or host.endswith("." + family):
            return family
    return "other_host"


def destination(value):
    try:
        path = urlsplit(value).path.lower()
    except ValueError:
        return "other"
    if path == "/sorry" or path.startswith("/sorry/"):
        return "anti_bot"
    if urlsplit(value).hostname == "consent.google.com":
        return "consent"
    if path == "/youtubei/v1/player":
        return "player_api"
    if path == "/watch":
        return "webpage"
    return "other"


def connection_host(conn):
    return getattr(conn, "_tunnel_host", None) or conn.host


def install_http_observer():
    original_request = http.client.HTTPConnection.putrequest
    original_response = http.client.HTTPConnection.getresponse
    original_tunnel = http.client.HTTPConnection._tunnel

    def request(conn, method, target, *args, **kwargs):
        # Held only in memory to resolve relative Location headers. Never emitted.
        conn._tarjama_target = target
        network.append({"event": "request", "host": host_name(connection_host(conn)), "class": destination(target)})
        return original_request(conn, method, target, *args, **kwargs)

    def response(conn, *args, **kwargs):
        result = original_response(conn, *args, **kwargs)
        source = connection_host(conn)
        network.append({"event": "response", "host": host_name(source), "code": result.status})
        location = result.getheader("Location")
        if location and 300 <= result.status < 400:
            target = getattr(conn, "_tarjama_target", "/")
            base = target if "://" in target else "https://" + source + target
            try:
                value = urljoin(base, location)
                redirects.append({"event": "redirect", "host": host_name(source), "target": host_name(value), "class": destination(value), "code": result.status})
            except ValueError:
                # The downloader retains responsibility for malformed redirects.
                pass
        return result

    def tunnel(conn):
        host = host_name(connection_host(conn))
        try:
            result = original_tunnel(conn)
        except OSError as error:
            match = re.search(r"Tunnel connection failed: ([1-5][0-9]{2})", str(error))
            network.append({"event": "connect", "host": host, "code": int(match[1]) if match else 0})
            raise
        network.append({"event": "connect", "host": host, "code": 200})
        return result

    http.client.HTTPConnection.putrequest = request
    http.client.HTTPConnection.getresponse = response
    http.client.HTTPConnection._tunnel = tunnel


def install_player_observer():
    from yt_dlp.extractor.youtube import YoutubeIE

    original = YoutubeIE._extract_player_response

    def player(self, client, *args, **kwargs):
        result = original(self, client, *args, **kwargs)
        status = (result or {}).get("playabilityStatus", {})
        if not isinstance(status, dict):
            status = {}
        reason = str(status.get("reason", "")).lower()
        players.append({
            "event": "player",
            "client": client if client in {"web", "mweb", "tv", "tv_embedded", "web_embedded", "android", "android_vr", "ios", "web_safari"} else "other",
            "status": status.get("status") if status.get("status") in {"OK", "ERROR", "LOGIN_REQUIRED", "UNPLAYABLE", "LIVE_STREAM_OFFLINE"} else "other",
            "category": "youtube_bot_check" if "confirm" in reason and "not a bot" in reason else "other",
        })
        return result

    YoutubeIE._extract_player_response = player


def main():
    import yt_dlp
    install_http_observer()
    install_player_observer()
    try:
        yt_dlp.main(sys.argv[1:])
    finally:
        # Separate lists preserve redirections even when later retries fill the ring.
        print("TARJAMA_HTTP_TRACE=" + json.dumps({"network": list(network), "redirects": list(redirects), "players": list(players)}, separators=(",", ":")), file=sys.stderr)


if __name__ == "__main__":
    main()
