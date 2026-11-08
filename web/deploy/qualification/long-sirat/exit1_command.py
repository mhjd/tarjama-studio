#!/usr/bin/env python3
"""Run one fixed private repin or recovery command; never start a worker."""
import argparse
import os
from pathlib import Path
import re
import subprocess

NAMESPACE="tts-long-71a00d81"
JOB="955d0ec1fa2ba59703cd6d166046e6af"
BINARY="/usr/local/bin/tarjama"
ROOT="/journal/checkpoints"

def command_for(action, token, pin):
    if action not in ("repin","recover") or not re.fullmatch(r"[a-f0-9]{32}",token) or not re.fullmatch(r"[a-f0-9]{32}",pin): raise ValueError("invalid private recovery identity")
    command=[BINARY,"dubbing-exit1-"+("repin" if action=="repin" else "recovery")+"-qualification","--confirmed-private-copy","--attest-exit-code-1",JOB,token,ROOT]
    if action=="repin": command.append(pin)
    return command

def main():
    parser=argparse.ArgumentParser(description=__doc__);parser.add_argument("action",choices=("repin","recover"));args=parser.parse_args()
    if os.getenv("QUALIFICATION_NAMESPACE")!=NAMESPACE: raise SystemExit("incorrect private namespace")
    token=Path("/exit1/retry-token").read_text().strip();pin=Path("/exit1/pin-id").read_text().strip()
    command=command_for(args.action,token,pin)
    # The binary validates the private DB, job, old receipt and 142 file hashes.
    # Avoid copying raw child output into the operator journal.
    result=subprocess.run(command,stdout=subprocess.PIPE,stderr=subprocess.PIPE,check=False,timeout=600)
    if result.returncode: raise SystemExit("private preparation failed; inspect the preserved private bank")
    print("PASS_PRIVATE_EXIT1_"+args.action.upper()+"_NO_WORKER",flush=True)

if __name__=="__main__": main()
