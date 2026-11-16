#!/usr/bin/env python3
"""Prepare only: reuse qualified direct-render inputs/protocol, no runner or providers."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat
from fractions import Fraction
from direct_render_candidate import build_graph

SOURCE={'size':628537095,'sha256':'6e4a67f8fc0be6a4b56bd40a94d1aca990644a25ab38ccf4e5bfb2ca573e18c8'}
SOURCE_MS=7199844
VOICE_CAP=768*1024**2
SHA=re.compile('[a-f0-9]{64}')


def load(path,cap=2*1024**2):
    p=Path(path)
    if p.is_symlink() or not p.is_file() or not 0<p.stat().st_size<=cap:raise ValueError('bounded_file_required')
    def unique(pairs):
        d={}
        for k,v in pairs:
            if k in d:raise ValueError('duplicate_json_key')
            d[k]=v
        return d
    return json.loads(p.read_bytes(),object_pairs_hook=unique,parse_constant=lambda x:(_ for _ in ()).throw(ValueError('json_constant')))


def fp(path,cap):
    p=Path(path)
    if p.is_symlink() or not p.is_file() or not 0<p.stat().st_size<=cap:raise ValueError('artifact_bound')
    h=hashlib.sha256()
    with p.open('rb') as f:
        for b in iter(lambda:f.read(1024*1024),b''):h.update(b)
    return {'size':p.stat().st_size,'sha256':h.hexdigest()}


def save(path,data):
    if path.is_symlink():raise ValueError('output_symlink')
    raw=(json.dumps(data,ensure_ascii=False,sort_keys=True,indent=2)+'\n').encode()
    if path.exists():
        if path.read_bytes()!=raw:raise ValueError('existing_file_differs')
    else:
        with path.open('xb') as f:os.chmod(path,0o600);f.write(raw)


def events(ass):
    header=[];rows=[]
    def ms(s):
        m=re.fullmatch(r'(\d{1,2}):([0-5]\d):([0-5]\d)\.(\d{2})',s)
        if not m:raise ValueError('ass_time')
        h,m,s,c=map(int,m.groups());return ((h*60+m)*60+s)*1000+c*10
    for line in ass.splitlines():
        if line.startswith('Dialogue:'):
            x=line.split(',',9)
            if len(x)!=10:raise ValueError('ass_fields')
            a,b=ms(x[1]),ms(x[2])
            if a<0 or b<=a or rows and a<rows[-1][1]:raise ValueError('ass_overlap')
            rows.append((a,b,x))
        elif rows and line.strip():raise ValueError('ass_tail')
        else:header.append(line)
    if not rows or '[Events]' not in ass or '[V4+ Styles]' not in ass or '[Fonts]' in ass or '[Graphics]' in ass:raise ValueError('ass_header')
    return header,rows


def at(ms):
    c=ms//10;return f'{c//360000}:{c//6000%60:02}:{c//100%60:02}.{c%100:02}'


def prepare(m,ass,a):
    if a.get('version')!=1 or a.get('timeline_compatible') is not True:raise ValueError('timeline_attestation')
    if m['width']!=1920 or m['height']!=1080:raise ValueError('geometry')
    offset=a['repeat_offset_ms']
    if type(offset) is not int or not 0<offset<SOURCE_MS or abs(offset-m['source_ms'])>100:raise ValueError('timeline_offset')
    build_graph(m['pieces'],m['fps'],m['windows'])
    if m['pieces'][-1]['source_end_ms']!=m['source_ms'] or m['pieces'][-1]['output_end_ms']!=m['output_ms']:raise ValueError('plan_coverage')
    header,rows=events(ass);scale=lambda t:round(Fraction(t*offset,m['source_ms']))
    edges={(p['source_end_ms'],p['output_end_ms']) for p in m['pieces']};cuts=[]
    for c in a['safe_cuts']:
        pair=(c['source_ms'],c['output_ms'])
        if c.get('complete_take') is not True or not SHA.fullmatch(c.get('alignment_sha256','')) or pair not in edges:raise ValueError('complete_take_boundary_required')
        if scale(pair[0])<=SOURCE_MS-offset and not any(x<pair[1]<y for x,y,_ in rows) and not any(x<pair[1]<y for x,y in m['windows']):cuts.append(pair)
    if not cuts:raise ValueError('no_complete_prefix')
    src,cut=max(cuts);pieces=[]
    for source_shift,output_shift,limit in [(0,0,m['source_ms']),(offset,m['output_ms'],src)]:
        for p in m['pieces']:
            if p['source_end_ms']<=limit:pieces.append({'source_start_ms':source_shift+scale(p['source_start_ms']),'source_end_ms':source_shift+scale(p['source_end_ms']),'output_start_ms':output_shift+p['output_start_ms'],'output_end_ms':output_shift+p['output_end_ms']})
    tail=SOURCE_MS-offset-scale(src);total=m['output_ms']+cut+tail
    if tail:pieces.append({'source_start_ms':offset+scale(src),'source_end_ms':SOURCE_MS,'output_start_ms':m['output_ms']+cut,'output_end_ms':total})
    windows=m['windows']+[[x+m['output_ms'],y+m['output_ms']] for x,y in m['windows'] if y<=cut]
    build_graph(pieces,m['fps'],windows)
    lines=list(header)+[','.join(x) for _,_,x in rows]
    for x,y,f in rows:
        if y<=cut:
            f=f.copy();f[1]=at(x+m['output_ms']);f[2]=at(y+m['output_ms']);lines.append(','.join(f))
    result_ass='\n'.join(lines)+'\n';events(result_ass)
    samples=total*48;full=m['output_ms']*48;prefix=cut*48
    graph=f'[0:a:0]asplit=2[x][y];[x]atrim=end_sample={full},asetpts=PTS-STARTPTS[a];[y]atrim=end_sample={prefix},asetpts=PTS-STARTPTS[b];'
    graph+=(f'anullsrc=r=48000:cl=mono,atrim=end_sample={tail*48},asetpts=PTS-STARTPTS[c];[a][b][c]concat=n=3:v=0:a=1[v]' if tail else '[a][b]concat=n=2:v=0:a=1[v]')
    return {'version':1,'source':SOURCE,'source_ms':SOURCE_MS,'output_ms':total,'fps':m['fps'],'width':1920,'height':1080,'pieces':pieces,'windows':windows},result_ass,graph,{'full_voice_samples':full,'prefix_samples':prefix,'output_samples':samples,'repeat_output_offset_ms':m['output_ms'],'tail_silence_ms':tail,'cut_source_ms':src,'source_scale':f'{offset}/{m["source_ms"]}'}


def verified_fresh(report,proof):
    if report.get('status')!='passed' or report.get('run_id')!=proof['fresh_run_id'] or report.get('translation_prompt')!='translation-v7-short-respect-marks' or any(not report.get('artifacts',{}).get(k,{}).get('fully_decoded') for k in ('original_subtitled','french_dubbed')):raise ValueError('fresh_campaign_not_verified')


def verified_voice(meta,samples):
    if len(meta)!=1 or meta[0].get('sample_rate')!='48000' or meta[0].get('channels')!=1 or meta[0].get('codec_name')!='flac' or meta[0].get('time_base')!='1/48000' or int(meta[0].get('duration_ts',-1))!=samples:raise ValueError('composed_audio_truncated')


def verified_probe(info,m):
    v=[x for x in info['streams'] if x['codec_type']=='video'];a=[x for x in info['streams'] if x['codec_type']=='audio']
    if len(v)!=1 or len(a)!=1 or v[0].get('codec_name')!='h264' or a[0].get('codec_name')!='aac' or v[0].get('width')!=1920 or v[0].get('height')!=1080:raise ValueError('result_streams_geometry')
    if Fraction(v[0]['r_frame_rate'])!=Fraction(m['fps']) or int(v[0]['nb_read_frames'])!=round(Fraction(m['output_ms'],1000)*Fraction(m['fps'])):raise ValueError('result_fps_or_frames')
    if abs(Fraction(info['format']['duration'])*1000-m['output_ms'])>200 or any(abs(Fraction(x['start_time']))>Fraction(5,1000) for x in (v[0],a[0])):raise ValueError('result_duration_or_av_offset')


def main():
    p=argparse.ArgumentParser();p.add_argument('action',choices=('prepare','finalize','check'))
    for x in ('receipt','fresh','output'):p.add_argument('--'+x,required=True,type=Path)
    a=p.parse_args();st=a.receipt.lstat()
    if not stat.S_ISREG(st.st_mode) or st.st_uid!=0 or stat.S_IMODE(st.st_mode)!=0o444:raise ValueError('root_0444_receipt_required')
    proof=load(a.receipt,65536);report=load(a.fresh/'report.json')
    verified_fresh(report,proof)
    if set(proof['files'])!={'report.json','manifest.json','voice.flac','subtitles.ass'}:raise ValueError('fixed_fresh_files')
    for name,want in proof['files'].items():
        if fp(a.fresh/name,VOICE_CAP if name=='voice.flac' else 4*1024**2)!=want:raise ValueError('fresh_hash')
    m=load(a.fresh/'manifest.json')
    if m['voice']!=proof['files']['voice.flac'] or m['subtitles']!=proof['files']['subtitles.ass'] or proof['fresh_voice_samples']!=m['output_ms']*48:raise ValueError('fresh_voice_identity_samples')
    pin=proof['source_pin']
    if pin.get('stage')!='committed' or pin.get('generation')!=1 or {'size':pin.get('size'),'sha256':pin.get('sha256')}!=SOURCE or not re.fullmatch('[a-f0-9]{32}',pin.get('id','')):raise ValueError('source_pin_identity')
    plan,ass,graph,details=prepare(m,(a.fresh/'subtitles.ass').read_text(),proof)
    quota=proof['output_quota_bytes'];old=report['artifacts']['french_dubbed']
    estimate=math_ceil(Fraction(old['size']*plan['output_ms']*5,old['duration_ms']*4))
    if type(quota) is not int or not 0<quota<=8*1024**3 or estimate>quota:raise ValueError('measured_quota_insufficient')
    if a.output.is_symlink():raise ValueError('output_directory_symlink')
    a.output.mkdir(mode=0o700,exist_ok=True)
    for name,data in [('subtitles.ass',ass),('voice-graph.txt',graph)]:
        path=a.output/name
        if path.is_symlink():raise ValueError('output_symlink')
        if path.exists() and path.read_text()!=data:raise ValueError('existing_input_differs')
        if not path.exists():path.write_text(data);path.chmod(0o600)
    plan['subtitles']=fp(a.output/'subtitles.ass',4*1024**2)
    save(a.output/'capacity-plan.json',{'render_ready':False,'manifest_without_voice':plan,'details':details,'estimated_output_bytes':estimate,'quota_bytes':quota,'fresh_receipt':fp(a.receipt,65536)})
    save(a.output/'compose-argv.json',['ffmpeg','-nostdin','-v','error','-threads','2','-protocol_whitelist','file,pipe','-i','/fresh/voice.flac','-filter_complex_threads','1','-filter_complex_script','/prepared/voice-graph.txt','-map','[v]','-c:a','flac','-fs',str(VOICE_CAP),'/prepared/voice.flac'])
    if a.action in ('finalize','check'):
        meta=load(a.output/'voice-probe.json')['streams']
        verified_voice(meta,details['output_samples'])
        plan['voice']=fp(a.output/'voice.flac',VOICE_CAP);save(a.output/'manifest.json',plan)
        key='dub-'+hashlib.sha256(json.dumps([plan,pin['id'],proof['fresh_run_id']],sort_keys=True).encode()).hexdigest()
        save(a.output/'request.json',{'key':key,'profile':'tarjama-direct-stream-sync-v2','params':{},'pin_id':pin['id'],'pin_sha256':SOURCE['sha256']})
        save(a.output/'inputs.json',{name:fp(a.output/name,VOICE_CAP if name=='voice.flac' else 4*1024**2) for name in ('manifest.json','subtitles.ass','voice.flac')})
    if a.action=='check':verified_probe(load(a.output/'result-probe.json'),plan)
    print(json.dumps({'status':'METADATA_ONLY_PASS_DECODE_LISTENING_PENDING' if a.action=='check' else ('PREPARED_NOT_SUBMITTED' if a.action=='finalize' else 'PLAN_ONLY_NOT_RENDER_READY'),'details':details,'output_estimate':estimate}))


def math_ceil(n):return -(-n.numerator//n.denominator)
if __name__=='__main__':main()
