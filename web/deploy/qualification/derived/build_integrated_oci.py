#!/usr/bin/env python3
"""Build two offline OCI candidates on annex, retaining verified v2 bases."""
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shutil
import tarfile

ROOT = Path('/srv/vps-storage/tts-release-build-20261105')
BASE = ROOT / 'integrated-release-abda5b1/images-v2.tar'
CONTEXT = ROOT / 'integrated-f18f467'
BINARY = CONTEXT / 'tarjama'
OUT = CONTEXT / 'oci'
BASE_SHA = '73aa9ad63651eaf780173ff5e45575850692620d9b622408ef4e5ca5348128fc'
BINARY_SHA = 'd881931921473ba3a005a127ac5b05509940413afc29ff00f76aa525fbbabdf5'
BASES = {
 'web': ('f5965a8f66702d763ca6c95ba5a41059ac76ee9259d4d1e8afe2931a84f3ba15','5741f6142a858aae76a33329fdf2fe222bc754d6bc85755b3b4fb3a094b6919f','api'),
 'worker': ('2a110f08ac5c51544d9db7303338e3041a1204d0caf6e893f8e801d7201ea4e2','a03132f0bc1411efea4fb0c7062fdb2a05719137b802d19ccd5846466cb6d302','worker'),
}
def digest(path):
 h=hashlib.sha256()
 with path.open('rb') as f:
  for chunk in iter(lambda:f.read(1024*1024),b''): h.update(chunk)
 return h.hexdigest()
def blob(data):
 h=hashlib.sha256(data).hexdigest();p=OUT/'blobs/sha256'/h
 if p.exists() and p.read_bytes()!=data: raise ValueError('blob collision')
 p.write_bytes(data);return {'digest':'sha256:'+h,'size':len(data)}
def encoded(obj): return json.dumps(obj,sort_keys=True,separators=(',',':')).encode()
if digest(BASE)!=BASE_SHA or digest(BINARY)!=BINARY_SHA: raise SystemExit('base or binary digest mismatch')
if BINARY.stat().st_mode & 0o777 != 0o755: raise SystemExit('binary mode must be 0755')
OUT.mkdir(mode=0o700,exist_ok=False)
(OUT/'blobs/sha256').mkdir(parents=True)
with tarfile.open(BASE,'r') as archive:
 for member in archive:
  if member.isdir(): continue
  # The Docker compatibility manifest points at the old images.  The new
  # archive is deliberately OCI-only so no importer can select stale configs.
  if member.name == 'manifest.json' and member.isfile(): continue
  if not member.isfile() or not (member.name in ('index.json','oci-layout') or re.fullmatch(r'blobs/sha256/[a-f0-9]{64}',member.name)):
   raise ValueError('unexpected base archive member')
  target=OUT/member.name
  with archive.extractfile(member) as src,target.open('xb') as dst: shutil.copyfileobj(src,dst,1024*1024)
  if member.name.startswith('blobs/') and digest(target)!=member.name.rsplit('/',1)[1]: raise ValueError('corrupt base blob')
index=json.loads((OUT/'index.json').read_bytes())
if {x['digest'][7:] for x in index['manifests']} != {x[0] for x in BASES.values()}: raise ValueError('unexpected base index')
layer_tar=CONTEXT/'binary-layer.tar'
with tarfile.open(layer_tar,'x',format=tarfile.PAX_FORMAT) as tar:
 info=tarfile.TarInfo('usr/local/bin/tarjama');info.size=BINARY.stat().st_size;info.mode=0o755;info.uid=info.gid=0;info.uname=info.gname='root';info.mtime=0
 with BINARY.open('rb') as f: tar.addfile(info,f)
diffid=digest(layer_tar)
compressed=CONTEXT/'binary-layer.tar.gz'
with layer_tar.open('rb') as src,compressed.open('xb') as raw:
 with gzip.GzipFile(filename='',mode='wb',fileobj=raw,mtime=0,compresslevel=6) as dst: shutil.copyfileobj(src,dst,1024*1024)
layer_sha=digest(compressed);layer=OUT/'blobs/sha256'/layer_sha;shutil.copyfile(compressed,layer)
new=[];report={'source_commit':'f18f467','binary_sha256':BINARY_SHA,'base_archive_sha256':BASE_SHA,'layer_sha256':layer_sha,'layer_diff_id':diffid,'images':{}}
for role,(manifest_sha,config_sha,cmd) in BASES.items():
 manifest=json.loads((OUT/'blobs/sha256'/manifest_sha).read_bytes())
 if manifest['config']['digest']!='sha256:'+config_sha: raise ValueError('base config mismatch')
 config=json.loads((OUT/'blobs/sha256'/config_sha).read_bytes())
 if config['architecture']!='amd64' or config['os']!='linux' or config['config']['User']!='10001:10001' or config['config']['Entrypoint']!=['/usr/local/bin/tarjama'] or config['config']['Cmd']!=[cmd] or len(config['rootfs']['diff_ids'])!=len(manifest['layers']): raise ValueError('base runtime mismatch')
 config['rootfs']['diff_ids'].append('sha256:'+diffid)
 config.setdefault('history',[]).append({'created_by':'offline copy of verified Tarjama binary f18f467','comment':'private candidate; no runtime activation'})
 cfg=blob(encoded(config));cfg['mediaType']='application/vnd.oci.image.config.v1+json';manifest['config']=cfg
 manifest['layers'].append({'mediaType':'application/vnd.oci.image.layer.v1.tar+gzip','digest':'sha256:'+layer_sha,'size':layer.stat().st_size})
 desc=blob(encoded(manifest));desc['mediaType']='application/vnd.oci.image.manifest.v1+json';desc['annotations']={'io.containerd.image.name':f'docker.io/library/tarjama-{role}:integrated-f18f467','org.opencontainers.image.ref.name':f'integrated-f18f467-{role}'};new.append(desc)
 report['images'][role]={'manifest':desc['digest'],'config':cfg['digest'],'user':'10001:10001','command':cmd}
index['manifests']=new;(OUT/'index.json').write_bytes(encoded(index));(CONTEXT/'receipt.json').write_text(json.dumps(report,indent=2)+'\n')
for role,x in report['images'].items(): print(role,x['manifest'],x['config'])
print('binary',BINARY_SHA,'layer',layer_sha)
