#!/bin/sh
# Restricted UID10001. /control and /verification are administered RO mounts.
set -eu
while [ ! -r /control/go ]; do sleep 1; done
tarjama fresh-pipeline-qualification run --config-file /identity/fresh.json
# READY is deliberately not PASS. Keep the ordinary container available for
# the admin's exec of attest, with the same UID/capabilities/RO mounts.
exec sleep 3600
