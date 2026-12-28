#!/bin/sh
set -u
rm -rf /var/tmp/zteplus-mihome-core /tmp/zteplus-mihomo-core 2>/dev/null || true
rm -rf /var/run/zteplus/rpkg-v1/.rpkg-upgrade-bak-* 2>/dev/null || true

PORT="${RPKG_ADMIN_PORT:-9119}"
if command -v wget >/dev/null 2>&1; then
  out="$(wget -qO- "http://127.0.0.1:${PORT}/api/overview" 2>/dev/null || true)"
  if [ -n "${out}" ]; then
    printf '%s\n' "${out}"
    exit 0
  fi
fi
echo "mihome legacy tmpfs cleanup completed; mihomo status endpoint: http://127.0.0.1:${PORT}/api/overview"
exit 0
