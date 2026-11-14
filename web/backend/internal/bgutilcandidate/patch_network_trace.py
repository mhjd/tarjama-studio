"""Build-time single edit, restricted to the actual security image wrapper."""
import hashlib
from pathlib import Path
BASE_MAIN_SHA='1afb5dd42a90b1c2f1c82dc3935a5220e93b392c3d1055956eb301d75f8f6504'
def patch(path):
    path=Path(path);raw=path.read_bytes()
    if hashlib.sha256(raw).hexdigest()!=BASE_MAIN_SHA:raise ValueError('effective_wrapper_digest_mismatch')
    old=b'if __name__ == "__main__":\n    sys.exit(main())\n'
    new=b'if __name__ == "__main__":\n    import network_trace\n    with network_trace.observe():\n        sys.exit(main())\n'
    if raw.count(old)!=1:raise ValueError('effective_wrapper_entrypoint_mismatch')
    path.write_bytes(raw.replace(old,new))
if __name__=='__main__':patch('/app/download-diagnostic/main.py')
