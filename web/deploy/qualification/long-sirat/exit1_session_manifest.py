#!/usr/bin/env python3
"""Render a deny-all PostgreSQL pod for private exit1 session renewal only."""
import argparse
import json
from pathlib import Path
import exit1_recovery_manifest as candidate
import migration_preflight_manifest as inspection


def render(namespace):
    if namespace != candidate.NAMESPACE: raise ValueError('wrong private namespace')
    policy, pod = inspection.render(namespace)['items']
    pod['metadata']['name'] = 'long-exit1-session-db'
    spec = pod['spec']; pg = spec['containers'][0]
    for name, secret, mount in (
        ('fixture','long-fixture','/fixture'),
        ('pin','long-pin-receipt','/pin-receipt'),
        ('job-pin','long-exit1-job-pin-receipt','/job-pin-receipt'),
        ('session','long-exit1-session','/resume-session'),
    ):
        spec['volumes'].append({'name':name,'secret':{'secretName':secret}})
        pg['volumeMounts'].append({'name':name,'mountPath':mount,'readOnly':True})
    spec['volumes'].append({'name':'session-code','configMap':{'name':'long-exit1-session-code'}})
    pg['volumeMounts'].append({'name':'session-code','mountPath':'/session-code','readOnly':True})
    config = {'apiVersion':'v1','kind':'ConfigMap','metadata':{'name':'long-exit1-session-code','namespace':namespace},'immutable':True,'data':{'renew_exit1_session.sql':Path(__file__).with_name('renew_exit1_session.sql').read_text()}}
    return {'apiVersion':'v1','kind':'List','items':[config,policy,pod]}


def main():
    parser=argparse.ArgumentParser(description=__doc__);parser.add_argument('--namespace',required=True);args=parser.parse_args()
    print(json.dumps(render(args.namespace),indent=2))

if __name__ == '__main__': main()
