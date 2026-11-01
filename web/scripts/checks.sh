#!/bin/sh
set -eu
go test -race -count=1 ./...
go vet ./...
python3 -B -m unittest discover -s /work/web/dubbing -p 'test_*.py' -v
cd /work/web/frontend
npm run build
npm test
