"""Candidate-only Unix facade. No URL/header logging. Fixed local fetcher channel."""
import importlib.util
import json
import os
import pathlib
import select
import socket
import socketserver
import sys
import threading
import time

class Refused(Exception): pass

def read_header(s, deadline):
    data=bytearray()
    while not data.endswith(b'\r\n\r\n'):
        s.settimeout(max(.001,deadline-time.monotonic()))
        if time.monotonic()>=deadline or len(data)>=8192:raise Refused()
        b=s.recv(1)
        if not b:raise Refused()
        data.extend(b)
    return bytes(data)

def parse_header(raw):
    lines=raw.decode('ascii').split('\r\n')
    p=lines[0].split(' ')
    if len(p)!=3 or p[2]!='HTTP/1.1':raise Refused()
    h={}
    for line in lines[1:-2]:
        if ':' not in line or line[:1].isspace():raise Refused()
        k,v=line.split(':',1);k=k.lower()
        if not k or k in h or any(c not in 'abcdefghijklmnopqrstuvwxyz0123456789-' for c in k):raise Refused()
        if any(ord(c)<32 or ord(c)>126 for c in v):raise Refused()
        h[k]=v.strip()
    if 'transfer-encoding' in h or 'expect' in h:raise Refused()
    return p,h

class Handler(socketserver.BaseRequestHandler):
    def reply(self,status,body):
        try:self.request.sendall(('HTTP/1.1 '+status+'\r\nContent-Type: application/json\r\nContent-Length: '+str(len(body))+'\r\nConnection: close\r\n\r\n').encode()+body)
        except OSError:pass
    def handle(self):
        started=False
        try:
            deadline=time.monotonic()+5
            p,h=parse_header(read_header(self.request,deadline))
            if p[:2]==['POST','/interpreter']:
                if h.get('content-type')!='application/json' or not h.get('content-length','').isdigit():raise Refused()
                n=int(h['content-length'])
                if not 1<=n<=8192:raise Refused()
                body=bytearray()
                while len(body)<n:
                    if time.monotonic()>=deadline:raise Refused()
                    self.request.settimeout(max(.001,deadline-time.monotonic()))
                    chunk=self.request.recv(n-len(body))
                    if not chunk:raise Refused()
                    body.extend(chunk)
                # Only the fixed route and sanitized headers cross the Unix channel.
                with socket.socket(socket.AF_UNIX) as up:
                    up.settimeout(11);up.connect(self.server.fetcher)
                    up.sendall(('POST /interpreter HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: '+str(n)+'\r\nConnection: close\r\n\r\n').encode()+body)
                    response=bytearray();limit=2097152+8192;end=time.monotonic()+11
                    while True:
                        if time.monotonic()>=end:raise OSError()
                        up.settimeout(max(.001,end-time.monotonic()));part=up.recv(65536)
                        if not part:break
                        response.extend(part)
                        if len(response)>limit:raise OSError()
                    # Trusted fetcher creates all headers/status; upstream headers never forwarded.
                    self.request.settimeout(5);self.request.sendall(response);started=True
                return
            if p[0]!='CONNECT' or h.get('content-length','0')!='0':raise Refused()
            f=self.server.filter
            host=f.approved_host(p[1])
            # Cannot be widened through the generic filter EXACT option.
            if host=='www.google.com':raise Refused()
            with f.connect_upstream(f.pin(host)) as up:
                self.request.sendall(b'HTTP/1.1 200 Connection Established\r\n\r\n');started=True
                end=time.monotonic()+1920;total=0
                while time.monotonic()<end:
                    ready,_,_=select.select([self.request,up],[],[],min(120,max(0,end-time.monotonic())))
                    if not ready:return
                    for source in ready:
                        data=source.recv(65536)
                        if not data:return
                        total+=len(data)
                        if total>3221225472:return
                        (up if source is self.request else self.request).sendall(data)
        except (Refused,ValueError,UnicodeError):
            if not started:self.reply('403 Forbidden',b'{"error":"request_denied"}')
        except OSError:
            if not started:self.reply('502 Bad Gateway',b'{"error":"channel_unavailable"}')

class Server(socketserver.ThreadingUnixStreamServer):
    daemon_threads=True
    request_queue_size=16
    def __init__(self,path,fetcher,filter_module):
        self.fetcher=fetcher;self.filter=filter_module;self.slots=threading.BoundedSemaphore(16)
        super().__init__(path,Handler)
    def handle_error(self,request,address):
        pass # Never print unexpected exception details from worker input.
    def process_request(self,r,a):
        if not self.slots.acquire(False):r.close();return
        try:super().process_request(r,a)
        except BaseException:self.slots.release();raise
    def process_request_thread(self,r,a):
        try:super().process_request_thread(r,a)
        finally:self.slots.release()

if __name__=='__main__':
    config=json.load(open(sys.argv[1]))
    spec=importlib.util.spec_from_file_location('candidate_filter',config['filter_code'])
    f=importlib.util.module_from_spec(spec);spec.loader.exec_module(f)
    # Candidate-only GenerateIT exception is off unless explicitly reviewed/configured.
    f.EXACT=frozenset({'jnn-pa.googleapis.com'} if config.get('allow_generate_it',False) else ())
    os.umask(0o077)
    with Server(config['socket'],config['fetcher_socket'],f) as srv:
        os.chmod(config['socket'],0o666) # private parent, mount only in candidate sidecar
        srv.serve_forever()
