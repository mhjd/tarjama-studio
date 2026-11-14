"""Administrator only: no credentials/environment/socket enter either decoder."""
import argparse, hashlib, json, math, os, re, subprocess, time
from pathlib import Path
NAME=re.compile(r"[0-9a-f]{32}\.mp4")
IMAGE=re.compile(r"sha256:[0-9a-f]{64}")
KINDS=("original_subtitled","french_dubbed")
def validate_request(r):
    if r.get("version")!=1 or not re.fullmatch(r"[0-9a-f]{32}",r.get("run_id","")): raise ValueError("request_identity")
    if not all(NAME.fullmatch(r.get(n,"")) for n in ("original_name","dubbed_name")): raise ValueError("request_name")
    if set(r.get("artifacts",{}))!=set(KINDS): raise ValueError("request_artifacts")
    for a in r["artifacts"].values():
        if not re.fullmatch(r"[0-9a-f]{64}",a.get("sha256","")) or not 0<a.get("size",0)<=2**30 or not 0<a.get("duration_ms",0)<=14400000 or a.get("fully_decoded"): raise ValueError("request_bounds")
    return r

def fingerprint(p):
    h=hashlib.sha256(); size=0
    with p.open('rb') as f:
        for b in iter(lambda:f.read(1024*1024),b''): h.update(b);size+=len(b)
    return size,h.hexdigest()

def verify(request,library,delivery,image,deadline):
    validate_request(request)
    if not IMAGE.fullmatch(image): raise ValueError("image_not_pinned")
    out={"version":1,"run_id":request["run_id"],"status":"passed","artifacts":{}}
    for kind,root,name in ((KINDS[0],library,request['original_name']),(KINDS[1],delivery,request['dubbed_name'])):
        root=Path(root).resolve(strict=True);p=root/name
        if p.is_symlink() or not p.is_file() or p.resolve().parent!=root or ',' in str(p): raise ValueError("artifact_path")
        want=request['artifacts'][kind];before=fingerprint(p)
        if before!=(want['size'],want['sha256']): raise ValueError("artifact_digest")
        base=['docker','run','--rm','--network','none','--read-only','--user','10001:10001','--cpus','2','--memory','768m','--memory-swap','768m','--pids-limit','128','--cap-drop','ALL','--security-opt','no-new-privileges','--log-driver','none','--mount',f'type=bind,src={p},dst=/input.mp4,readonly','--tmpfs','/tmp:rw,nosuid,nodev,noexec,size=32m']
        # No inherited provider variables, Secret volumes, Docker socket, tools
        # from a user path, writable media, or network are passed to the image.
        probe=subprocess.run(base+['--entrypoint','ffprobe',image,'-v','error','-protocol_whitelist','file,pipe','-show_streams','-show_format','-of','json','/input.mp4'],check=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE,timeout=min(60,max(1,deadline-time.monotonic())))
        if len(probe.stdout)>65536: raise ValueError("probe_output")
        info=json.loads(probe.stdout);video=[s for s in info['streams'] if s['codec_type']=='video'];audio=[s for s in info['streams'] if s['codec_type']=='audio']
        ms=round(float(info['format']['duration'])*1000)
        if len(video)!=1 or len(audio)!=1 or abs(ms-want['duration_ms'])>200 or video[0]['width']!=want['width'] or video[0]['height']!=want['height']: raise ValueError("artifact_metadata")
        subprocess.run(base+['--entrypoint','ffmpeg',image,'-v','error','-xerror','-nostdin','-threads','2','-protocol_whitelist','file,pipe','-i','/input.mp4','-map','0:v:0','-map','0:a:0','-f','null','-'],check=True,stdout=subprocess.DEVNULL,stderr=subprocess.PIPE,timeout=min(1800,max(1,deadline-time.monotonic())))
        if fingerprint(p)!=before: raise ValueError("artifact_changed")
        out['artifacts'][kind]={**want,'duration_ms':ms,'fully_decoded':True}
    return out
