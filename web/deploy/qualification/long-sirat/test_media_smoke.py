#!/usr/bin/env python3
"""One-second local media service smoke test, no user data or network."""
import subprocess
import uuid

IMAGE = "sha256:9e5f9068efe6ea73e71e00b32467a9e8300affccb9e731a92c12c1058d8ff98d"
TOKEN = "synthetic-media-token-only-1234567890"
CLIENT = r'''import urllib.request,urllib.error,json,subprocess,time
video=subprocess.run(["ffmpeg","-v","error","-f","lavfi","-i","color=s=160x90:r=10:d=1","-f","lavfi","-i","sine=frequency=440:duration=1","-c:v","libx264","-c:a","aac","-movflags","frag_keyframe+empty_moov","-f","mp4","pipe:1"],stdout=subprocess.PIPE,check=True).stdout
obj={"operation":"export","quality":"low","track":"fr","segments":[{"id":"a","start_ms":0,"end_ms":900,"arabic":"x","french":"Bonjour.","version":1}]}
body=b'--BOUNDARY\r\nContent-Disposition: form-data; name="request"\r\n\r\n'+json.dumps(obj).encode()+b'\r\n--BOUNDARY\r\nContent-Disposition: form-data; name="file"; filename="source.mp4"\r\nContent-Type: video/mp4\r\n\r\n'+video+b'\r\n--BOUNDARY--\r\n'
request=urllib.request.Request("http://127.0.0.1:18103/process",data=body,headers={"Authorization":"Bearer synthetic-media-token-only-1234567890","Content-Type":"multipart/form-data; boundary=BOUNDARY"},method="POST")
for i in range(20):
 try:
  with urllib.request.urlopen(request,timeout=30) as response:
   data=response.read(1024*1024); assert len(data)>1000; assert response.headers.get("X-Media-Info"); print("LOCAL_MEDIA_TINY_EXPORT_PASS",len(data)); break
 except urllib.error.URLError:
  if i==19: raise
  time.sleep(.2)
'''

def main():
    name = "tarjama-media-smoke-" + uuid.uuid4().hex[:12]
    try:
        subprocess.run(["docker","run","-d","--name",name,"--pull=never","--network=none","--read-only","--tmpfs=/tmp:rw,uid=10001,gid=10001,size=128m","--memory=512m","--cpus=1","--pids-limit=128","-e","APP_MODE=test","-e","LISTEN_ADDR=127.0.0.1:18103","-e","MEDIA_TOKEN="+TOKEN,"-e","SUBTITLE_LAYOUT_SCRIPT=/layout/main.py","--entrypoint=/worker/tarjama",IMAGE,"media"],check=True,stdout=subprocess.DEVNULL,timeout=30)
        subprocess.run(["docker","run","--rm","--pull=never","--network=container:"+name,"--read-only","--tmpfs=/tmp:rw,uid=10001,gid=10001,size=32m","--memory=256m","--cpus=1","--pids-limit=64","--entrypoint=python3",IMAGE,"-c",CLIENT],check=True,timeout=60)
    finally:
        subprocess.run(["docker","rm","-f",name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)

if __name__ == "__main__": main()
