#!/bin/sh
set -eu
# Offline replay and worker tests. Synthetic PostgreSQL only; no host ports,
# provider keys, production storage, broker or external network.
ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
cd "$ROOT"
GO_BIN=${ASR_GO_BIN:-go}
if ! command -v "$GO_BIN" >/dev/null 2>&1 && [ -x /opt/vps-go/1.27.1/go/bin/go ]; then
  GO_BIN=/opt/vps-go/1.27.1/go/bin/go
fi
OUT="$ROOT/web/.cache/asr-validation-20261007"
mkdir -p "$OUT"
export GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off CGO_ENABLED=0
export GOMODCACHE="$ROOT/web/.cache/go" GOCACHE="$ROOT/web/.cache/build"
"$GO_BIN" -C web/backend test -c -o "$OUT/studio.test" ./internal/studio
"$GO_BIN" -C web/backend test -count=1 ./cmd/... ./internal/references ./internal/research > "$OUT/backend-native-nonstudio.log" 2>&1
"$GO_BIN" -C web/backend vet ./... > "$OUT/vet.log" 2>&1
"$GO_BIN" -C web/backend build -o "$OUT/tarjama" ./cmd/tarjama
qualification=${ASR_QUALIFICATION_DIR:-/home/codex/qualifications/groq-whisper-20261007}
test -r "$qualification/fixtures/provider-cases.json"
name="tarjama-asr-isolated-$$"
cleanup() {
  docker rm -f "$name-checks" "$name-db" >/dev/null 2>&1 || true
  docker network rm "$name" >/dev/null 2>&1 || true
}
trap cleanup EXIT
trap 'exit 130' INT TERM
# Immutable cached images: never pull or rebuild from a mutable tag here.
postgres=sha256:18cfe3ef5e6815560c98237d6216d1e5119702fb0f3894c8785dd58b8bbe5d73
media=sha256:616daff6857e4d9dc52f83dcc2deb7bd97cc6fbf96968ff4d719b9b6d8a53c3e
docker image inspect "$postgres" "$media" >/dev/null
docker network create --internal "$name" >/dev/null
docker run -d --name "$name-db" --network "$name" --network-alias db \
  --read-only --user 70:70 --cap-drop ALL --security-opt no-new-privileges \
  --cpus 1 --memory 512m --pids-limit 100 \
  --tmpfs /var/run/postgresql:size=16m,uid=70,gid=70,mode=0770 --tmpfs /tmp:size=64m --tmpfs /data:size=512m,uid=70,gid=70,mode=0700 \
  -e PGDATA=/data/pgdata -e POSTGRES_USER=test -e POSTGRES_PASSWORD=test-only \
  -e POSTGRES_DB=tarjama_test "$postgres" postgres >/dev/null
ready=false
for attempt in $(seq 1 30); do
  if docker exec "$name-db" pg_isready -U test -d tarjama_test >/dev/null 2>&1; then
    ready=true
    break
  fi
  sleep 1
done
if [ "$ready" != true ]; then
  docker logs --tail 30 "$name-db"
  exit 1
fi
docker run --rm --name "$name-checks" --network "$name" \
  --read-only --user "$(id -u):$(id -g)" --cap-drop ALL --security-opt no-new-privileges \
  --cpus 2 --memory 3g --pids-limit 256 --tmpfs /tmp:size=4g,mode=1777 \
  -v "$ROOT:/work:ro" -v "$qualification/fixtures/provider-cases.json:/fixtures/provider-cases.json:ro" -w /work/web/backend \
  -e ASR_QUALIFICATION_CASES=/fixtures/provider-cases.json \
  -e TEST_DATABASE_URL='postgres://test:test-only@db:5432/tarjama_test?sslmode=disable' \
  -e SUBTITLE_LAYOUT_SCRIPT=/app/subtitle-layout/main.py \
  --entrypoint /work/web/.cache/asr-validation-20261007/studio.test "$media" \
  -test.v -test.timeout 10m > "$OUT/studio-isolated.log" 2>&1
printf 'Backend, vet, build and isolated PostgreSQL studio tests passed. Logs: %s\n' "$OUT"
