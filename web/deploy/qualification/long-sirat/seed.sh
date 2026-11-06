#!/bin/sh
# Bootstrap or verify exactly this synthetic database. Never modify other data.
set -eu
schema='test_0854aafda71fef1cbda41f5ae1221908'
sql_sha='a98693f6f359ce28bac433f3d53cb11b10d5c3eebc0e11dd1873d66e5fbdfb52'
identity_sha='68964e263e2e09f31f550bde1fab56fd23b52c8c0dfa05b04b5522ba86edb5f0'
marker=/pg/long-fixture.marker
prefix="$schema:$sql_sha:"
umask 077
i=0
until pg_isready -h 127.0.0.1 -U qualification -d qualification >/dev/null; do
  i=$((i+1)); [ "$i" -lt 120 ] || exit 1; sleep 1
done
echo "$sql_sha  /fixture/fixture.sql" | sha256sum -c -
echo "$identity_sha  /fixture/identity.json" | sha256sum -c -
if [ -L "$marker" ]; then echo 'unsafe database marker' >&2; exit 1; fi
if [ -e "$marker" ]; then
  [ -f "$marker" ] || { echo 'database marker mismatch' >&2; exit 1; }
  marker_value=$(cat "$marker")
  case "$marker_value" in "$prefix"*) marker_segments=${marker_value#"$prefix"} ;; *) echo 'database marker mismatch' >&2; exit 1 ;; esac
  printf '%s\n' "$marker_segments" | grep -Eq '^[a-f0-9]{64}$' || { echo 'database marker mismatch' >&2; exit 1; }
  mode=resume
else
  tables=$(psql -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -c "SELECT count(*) FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog','information_schema') AND table_schema NOT LIKE 'pg_%'")
  [ "$tables" = 0 ] || { echo 'unmarked nonempty database requires review' >&2; exit 1; }
  psql -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -c "CREATE SCHEMA $schema"
  mode=fresh
fi
touch /coord/schema
i=0
until [ -f /coord/migrated ]; do
  i=$((i+1)); [ "$i" -lt 180 ] || exit 1; sleep 1
done
if [ "$mode" = fresh ]; then
  psql -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -f /fixture/fixture.sql
  segment_hash=$(PGOPTIONS="-c search_path=$schema" psql -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -c "SELECT encode(sha256(convert_to((document->'segments')::text,'UTF8')),'hex') FROM projects WHERE id='9576d4fbe4eb7521b2c1f8644d79b944'")
  printf '%s\n' "$segment_hash" | grep -Eq '^[a-f0-9]{64}$' || { echo 'segment fingerprint unavailable' >&2; exit 1; }
  # noclobber protects the decision from replacement. A crash before this
  # marker leaves a nonempty unmarked DB, which is refused on restart.
  (set -C; printf '%s%s\n' "$prefix" "$segment_hash" > "$marker")
else
  other=$(psql -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -c "SELECT count(*) FROM information_schema.tables WHERE table_schema NOT IN ('pg_catalog','information_schema','$schema') AND table_schema NOT LIKE 'pg_%'")
  [ "$other" = 0 ] || { echo 'unexpected schema data' >&2; exit 1; }
  check=$(PGOPTIONS="-c search_path=$schema" psql -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -c "SELECT CASE WHEN (SELECT count(*) FROM users)=1 AND (SELECT count(*) FROM projects)=1 AND EXISTS (SELECT 1 FROM projects WHERE id='9576d4fbe4eb7521b2c1f8644d79b944' AND owner_id='b8c904f88e9ee1ae6d21bdd19a688368' AND document->>'media'='137c057111f14904aba9086d91713665.mp4' AND document->>'version'='1' AND document->>'generation'='1' AND document->'media_identity'->>'sha256'='81eb39de20e5bd422be10f984a70e620f6b59fa12a65191c8243f9f35b8d54fa') AND NOT EXISTS (SELECT 1 FROM jobs WHERE owner_id<>'b8c904f88e9ee1ae6d21bdd19a688368' OR project_id<>'9576d4fbe4eb7521b2c1f8644d79b944') AND NOT EXISTS (SELECT 1 FROM dubbing_jobs WHERE owner_id<>'b8c904f88e9ee1ae6d21bdd19a688368' OR project_id<>'9576d4fbe4eb7521b2c1f8644d79b944') THEN 1 ELSE 0 END")
  [ "$check" = 1 ] || { echo 'synthetic database identity mismatch' >&2; exit 1; }
  segment_hash=$(PGOPTIONS="-c search_path=$schema" psql -At -v ON_ERROR_STOP=1 -h 127.0.0.1 -U qualification -d qualification -c "SELECT encode(sha256(convert_to((document->'segments')::text,'UTF8')),'hex') FROM projects WHERE id='9576d4fbe4eb7521b2c1f8644d79b944'")
  [ "$segment_hash" = "$marker_segments" ] || { echo 'synthetic segments changed' >&2; exit 1; }
fi
touch /coord/seeded
echo "qualification database $mode validated"
