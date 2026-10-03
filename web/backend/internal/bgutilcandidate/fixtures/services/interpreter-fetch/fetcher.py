"""Per-operation administrator fetcher. Empty allowlist; no network fallback/logging."""
import ipaddress
import json
import os
import re
import socket
import socketserver
import ssl
import subprocess
import sys
import threading
import time

ORIGIN = 'https://www.google.com'
WARP = ('172.31.250.2', 40001)
MAX_JS = 2097152
GRAMMARS = {'google_bg_js_v1': r'/js/bg/[A-Za-z0-9_-]{1,256}\.js',
            'google_th_js_v1': r'/js/th/[A-Za-z0-9_-]{1,256}\.js'}
SPECIAL = tuple(map(ipaddress.ip_network, ('2001::/32', '2002::/16', '64:ff9b::/96')))

class Failure(Exception):
    def __init__(self, category): self.category = category

class Deadline:
    def __init__(self, seconds=10): self.end = time.monotonic() + seconds
    def left(self):
        left = self.end - time.monotonic()
        if left <= 0: raise Failure('timeout')
        return left

def path_for(url, allowed=()):
    if not isinstance(url, str) or not url.isascii(): raise Failure('denied')
    for grammar in allowed:
        if grammar not in GRAMMARS: raise Failure('denied')
        if re.fullmatch(re.escape(ORIGIN) + GRAMMARS[grammar], url):
            return url[len(ORIGIN):]
    raise Failure('denied')

def strict_json(raw):
    def pairs(items):
        result = {}
        for k, v in items:
            if k in result: raise ValueError()
            result[k] = v
        return result
    try:
        data = json.loads(raw.decode('utf-8'), object_pairs_hook=pairs,
                          parse_constant=lambda _: (_ for _ in ()).throw(ValueError()))
        if not isinstance(data, dict) or set(data) != {'url'} or not isinstance(data['url'], str): raise ValueError()
        return data['url']
    except (ValueError, UnicodeError): raise Failure('invalid_request') from None

def resolve(deadline):
    code = "import socket,json;print(json.dumps(list({x[4][0] for x in socket.getaddrinfo('www.google.com',443,socket.AF_UNSPEC,socket.SOCK_STREAM)})))"
    try:
        p = subprocess.run([sys.executable, '-I', '-c', code], capture_output=True,
                           timeout=deadline.left(), check=True)
        if len(p.stdout) > 65536: raise ValueError()
        return json.loads(p.stdout)
    except subprocess.TimeoutExpired: raise Failure('timeout') from None
    except (subprocess.SubprocessError, ValueError): raise Failure('dns_failed') from None

def pin(addresses):
    try:
        if not addresses: raise ValueError()
        ips = [ipaddress.ip_address(x) for x in addresses]
        for ip in ips:
            if (not ip.is_global or ip.is_multicast or ip.is_reserved or getattr(ip, 'ipv4_mapped', None)
                or any(ip.version == n.version and ip in n for n in SPECIAL)): raise ValueError()
        return ('[' + str(ips[0]) + ']' if ips[0].version == 6 else str(ips[0])) + ':443'
    except ValueError: raise Failure('dns_denied') from None

def receive(sock, n, deadline):
    sock.settimeout(deadline.left())
    result = sock.recv(n)
    deadline.left()
    return result

def send(sock, data, deadline):
    sock.settimeout(deadline.left()); sock.sendall(data); deadline.left()

def header(sock, deadline):
    raw = bytearray()
    while not raw.endswith(b'\r\n\r\n'):
        b = receive(sock, 1, deadline)
        if not b or len(raw) >= 8192: raise Failure('invalid_response')
        raw.extend(b)
    try:
        lines = raw.decode('ascii').split('\r\n')
        fields = {}
        for line in lines[1:-2]:
            name, value = line.split(':', 1)
            if not re.fullmatch(r'[A-Za-z0-9-]+', name) or name.lower() in fields: raise ValueError()
            if any(ord(x) < 32 or ord(x) == 127 for x in value): raise ValueError()
            fields[name.lower()] = value.strip()
        return lines[0], fields
    except ValueError: raise Failure('invalid_response') from None

def fetch(path, deadline, resolver=resolve, connector=socket.create_connection, context=None):
    """GET one reviewed path. Reject ambiguous framing, redirects and compression."""
    raw = tls = None
    try:
        target = pin(resolver(deadline))
        raw = connector(WARP, timeout=deadline.left())
        send(raw, ('CONNECT ' + target + ' HTTP/1.1\r\nHost: ' + target + '\r\n\r\n').encode(), deadline)
        status, _ = header(raw, deadline)
        if not re.fullmatch(r'HTTP/1\.[01] 200(?: [^\r\n]*)?', status): raise Failure('warp_failed')
        ctx = context or ssl.create_default_context()
        raw.settimeout(deadline.left())
        tls = ctx.wrap_socket(raw, server_hostname='www.google.com')
        deadline.left()
        send(tls, ('GET ' + path + ' HTTP/1.1\r\nHost: www.google.com\r\nAccept: application/javascript, text/javascript\r\nAccept-Encoding: identity\r\nConnection: close\r\n\r\n').encode(), deadline)
        status, fields = header(tls, deadline)
        if not re.fullmatch(r'HTTP/1\.[01] 200(?: [^\r\n]*)?', status): raise Failure('upstream_status')
        if not re.fullmatch(r'(?:application|text)/javascript(?:;\s*charset=(?:utf-8|"utf-8"))?', fields.get('content-type', '').lower()): raise Failure('mime_denied')
        if fields.get('content-encoding', 'identity').lower() != 'identity': raise Failure('encoding_denied')
        if 'transfer-encoding' in fields: raise Failure('framing_denied')
        size = None
        if 'content-length' in fields:
            if not re.fullmatch(r'[0-9]{1,10}', fields['content-length']): raise Failure('framing_denied')
            size = int(fields['content-length'])
            if size > MAX_JS: raise Failure('too_large')
        body = bytearray()
        while size is None or len(body) < size:
            data = receive(tls, min(65536, (size - len(body)) if size is not None else MAX_JS + 1 - len(body)), deadline)
            if not data: break
            body.extend(data)
            if len(body) > MAX_JS: raise Failure('too_large')
        if not body or (size is not None and len(body) != size): raise Failure('invalid_response')
        return bytes(body)
    except Failure: raise
    except (TimeoutError, socket.timeout): raise Failure('timeout') from None
    except ssl.SSLError: raise Failure('tls_failed') from None
    except OSError: raise Failure('transport_failed') from None
    finally:
        if tls is not None: tls.close()
        elif raw is not None: raw.close()

class Operation:
    def __init__(self, allowed=(), transport=fetch):
        if any(x not in GRAMMARS for x in allowed): raise ValueError('unknown grammar')
        self.allowed = tuple(allowed); self.transport = transport
        self.lock = threading.Lock(); self.url = None; self.count = 0; self.elapsed = 0
    def run(self, url):
        path = path_for(url, self.allowed)
        if not self.lock.acquire(False): raise Failure('busy')
        started = time.monotonic()
        try:
            if self.count >= 2 or self.elapsed >= 20 or (self.url is not None and url != self.url): raise Failure('quota')
            self.url = url; self.count += 1
            return self.transport(path, Deadline(min(10, 20 - self.elapsed)))
        finally:
            self.elapsed += time.monotonic() - started
            self.lock.release()

class Handler(socketserver.BaseRequestHandler):
    def handle(self):
        try:
            deadline = Deadline(10)
            line, fields = header(self.request, deadline)
            if line != 'POST /interpreter HTTP/1.1': raise Failure('invalid_request')
            if ('transfer-encoding' in fields or 'expect' in fields or
                fields.get('content-type', '').lower() != 'application/json' or
                not re.fullmatch(r'[0-9]{1,4}', fields.get('content-length', ''))): raise Failure('invalid_request')
            length = int(fields['content-length'])
            if not 0 < length <= 8192: raise Failure('invalid_request')
            raw = bytearray()
            while len(raw) < length:
                data = receive(self.request, length - len(raw), deadline)
                if not data: raise Failure('invalid_request')
                raw.extend(data)
            body = self.server.operation.run(strict_json(raw))
            status, mime = '200 OK', 'application/javascript'
        except Failure as exc:
            status, mime = '403 Forbidden', 'application/json'
            body = json.dumps({'error': exc.category}, separators=(',', ':')).encode()
        except (OSError, ValueError):
            status, mime, body = '400 Bad Request', 'application/json', b'{"error":"invalid_request"}'
        try:
            send(self.request, ('HTTP/1.1 ' + status + '\r\nContent-Type: ' + mime + '\r\nContent-Length: ' + str(len(body)) + '\r\nConnection: close\r\nCache-Control: no-store\r\n\r\n').encode() + body, Deadline(3))
        except (OSError, Failure): pass

class Server(socketserver.ThreadingUnixStreamServer):
    daemon_threads = True
    request_queue_size = 4
    def __init__(self, path, operation):
        self.operation = operation; self.slots = threading.BoundedSemaphore(4)
        super().__init__(path, Handler)
    def process_request(self, request, address):
        if not self.slots.acquire(False): request.close(); return
        try: super().process_request(request, address)
        except BaseException: self.slots.release(); raise
    def process_request_thread(self, request, address):
        try: super().process_request_thread(request, address)
        finally: self.slots.release()
    def handle_error(self, request, address): pass  # never log worker URLs or bodies

if __name__ == '__main__':
    # One fresh process/socket per administrator-created operation; no worker identity field.
    config = json.load(open(sys.argv[1]))
    os.umask(0o077)
    with Server(config['socket'], Operation(config.get('grammars', []))) as server:
        os.chmod(config['socket'], 0o600)
        server.serve_forever()
