"""Root-owned read-only node observer; does not alter cluster or services."""
import argparse,datetime,json,os,shlex,subprocess,time
from pathlib import Path

def main():
 p=argparse.ArgumentParser();p.add_argument('--output',required=True);p.add_argument('--node',required=True);p.add_argument('--annex',default='/srv/vps-storage');p.add_argument('--rootfs',default='/');p.add_argument('--kubectl',default='k3s kubectl');a=p.parse_args();out=Path(a.output)
 while True:
  m={'utc':datetime.datetime.now(datetime.timezone.utc).isoformat(),'root_free_bytes':0,'annex_free_bytes':0,'mem_available_bytes':0,'disk_pressure':True}
  try:
   for field,path in [('root_free_bytes',a.rootfs),('annex_free_bytes',a.annex)]:s=os.statvfs(path);m[field]=s.f_bavail*s.f_frsize
   for line in Path('/proc/meminfo').read_text().splitlines():
    if line.startswith('MemAvailable:'):m['mem_available_bytes']=int(line.split()[1])*1024
   node=json.loads(subprocess.check_output(shlex.split(a.kubectl)+['get','node',a.node,'-o','json','--request-timeout=3s'],timeout=4))
   conditions=[c for c in node['status']['conditions'] if c['type']=='DiskPressure'];m['disk_pressure']=len(conditions)!=1 or conditions[0]['status']!='False'
  except Exception:m['observation_unavailable']=True;m['disk_pressure']=True
  tmp=out.with_suffix('.partial');tmp.write_text(json.dumps(m)+'\n');tmp.chmod(0o644);tmp.replace(out);time.sleep(2)
if __name__=='__main__':main()
