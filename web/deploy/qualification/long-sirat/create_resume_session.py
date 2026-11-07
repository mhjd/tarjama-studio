#!/usr/bin/env python3
"""Generate new credentials for one private synthetic qualification session."""
import argparse
import os
import pathlib
import secrets

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output-dir", required=True, help="new private absolute directory")
    args = parser.parse_args()
    root = pathlib.Path(args.output_dir)
    if not root.is_absolute() or root.exists(): parser.error("new absolute directory required")
    root.mkdir(mode=0o700)
    try:
        for name, content in (("cookie.txt", "tarjama_session="+secrets.token_hex(32)+"\n"), ("csrf.txt", secrets.token_hex(16)+"\n")):
            fd = os.open(root/name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
            with os.fdopen(fd, "w") as stream:
                stream.write(content); stream.flush(); os.fsync(stream.fileno())
        fd = os.open(root, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
        try: os.fsync(fd)
        finally: os.close(fd)
    except BaseException:
        # Preserve a partial directory for inspection; never overwrite it.
        raise
    print("PASS_PRIVATE_SESSION_FILES; credentials withheld")

if __name__ == "__main__": main()
