#!/bin/sh
set -u

# ZTEPlus RPKG v1 entry script for mihomo (supports full bundled and slim auto-bootstrap packages).
# Pure POSIX shell builtins on ZTE stock PATH (NO `tail`, `head`, `dd`, `dirname`, or decimal `sleep`).

SCRIPT_DIR="${0%/*}"
if [ "${SCRIPT_DIR}" = "$0" ]; then SCRIPT_DIR="."; fi
PKG_DIR="${RPKG_PKG_DIR:-$(CDPATH= cd -- "${SCRIPT_DIR}/.." && pwd)}"
DATA_DIR="${RPKG_DATA_DIR:-${PKG_DIR}/data}"
RUN_DIR="${RPKG_RUNTIME_DIR:-/var/run/zteplus/rpkg-v1/mihomo}"

# avail_kb PATH: pure-shell parse of `df -Pk` (never returns header word "Available").
avail_kb() {
  _df_out=$(df -Pk "$1" 2>/dev/null || true)
  _avail=0
  _first=1
  while IFS= read -r _ln; do
    [ -z "${_ln}" ] && continue
    if [ "${_first}" = "1" ]; then _first=0; continue; fi
    set -- ${_ln}
    case "${4:-0}" in
      ''|*[!0-9]*) _avail=0 ;;
      *) _avail="${4}" ;;
    esac
  done <<EOF_DF
${_df_out}
EOF_DF
  echo "${_avail}"
}

SELF_DIR="${RUN_DIR}/self"
mkdir -p "${DATA_DIR}" "${RUN_DIR}/core-data" "${SELF_DIR}" 2>/dev/null || true
rm -rf "/tmp/zteplus-mihome-self" 2>/dev/null || true

COMPANION_SRC="${PKG_DIR}/bin/companion.xz"
MIHOMO_SRC="${PKG_DIR}/bin/mihomo.xz"
[ -f "${COMPANION_SRC}" ] || { echo "mihomo: missing ${COMPANION_SRC}" >&2; exit 1; }

# Choose core tmpfs directory:
#   Prefer /var/tmp/zteplus-mihomo-core. Bundled core is now UPX-packed (~8.3 MiB on tmpfs vs 35.1 MiB before),
#   leaving >25 MiB more tmpfs headroom for host .exec-cache and firmware OTA on small-TMPFS routers (Issue #9).
CORE_DIR="/var/tmp/zteplus-mihomo-core"
mkdir -p "${CORE_DIR}" 2>/dev/null || true

CORE_XZ_SZ=""
if [ -f "${MIHOMO_SRC}" ]; then
  _ws=$(wc -c < "${MIHOMO_SRC}" 2>/dev/null || echo 0)
  set -- ${_ws}
  CORE_XZ_SZ="${1:-0}"
fi
CUR_CORE_STAMP=""
[ -f "${CORE_DIR}/mihomo.stamp" ] && IFS= read -r CUR_CORE_STAMP < "${CORE_DIR}/mihomo.stamp" || true
if [ -n "${CORE_XZ_SZ}" ] && [ "${CUR_CORE_STAMP}" != "${CORE_XZ_SZ}" ]; then
  rm -f "${CORE_DIR}/mihomo" "${CORE_DIR}/mihomo.stamp" "${CORE_DIR}/mihomo.part" 2>/dev/null || true
fi

VAR_AVAIL_KB="$(avail_kb "${CORE_DIR}")"
# If /var/tmp free < 14 MiB (after stale cleanup), try ${RUN_DIR}/core-bin only when it has >= 18 MiB free.
if [ "${VAR_AVAIL_KB}" -lt 14000 ] 2>/dev/null; then
  ALT_DIR="${RUN_DIR}/core-bin"
  mkdir -p "${ALT_DIR}" 2>/dev/null || true
  ALT_AVAIL_KB="$(avail_kb "${ALT_DIR}")"
  if [ "${ALT_AVAIL_KB}" -ge 18000 ] 2>/dev/null; then
    CORE_DIR="${ALT_DIR}"
  fi
fi

# Clean stale cores ONLY in our own inactive legacy directories so tmpfs space is not double-consumed.
if [ "${CORE_DIR}" = "/var/tmp/zteplus-mihomo-core" ]; then
  rm -rf "${RUN_DIR}/core-bin" 2>/dev/null || true
  rm -f /var/tmp/zteplus-mihomo-core/mihomo.part /var/tmp/zteplus-mihomo-core/.core-bootstrap* 2>/dev/null || true
else
  rm -f /var/tmp/zteplus-mihomo-core/mihomo /var/tmp/zteplus-mihomo-core/mihomo.stamp /var/tmp/zteplus-mihomo-core/mihomo.part 2>/dev/null || true
fi
rm -rf "/var/tmp/zteplus-mihome-core" 2>/dev/null || true

# Locate a busybox binary that genuinely has the xzcat applet (stock /usr/bin/xzcat points to /bin/busybox which lacks it).
XZCAT_EXE=""
for bb in /lxc/lxclower/bin/busybox /bin/busybox /usr/bin/busybox; do
  if [ -x "${bb}" ]; then
    # `busybox xzcat` with no stdin returns non-zero usage or EOF error; test if applet name appears in help line.
    if "${bb}" xzcat --help 2>&1 | grep -q "Usage:" 2>/dev/null || "${bb}" --list 2>/dev/null | grep -q "xzcat"; then
      XZCAT_EXE="${bb}"
      break
    fi
  fi
done
if [ -z "${XZCAT_EXE}" ] && command -v xzcat >/dev/null 2>&1; then
  # Standalone xzcat (not busybox symlink without xz) fallback check
  if xzcat --version >/dev/null 2>&1; then XZCAT_EXE="__standalone__"; fi
fi

# decompress_payload SRC DST:
# Runs decompression in a child shell that temporarily moves ITSELF (via exec-preserved PID) into the root
# memory cgroup `/sys/fs/cgroup/memory/cgroup.procs` before writing tmpfs pages. That way, the ~35 MiB uncompressed
# ELF's tmpfs `shmem` pages are charged to the system root cgroup (and remain file-backed reclaimable mappings),
# NOT charged against the plugin's own memory.limit_in_bytes budget.
decompress_payload() {
  src="$1"
  dst="$2"
  stamp="${dst}.stamp"
  tmp="${dst}.tmp.$$"
  raw_sz=$(wc -c < "$src" 2>/dev/null || echo 0)
  set -- ${raw_sz}
  sz="${1:-0}"
  cur=""
  [ -f "$stamp" ] && IFS= read -r cur < "$stamp" || true
  if [ -x "$dst" ] && [ -s "$dst" ] && [ -n "$cur" ] && [ "$cur" = "$sz" ]; then
    return 0
  fi
  rm -f "$dst" "$stamp" "$tmp"

  ok=0
  if [ -n "${XZCAT_EXE}" ]; then
    if [ "${XZCAT_EXE}" != "__standalone__" ]; then
      sh -c '
        echo $$ > /sys/fs/cgroup/memory/cgroup.procs 2>/dev/null || true
        exec "$1" xzcat < "$2" > "$3"
      ' _ "${XZCAT_EXE}" "$src" "$tmp" 2>/tmp/.mihomo-xz.err && [ -s "$tmp" ] && ok=1
    else
      xzcat < "$src" > "$tmp" 2>/tmp/.mihomo-xz.err && [ -s "$tmp" ] && ok=1
    fi
  fi
  # Fallback to companion's built-in pure-Go xz unpacker (works even on BusyBox without xzcat applet).
  if [ "$ok" != "1" ] && [ -x "${SELF_DIR}/companion" ]; then
    sh -c '
      echo $$ > /sys/fs/cgroup/memory/cgroup.procs 2>/dev/null || true
      "$1" --core-unpack "$2" xz < "$3" >/dev/null 2>/dev/null
    ' _ "${SELF_DIR}/companion" "$tmp" "$src" && [ -s "$tmp" ] && ok=1
  fi
  if [ "$ok" != "1" ]; then
    for cmd in "xz -dc" "unxz -c" "/lxc/lxclower/bin/busybox xzcat"; do
      if sh -c 'echo $$ > /sys/fs/cgroup/memory/cgroup.procs 2>/dev/null || true; exec '"$cmd"' < "$1" > "$2"' _ "$src" "$tmp" 2>/tmp/.mihomo-xz.err && [ -s "$tmp" ]; then
        ok=1; break
      fi
    done
  fi
  _err_msg=$(cat /tmp/.mihomo-xz.err 2>/dev/null || true)
  rm -f /tmp/.mihomo-xz.err
  if [ "$ok" != "1" ]; then
    rm -f "$tmp"
    _avail="$(avail_kb "${dst%/*}")"
    _dfl=$(df -Pk "${dst%/*}" 2>/dev/null || true)
    echo "mihomo: failed to decompress $src into $dst (free_kb=${_avail}, detail=${_err_msg}, df=${_dfl})" >&2
    exit 1
  fi
  chmod 0755 "$tmp"
  mv -f "$tmp" "$dst"
  printf '%s\n' "$sz" > "${stamp}.tmp.$$"
  mv -f "${stamp}.tmp.$$" "$stamp"
}

export MIHOMO_CORE_DIR="${CORE_DIR}"
export MIHOMO_BIN="${CORE_DIR}/mihomo"
if [ -f "${MIHOMO_SRC}" ]; then
  decompress_payload "${MIHOMO_SRC}" "${CORE_DIR}/mihomo"
  unset MIHOMO_BOOTSTRAP_CORE 2>/dev/null || true
else
  export MIHOMO_BOOTSTRAP_CORE="${CORE_DIR}/mihomo"
  if [ -x "${CORE_DIR}/mihomo" ] && [ -s "${CORE_DIR}/mihomo" ]; then
    unset MIHOMO_BOOTSTRAP_CORE 2>/dev/null || true
  fi
fi

decompress_payload "${COMPANION_SRC}" "${SELF_DIR}/companion"

export GOMEMLIMIT="${GOMEMLIMIT:-12MiB}"
export MIHOMO_CORE_GOMEMLIMIT="${MIHOMO_CORE_GOMEMLIMIT:-64MiB}"
if [ -f "${PKG_DIR}/bin/mihomo.version" ]; then
  MIHOMO_BUNDLED_VERSION=""
  IFS= read -r MIHOMO_BUNDLED_VERSION < "${PKG_DIR}/bin/mihomo.version" || true
  export MIHOMO_BUNDLED_VERSION
fi

exec "${SELF_DIR}/companion"
