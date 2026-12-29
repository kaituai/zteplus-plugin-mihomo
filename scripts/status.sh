#!/bin/sh
set -u
# Note: never touch host-managed .rpkg-upgrade-bak-* or active runtime directories during status query.

PORT="${RPKG_ADMIN_PORT:-9119}"
if command -v wget >/dev/null 2>&1; then
  out="$(wget -qO- "http://127.0.0.1:${PORT}/api/overview" 2>/dev/null || true)"
  if [ -n "${out}" ]; then
    printf '%s\n' "${out}"
    exit 0
  fi
fi
echo "mihomo status endpoint: http://127.0.0.1:${PORT}/api/overview"
exit 0
