#!/usr/bin/env python3
"""Read-only image-only diff against an attested effective v1 recipe; never deploys."""
import argparse
import copy
import hashlib
import json
from pathlib import Path
import re

SERVICES={'web','worker','egress','db','authdb','keycloak'}
REVISION='1a5c5236a931b5e3'
EGRESS='preview.local/atelier/web@sha256:19994f1cb8ab15277356be24380fba1982e62753d216ddb41a459effcdd5d39a'
DOWNLOAD='sha256:a296dc8b0c6f5d8bf883bf071a67ec6ff6ca964a6535dea58465fad98bee4e93'
PIN=re.compile(r'[^\s]+@sha256:[0-9a-f]{64}')


def review(current,candidate,evidence,web,worker,current_sha):
    if evidence.get('active_revision')!=REVISION or evidence.get('active_recipe_sha256')!=current_sha or evidence.get('public_download_profile_docker_id')!=DOWNLOAD:raise ValueError('effective_recipe_and_download_profile_proof_required')
    if not PIN.fullmatch(web) or not PIN.fullmatch(worker):raise ValueError('new_images_must_be_immutable_OCI_refs')
    for recipe in (current,candidate):
        if recipe.get('version')!=1 or {n for n,v in recipe['services'].items() if v.get('enabled') is True}!=SERVICES:raise ValueError('preserve_six_effective_v1_services')
        if recipe['services']['egress']['image']!=EGRESS:raise ValueError('egress_service_must_stay_19994f1c_not_a296')
        for value in recipe['services'].values():
            if value.get('env',{}).get('TARJAMA_DUBBING_RELEASE_ENABLED','0') not in ('0',0,None):raise ValueError('activation_is_separate')
            if value.get('args')==['dubbing-worker']:raise ValueError('no_new_worker_in_image_only_release')
    expected=copy.deepcopy(current)
    expected['services']['web']['image']=web;expected['services']['worker']['image']=worker
    if candidate!=expected:raise ValueError('only_two_image_fields_may_change')
    return {'status':'IMAGE_ONLY_RECIPE_DIFF_PASS_NOT_DEPLOYED','active_revision':REVISION,'services':sorted(SERVICES),'egress_service_image':EGRESS,'public_download_profile_docker_id':DOWNLOAD,'new_images':{'web':web,'worker':worker},'activation':False,'admin_server_dry_run_still_required':True}


def main():
    p=argparse.ArgumentParser()
    for x in ('current','candidate','evidence','web-image','worker-image','output'):p.add_argument('--'+x,required=True)
    a=p.parse_args()
    def load(path):
        p=Path(path)
        if p.is_symlink() or not p.is_file() or not 0<p.stat().st_size<=2*1024**2:raise ValueError('review_input')
        return json.loads(p.read_bytes())
    sha=hashlib.sha256(Path(a.current).read_bytes()).hexdigest()
    r=review(load(a.current),load(a.candidate),load(a.evidence),a.web_image,a.worker_image,sha)
    r['input_sha256']={k:hashlib.sha256(Path(v).read_bytes()).hexdigest() for k,v in [('current',a.current),('candidate',a.candidate),('evidence',a.evidence)]}
    out=Path(a.output)
    with out.open('x') as f:out.chmod(0o600);json.dump(r,f,indent=2);f.write('\n')
if __name__=='__main__':main()
