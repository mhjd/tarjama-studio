"""Candidate: bounded sample-exact window from a broker-sealed FLAC handoff."""
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess

import onepass_final_profile as common

INPUTS=Path('/inputs')
OUTPUTS=Path('/outputs')
MAX_SOURCE=768*1024*1024
MAX_WINDOW=16*1024*1024
MAX_SAMPLES=7200*48000


def main():
    size,sha=common.read_regular(INPUTS/'manifest.json',2048)
    raw=(INPUTS/'manifest.json').read_bytes()
    if len(raw)!=size or hashlib.sha256(raw).hexdigest()!=sha:raise ValueError('manifeste modifié')
    m=json.loads(raw,object_pairs_hook=common.unique)
    if not isinstance(m,dict) or set(m)!={'version','source','source_samples','start_sample','window_samples'} or type(m['version']) is not int or m['version']!=1:raise ValueError('manifeste invalide')
    source=m['source']
    if not isinstance(source,dict) or set(source)!={'size','sha256'} or type(source['size']) is not int or not 0<source['size']<=MAX_SOURCE or not isinstance(source['sha256'],str) or not re.fullmatch(r'[a-f0-9]{64}',source['sha256']):raise ValueError('source invalide')
    total,start,n=m['source_samples'],m['start_sample'],m['window_samples']
    if any(type(x) is not int for x in (total,start,n)) or not 0<total<=MAX_SAMPLES or start<0 or start%48 or n<=0 or n%48 or n>60*48000 or start+n>total:raise ValueError('fenêtre invalide')
    source_fd=os.open(INPUTS/'voice.flac',os.O_RDONLY|os.O_NOFOLLOW)
    target_fd=-1;proc=None
    try:
        before=os.fstat(source_fd)
        if not stat.S_ISREG(before.st_mode) or before.st_size!=source['size']:raise ValueError('source indisponible')
        # The broker must bind the previously verified SHA to this immutable
        # inode; the profile does not rehash up to 768 MiB per window.
        ms=start//48;stamp=f'{ms//1000}.{ms%1000:03d}'
        target=OUTPUTS/'window.flac'
        target_fd=os.open(target,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
        proc=subprocess.Popen(['ffmpeg','-nostdin','-v','error','-threads','1','-ss',stamp,'-i',f'/proc/self/fd/{source_fd}',
                               '-af',f'atrim=end_sample={n},asetpts=N/SR/TB','-ac','1','-ar','48000','-sample_fmt','s16',
                               '-c:a','flac','-f','flac','pipe:1'],pass_fds=(source_fd,),stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,stderr=subprocess.DEVNULL)
        digest=hashlib.sha256();count=0
        while block:=proc.stdout.read(65536):
            count+=len(block)
            if count>MAX_WINDOW:raise ValueError('quota fenêtre dépassé')
            digest.update(block);view=memoryview(block)
            while view:
                written=os.write(target_fd,view)
                if written<=0:raise OSError('écriture interrompue')
                view=view[written:]
        if proc.wait(timeout=60)!=0 or count<=0:raise ValueError('décodage interrompu')
        os.fsync(target_fd);os.close(target_fd);target_fd=-1
        if common.count_decoded_samples(target)!=n:raise ValueError('nombre échantillons invalide')
        after=os.fstat(source_fd)
        if not os.path.samestat(before,after) or before.st_size!=after.st_size or before.st_mtime_ns!=after.st_mtime_ns:raise ValueError('source modifiée')
        if common.read_regular(INPUTS/'manifest.json',2048)!=(size,sha):raise ValueError('manifeste modifié')
        result={'version':1,'manifest_sha256':sha,'source_sha256':source['sha256'],'source_size':source['size'],'source_samples':total,
                'start_sample':start,'samples':n,'window_sha256':digest.hexdigest(),'window_size':count}
        fd=os.open(OUTPUTS/'window-info.json',os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600)
        with os.fdopen(fd,'wb') as out:
            out.write(json.dumps(result,separators=(',',':')).encode());out.flush();os.fsync(out.fileno())
        common.fsync_dir(OUTPUTS)
    finally:
        if proc is not None and proc.poll() is None:proc.kill();proc.wait(timeout=10)
        if proc is not None:proc.stdout.close()
        if target_fd>=0:os.close(target_fd)
        os.close(source_fd)


if __name__=='__main__':main()
