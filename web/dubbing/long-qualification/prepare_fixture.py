#!/usr/bin/env python3
"""Create private SQL/session artifacts for a single isolated synthetic project.

Does not connect to PostgreSQL, access a broker or start jobs.
"""
import argparse
import base64
import hashlib
import json
import os
import pathlib
import re
import secrets

def write_new(path, data):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w") as f: f.write(data)

def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--validation-report", required=True)
    p.add_argument("--segments", required=True)
    p.add_argument("--schema", required=True)
    p.add_argument("--media", required=True, help="private pin-library basename: 32 hex characters plus .mp4")
    p.add_argument("--output-dir", required=True, help="new private directory")
    a = p.parse_args()
    if not re.fullmatch(r"test_[a-f0-9]{32}", a.schema): p.error("invalid test schema")
    if not re.fullmatch(r"[a-f0-9]{32}\.mp4", a.media): p.error("invalid synthetic media name")
    report = json.loads(pathlib.Path(a.validation_report).read_text())
    segment_fd = os.open(a.segments, os.O_RDONLY | os.O_NOFOLLOW)
    with os.fdopen(segment_fd, "rb") as stream:
        segment_bytes = stream.read(8 * 1024**2 + 1)
    if len(segment_bytes) > 8 * 1024**2 or hashlib.sha256(segment_bytes).hexdigest() != report.get("segments_sha256"): raise ValueError("segments differ from validation report")
    document = json.loads(segment_bytes)
    segments = document.get("segments")
    if not isinstance(segments, list) or len(segments) != report.get("segments_count") or not segments: raise ValueError("segments invalid")
    source_sha = report.get("source_sha256", "")
    size, duration = report.get("source_bytes"), report.get("declared_duration_ms")
    if not re.fullmatch(r"[a-f0-9]{64}", source_sha) or type(size) is not int or not 0 < size <= 16*1024**3 or type(duration) is not int or not 0 < duration <= 7200000: raise ValueError("source report invalid")
    owner, project, token, csrf = (secrets.token_hex(16), secrets.token_hex(16), secrets.token_hex(32), secrets.token_hex(16))
    # Only text/timing fields and stable segment IDs enter the new project;
    # original project/account identifiers are not copied.
    clean = [{k: row[k] for k in ("id", "version", "start_ms", "end_ms", "arabic", "french")} for row in segments]
    project_doc = {"id": project, "title": "Qualification longue privée", "stage": "ready", "version": 1, "arabic_version": 1, "confirmed_arabic": 1, "translation_source": 1, "confirmed_review": 1, "generation": 1, "media": a.media, "media_identity": {"name": a.media, "size": size, "sha256": source_sha, "generation": 1}, "duration_ms": duration, "segments": clean}
    payload = base64.b64encode(json.dumps(project_doc, ensure_ascii=False, separators=(",", ":")).encode()).decode()
    token_hash = hashlib.sha256(token.encode()).hexdigest()
    sql = f'''BEGIN;
SET LOCAL search_path TO "{a.schema}";
DO $$ BEGIN
 IF current_database() <> 'qualification' OR current_schema() <> '{a.schema}' THEN RAISE EXCEPTION 'unsafe qualification database'; END IF;
 IF NOT EXISTS (SELECT 1 FROM schema_migrations WHERE name='017_dubbing_audio_handoffs.sql') THEN RAISE EXCEPTION 'migration missing'; END IF;
 IF EXISTS (SELECT 1 FROM users) OR EXISTS (SELECT 1 FROM projects) OR EXISTS (SELECT 1 FROM jobs) THEN RAISE EXCEPTION 'schema must be empty'; END IF;
END $$;
INSERT INTO users(id,issuer,subject) VALUES ('{owner}','qualification-private','{owner}');
INSERT INTO sessions(token_hash,user_id,csrf,expires_at) VALUES ('{token_hash}','{owner}','{csrf}',now()+interval '24 hours');
INSERT INTO projects(id,owner_id,document) VALUES ('{project}','{owner}',convert_from(decode('{payload}','base64'),'UTF8')::jsonb);
COMMIT;
'''
    root = pathlib.Path(a.output_dir)
    root.mkdir(mode=0o700)
    write_new(root / "fixture.sql", sql)
    write_new(root / "cookie.txt", "tarjama_session=" + token + "\n")
    write_new(root / "csrf.txt", csrf + "\n")
    write_new(root / "identity.json", json.dumps({"schema": a.schema, "owner": owner, "project": project, "media": a.media, "version": 1, "generation": 1, "source_sha256": source_sha, "source_size": size, "duration_ms": duration, "segments_count": len(clean)}, indent=2) + "\n")
    print("PASS_PRIVATE_FIXTURE_PREPARED; SQL NOT EXECUTED; PIN NOT VERIFIED")

if __name__ == "__main__": main()
