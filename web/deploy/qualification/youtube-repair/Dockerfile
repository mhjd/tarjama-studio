# PRIVATE DIAGNOSTIC CANDIDATE ONLY. No pull and no active-profile change.
# Builder must verify local tag's Docker ID is exactly
# sha256:a296dc8b0c6f5d8bf883bf071a67ec6ff6ca964a6535dea58465fad98bee4e93.
# Use the classic offline builder; digest-qualified FROM can trigger a registry
# HEAD in BuildKit despite --pull=false (already observed on this VPS).
FROM vps-security-media:20261027
USER root
COPY tarjama /usr/local/bin/tarjama
COPY network_trace.py /app/bgutil-candidate/network_trace.py
COPY patch_network_trace.py /tmp/patch_network_trace.py
RUN chmod 0755 /usr/local/bin/tarjama && chmod 0644 /app/bgutil-candidate/network_trace.py && /usr/local/yt-dlp/bin/python3 -B /tmp/patch_network_trace.py && rm /tmp/patch_network_trace.py
USER 10002:10002
