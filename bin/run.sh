#!/bin/sh
set -eu

# ZTEPlus RPKG v1 entry script for mihomo (supports both full bundled and slim auto-bootstrap packages).
# Pure POSIX shell builtins + clean separation between core ELF (${RPKG_RUNTIME_DIR}/core-bin) and host runtime dir.

SCRIPT_DIR="${0%/*}"
if [ "${SCRIPT_DIR}" = "$0" ]; then SCRIPT_DIR="."; fi
PKG_DIR="${RPKG_PKG_DIR:-$(CDPATH= cd -- "${SCRIPT_DIR}/.." && pwd)}"
DATA_DIR="${RPKG_DATA_DIR:-${PKG_DIR}/data}"
RUN_DIR="${RPKG_RUNTIME_DIR:-/var/run/zteplus/rpkg-v1/mihomo}"

avail_kb() {
  _last=""
  while IFS= read -r _ln; do _last="$_ln"; done <<EOF_AVAIL
$(df -k "$1" 2>/dev/null)
EOF_AVAIL
  [ -n "${_last}" ] || { echo 0; return 0; }
  set -- ${_last}
  [ "$#" -ge 4 ] || { echo 0; return 0; }
  printf '%s\n' "${4}"
}

SELF_DIR="${RUN_DIR}/self"
# Use ${RPKG_RUNTIME_DIR}/core-bin (dedicated 96 MiB tmpfs mount) instead of /var/tmp (often only ~25-50 MiB free on ZTE stock tmpfs).
CORE_DIR="/var/tmp/zteplus-mihomo-core"
# Keep legacy tmpfs core dir for downgrade fallback; only remove on clean uninstall if space tight.

mkdir -p "${DATA_DIR}" "${RUN_DIR}/core-data" "${SELF_DIR}" "${CORE_DIR}" 2>/dev/null || true
rm -rf "/tmp/zteplus-mihome-self" "${RUN_DIR}/core-bin" 2>/dev/null || true
# Keep legacy /var/tmp/zteplus-mihome-core if stamp matches (overwrite via atomic rename below).

# Stale core cleanup is handled by host process-group termination and companion's reapStaleMihomo();
# do NOT iterate /proc with external `tr` here (spawning hundreds of 32-bit loader children on ZTE slows startup by 5-10s).

COMPANION_SRC="${PKG_DIR}/bin/companion.xz"
MIHOMO_SRC="${PKG_DIR}/bin/mihomo.xz"

[ -f "${COMPANION_SRC}" ] || { echo "mihomo: missing ${COMPANION_SRC}" >&2; exit 1; }

decompress_payload() {
  src="$1"
  dst="$2"
  stamp="${dst}.stamp"
  tmp="${dst}.tmp.$$"
  # Pure POSIX byte-count without external tr: use wc -c then strip spaces via read
  raw_sz="$(wc -c < "$src" 2>/dev/null || echo 0)"
  set -- ${raw_sz}
  sz="$1"
  cur=""
  [ -f "$stamp" ] && IFS= read -r cur < "$stamp" || true
  if [ -x "$dst" ] && [ -s "$dst" ] && [ "$cur" = "$sz" ]; then
    return 0
  fi
  rm -f "$dst" "$stamp" "$tmp"
  # On ZTE stock firmware /usr/bin/xzcat -> /bin/busybox is a symlink to stock busybox WITHOUT xz applet,
  # whereas /lxc/lxclower/bin/busybox (v1.35) reliably provides xzcat with bounded 2 MiB dict.
  # Test applets explicitly and keep stderr on last attempt for diagnostics.
  ok=0
  for cmd in "/lxc/lxclower/bin/busybox xzcat" "busybox xzcat" "xz -dc" "unxz -c" "xzcat" "/bin/busybox xzcat" "/sbin/busybox xzcat"; do
    # Quick applet capability check to avoid silent broken symlinks
    if [ "${cmd#*busybox}" != "$cmd" ]; then
      if $cmd < "$src" > "$tmp" 2>/dev/null && [ -s "$tmp" ]; then
        ok=1; break
      fi
    else
      if $cmd < "$src" > "$tmp" 2>/dev/null && [ -s "$tmp" ]; then
        ok=1; break
      fi
    fi
  done
  if [ "$ok" != "1" ]; then
    rm -f "$tmp"
    _df_line="$(df -k "${dst%/*}" 2>/dev/null || true)"
    set -- ${_df_line}
    _avail="${4:-unknown}"
    echo "mihomo: failed to decompress $src into $dst (free_kb=${_avail}, PATH=$PATH)" >&2
    exit 1
  fi
  chmod 0755 "$tmp"
  mv -f "$tmp" "$dst"
  printf '%s\n' "$sz" > "${stamp}.tmp.$$"
  mv -f "${stamp}.tmp.$$" "$stamp"
}

export MIHOMO_BIN="${CORE_DIR}/mihomo"
if [ -f "${MIHOMO_SRC}" ]; then
  # Full package: decompress bundled (UPX pre-packed, ~14 MiB) mihomo core immediately (offline ready).
  _raw_mz="$(wc -c < "${MIHOMO_SRC}" 2>/dev/null || echo 0)"; set -- ${_raw_mz}; MIHOMO_SZ="$1"
  CUR_STAMP=""
  [ -f "${CORE_DIR}/mihomo.stamp" ] && IFS= read -r CUR_STAMP < "${CORE_DIR}/mihomo.stamp" || true
  if [ "${CUR_STAMP}" != "${MIHOMO_SZ}" ]; then
    rm -f "${CORE_DIR}/mihomo" "${CORE_DIR}/mihomo.stamp" 2>/dev/null || true
  fi
  decompress_payload "${MIHOMO_SRC}" "${CORE_DIR}/mihomo"
  unset MIHOMO_BOOTSTRAP_CORE 2>/dev/null || true
else
  # Slim package: reuse core already in core-bin if present, otherwise companion downloads UPX core in background.
  # run.sh unsets MIHOMO_BIN override only when core already present so companion can track target path consistently.
  export MIHOMO_BOOTSTRAP_CORE="${CORE_DIR}/mihomo"
  if [ -x "${CORE_DIR}/mihomo" ] && [ -s "${CORE_DIR}/mihomo" ]; then
    unset MIHOMO_BOOTSTRAP_CORE 2>/dev/null || true
  fi
fi

decompress_payload "${COMPANION_SRC}" "${SELF_DIR}/companion"

export GOMEMLIMIT="${GOMEMLIMIT:-12MiB}"
export MIHOMO_CORE_GOMEMLIMIT="${MIHOMO_CORE_GOMEMLIMIT:-40MiB}"
if [ -f "${PKG_DIR}/bin/mihomo.version" ]; then
  MIHOMO_BUNDLED_VERSION=""; IFS= read -r MIHOMO_BUNDLED_VERSION < "${PKG_DIR}/bin/mihomo.version" || true
  export MIHOMO_BUNDLED_VERSION
fi

exec "${SELF_DIR}/companion"
