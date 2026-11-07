#!/usr/bin/env python3
"""Check private MP4 endpoints by streaming, without writing media to disk."""
import argparse
import hashlib
import http.server
import json
import math
import os
import pathlib
import re
import resource
import signal
import subprocess
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

MAX_BYTES = 8 * 1024**3
ROUTE = re.compile(r"/api/projects/[a-f0-9]{32}/(?:exports|doublages)/[a-f0-9]{32}\Z")

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        raise urllib.error.HTTPError(args[0].full_url, args[1], "redirect refused", args[3], args[4])

def checked_url(value):
    parsed = urllib.parse.urlsplit(value)
    if parsed.scheme != "http" or parsed.hostname != "127.0.0.1" or parsed.username or parsed.password or parsed.query or parsed.fragment or not ROUTE.fullmatch(parsed.path):
        raise ValueError("only fixed loopback project export routes are allowed")
    if parsed.port is None or not 1 <= parsed.port <= 65535:
        raise ValueError("explicit loopback port required")
    return value

def cookie_from_file(path):
    value = pathlib.Path(path).read_text().strip()
    if not re.fullmatch(r"tarjama_session=[a-zA-Z0-9_-]{20,256}", value):
        raise ValueError("invalid session cookie file")
    return value

def open_url(url, cookie, byte_range=None):
    headers = {"Cookie": cookie, "Accept-Encoding": "identity"}
    if byte_range: headers["Range"] = byte_range
    req = urllib.request.Request(checked_url(url), headers=headers)
    res = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect()).open(req, timeout=30)
    if res.status not in (200, 206) or res.headers.get_content_type() != "video/mp4":
        res.close()
        raise ValueError("unexpected video response")
    return res

def available(url, cookie):
    with open_url(url, cookie, "bytes=0-0") as response:
        count = len(response.read(1))
        if count != 1: raise ValueError("video response is empty")
        return {"available": True, "http_status": response.status, "probe_bytes": count}

def proc_rss(pid):
    try:
        for line in pathlib.Path(f"/proc/{pid}/status").read_text().splitlines():
            if line.startswith("VmRSS:"):
                return int(line.split()[1]) * 1024
    except (FileNotFoundError, ProcessLookupError):
        pass
    return 0

def stream_timing(streams):
    """Report observed stream boundaries; missing metadata is not zero."""
    def number(stream, field):
        try:
            value = float(stream[field])
            return value if math.isfinite(value) else None
        except (KeyError, TypeError, ValueError):
            return None
    video, audio = streams.get("video", {}), streams.get("audio", {})
    vs, vd = number(video, "start_time"), number(video, "duration")
    aus, ad = number(audio, "start_time"), number(audio, "duration")
    return {
        "video_minus_audio_start_seconds": round(vs-aus, 6) if vs is not None and aus is not None else None,
        "video_minus_audio_duration_seconds": round(vd-ad, 6) if vd is not None and ad is not None else None,
        "video_minus_audio_end_seconds": round((vs+vd)-(aus+ad), 6) if None not in (vs, vd, aus, ad) else None,
    }

def check_video(url, cookie, disk_path, max_bytes, deadline_seconds=14400):
    # ffmpeg needs random access for MP4 files whose index is at the end. A
    # loopback range proxy keeps the cookie out of process arguments and does
    # not write media to disk. Hashing is a separate sequential HTTP read.
    import tempfile
    begin = time.monotonic()
    before_cpu = resource.getrusage(resource.RUSAGE_CHILDREN)
    children = []
    stop = threading.Event()
    samples = {"ffmpeg_peak_rss_bytes": 0, "ffprobe_peak_rss_bytes": 0, "min_disk_free_bytes": None}
    class Proxy(http.server.BaseHTTPRequestHandler):
        def log_message(self, *args): pass
        def do_GET(self):
            if self.path != "/media": self.send_error(404); return
            requested = self.headers.get("Range")
            if requested and not re.fullmatch(r"bytes=\d+-\d*", requested): self.send_error(416); return
            try:
                with open_url(url, cookie, requested) as response:
                    if requested and not requested.startswith("bytes=0-") and response.status != 206:
                        self.send_error(416); return
                    length = response.headers.get("Content-Length")
                    if length and int(length) > max_bytes:
                        self.send_error(413); return
                    self.send_response(response.status)
                    for header in ("Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"):
                        if response.headers.get(header): self.send_header(header, response.headers[header])
                    self.end_headers()
                    sent = 0
                    while True:
                        chunk = response.read(64 * 1024)
                        if not chunk: break
                        sent += len(chunk)
                        if sent > max_bytes:
                            self.close_connection = True; return
                        self.wfile.write(chunk)
            except (OSError, ValueError, urllib.error.URLError):
                self.close_connection = True
    proxy = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Proxy)
    thread = threading.Thread(target=proxy.serve_forever, daemon=True)
    thread.start()
    media_url = f"http://127.0.0.1:{proxy.server_port}/media"
    with tempfile.TemporaryFile() as meta:
        try:
            decode = subprocess.Popen(["ffmpeg", "-v", "error", "-xerror", "-i", media_url, "-map", "0:v:0", "-map", "0:a:0", "-f", "null", "-"], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            children.append(decode)
            probe = subprocess.Popen(["ffprobe", "-v", "error", "-show_entries", "format=duration:stream=codec_type,codec_name,start_time,duration,width,height,r_frame_rate,avg_frame_rate,time_base,nb_frames,sample_rate", "-of", "json", "-i", media_url], stdin=subprocess.DEVNULL, stdout=meta, stderr=subprocess.DEVNULL)
            children.append(probe)
            def sample():
                while not stop.is_set():
                    if time.monotonic() - begin > deadline_seconds:
                        for process in (decode, probe):
                            if process.poll() is None: process.kill()
                        return
                    samples["ffmpeg_peak_rss_bytes"] = max(samples["ffmpeg_peak_rss_bytes"], proc_rss(decode.pid))
                    samples["ffprobe_peak_rss_bytes"] = max(samples["ffprobe_peak_rss_bytes"], proc_rss(probe.pid))
                    fs = os.statvfs(disk_path)
                    free = fs.f_bavail * fs.f_frsize
                    samples["min_disk_free_bytes"] = free if samples["min_disk_free_bytes"] is None else min(free, samples["min_disk_free_bytes"])
                    stop.wait(.25)
            monitor = threading.Thread(target=sample, daemon=True)
            monitor.start()
            digest, size = hashlib.sha256(), 0
            with open_url(url, cookie) as response:
                if response.status != 200:
                    raise ValueError("complete HTTP response required")
                while True:
                    if time.monotonic() - begin > deadline_seconds:
                        raise TimeoutError("stream check exceeded time limit")
                    chunk = response.read(64 * 1024)
                    if not chunk: break
                    size += len(chunk)
                    if size > max_bytes: raise ValueError("video exceeds configured byte limit")
                    digest.update(chunk)
            remaining = max(0.1, deadline_seconds - (time.monotonic() - begin))
            if decode.wait(timeout=remaining) != 0:
                raise ValueError("video or audio decode/metadata failed")
            remaining = max(0.1, deadline_seconds - (time.monotonic() - begin))
            if probe.wait(timeout=remaining) != 0:
                raise ValueError("video or audio decode/metadata failed")
            meta.seek(0)
            metadata = meta.read(65537)
            if len(metadata) > 65536: raise ValueError("metadata exceeds limit")
            info = json.loads(metadata)
            kinds = {stream.get("codec_type") for stream in info.get("streams", [])}
            if not {"video", "audio"}.issubset(kinds): raise ValueError("audio or video stream missing")
            after_cpu = resource.getrusage(resource.RUSAGE_CHILDREN)
            streams = {s.get("codec_type"): s for s in info["streams"] if s.get("codec_type") in ("audio", "video")}
            return {"bytes": size, "sha256": digest.hexdigest(), "elapsed_seconds": round(time.monotonic()-begin, 3), "child_user_cpu_seconds": round(after_cpu.ru_utime-before_cpu.ru_utime, 3), "child_system_cpu_seconds": round(after_cpu.ru_stime-before_cpu.ru_stime, 3), "samples": samples, **stream_timing(streams), "metadata": info}
        finally:
            stop.set()
            if "monitor" in locals(): monitor.join(timeout=2)
            for child in children:
                if child.poll() is None: child.kill()
                child.wait()
            proxy.shutdown()
            proxy.server_close()
            thread.join(timeout=2)

def main():
    def terminate(_signal, _frame):
        raise KeyboardInterrupt("stream verification terminated")
    signal.signal(signal.SIGTERM, terminate)
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--original-url", required=True)
    p.add_argument("--dubbed-url")
    p.add_argument("--cookie-file", required=True)
    p.add_argument("--disk-path", required=True, help="existing qualification filesystem to sample")
    p.add_argument("--phase", choices=("before", "during", "after"), required=True)
    p.add_argument("--max-bytes", type=int, default=MAX_BYTES)
    p.add_argument("--deadline-seconds", type=int, default=14400, help="maximum wall time per MP4 (at most 4 h)")
    p.add_argument("--expected-original-sha256", help="optional verified publication receipt SHA256")
    p.add_argument("--expected-dubbed-sha256", help="optional verified publication receipt SHA256")
    p.add_argument("--output", required=True, help="new private JSON file; never overwrite")
    a = p.parse_args()
    if not 0 < a.max_bytes <= MAX_BYTES: p.error("invalid byte limit")
    if not 0 < a.deadline_seconds <= 14400: p.error("invalid time limit")
    if (a.phase == "after") != bool(a.dubbed_url): p.error("dubbed URL is required only after processing")
    for value in (a.expected_original_sha256, a.expected_dubbed_sha256):
        if value and not re.fullmatch(r"[0-9a-f]{64}", value): p.error("invalid expected SHA256")
    checked_url(a.original_url)
    if urllib.parse.urlsplit(a.original_url).path.split("/")[4] != "exports": p.error("original URL must be an export route")
    if a.dubbed_url:
        checked_url(a.dubbed_url)
        if urllib.parse.urlsplit(a.dubbed_url).path.split("/")[4] != "doublages": p.error("dubbed URL must be a dubbing route")
        if urllib.parse.urlsplit(a.original_url).path.split("/")[3] != urllib.parse.urlsplit(a.dubbed_url).path.split("/")[3]:
            p.error("exports must belong to the same project")
    if os.path.lexists(a.output): p.error("output already exists")
    cookie = cookie_from_file(a.cookie_file)
    original_path = urllib.parse.urlsplit(a.original_url).path.split("/")
    result = {"phase": a.phase, "project_id": original_path[3], "original_export_id": original_path[5], "original_availability": available(a.original_url, cookie)}
    if a.phase == "after":
        result["dubbed_export_id"] = urllib.parse.urlsplit(a.dubbed_url).path.split("/")[5]
        result["original"] = check_video(a.original_url, cookie, a.disk_path, a.max_bytes, a.deadline_seconds)
        result["dubbed"] = check_video(a.dubbed_url, cookie, a.disk_path, a.max_bytes, a.deadline_seconds)
        for label, expected in (("original", a.expected_original_sha256), ("dubbed", a.expected_dubbed_sha256)):
            if expected and result[label]["sha256"] != expected: raise ValueError(label + " SHA256 differs from receipt")
            result[label]["receipt_sha256_checked"] = bool(expected)
    fd = os.open(a.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w") as out:
        json.dump(result, out, indent=2)
        out.write("\n")
    print("PASS_STREAM_" + a.phase.upper())

if __name__ == "__main__": main()
