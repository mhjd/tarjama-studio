"""Offline client fixture; loopback only, synthetic JS, ALL CONNECT denied."""
import argparse,importlib.util,pathlib,signal,socket,tempfile,threading

def load(name,path):
 s=importlib.util.spec_from_file_location(name,path);m=importlib.util.module_from_spec(s);s.loader.exec_module(m);return m
base=pathlib.Path(__file__).resolve().parents[1]
f=load('fetcher',base/'interpreter-fetch/fetcher.py')
a=load('facade',base/'interpreter-channel/facade.py')
class DenyConnect:
 @staticmethod
 def approved_host(authority):raise ValueError()
class TCP(a.Server):address_family=socket.AF_INET
p=argparse.ArgumentParser();p.add_argument('--port',type=int,default=18080);args=p.parse_args()
stop=threading.Event()
for sig in (signal.SIGINT,signal.SIGTERM):signal.signal(sig,lambda *_:stop.set())
with tempfile.TemporaryDirectory() as d:
 path=str(pathlib.Path(d)/'fetch.sock')
 op=f.Operation(['google_th_js_v1'],lambda path,deadline:b'/* synthetic interpreter fixture; no execution */')
 backend=f.Server(path,op);front=TCP(('127.0.0.1',args.port),path,DenyConnect)
 threads=[threading.Thread(target=s.serve_forever,daemon=True) for s in (backend,front)]
 for t in threads:t.start()
 try:stop.wait()
 finally:
  for s in (front,backend):s.shutdown();s.server_close()
