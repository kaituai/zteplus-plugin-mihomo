#!/bin/sh
# Idempotent stop/net_down cleanup for mihomo. Compatible with BusyBox ash & dash (POSIX only).
set -u

BRIDGE="${RPKG_LAN_BRIDGE:-br0}"

# 1. Terminate any leftover mihomo process whose command line references our runtime binary path.
for p in /proc/[0-9]*/cmdline; do
  [ -r "$p" ] || continue
  c=$(tr '\000' ' ' < "$p" 2>/dev/null || true)
  case "$c" in
    */zteplus-mihomo-core/mihomo*|*/core-bin/mihomo*|*/mihomo/cache/core/mihomo*|*/mihomo/core-data*mihomo*|*/mihome/core-data*mihomo*)
      pid="${p#/proc/}"
      pid="${pid%/cmdline}"
      if [ "$pid" != "$$" ] && [ -d "/proc/$pid" ]; then
        kill -KILL "$pid" 2>/dev/null || true
      fi
      ;;
  esac
done

# 2. Remove custom firewall chains owned by this plugin (all prefixed ZTEPLUS_PLUG_).
if command -v iptables >/dev/null 2>&1; then
  i=0
  while [ "$i" -lt 16 ]; do
    iptables -t nat -D PREROUTING -i "$BRIDGE" -j ZTEPLUS_PLUG_MIHOMO_IP >/dev/null 2>&1 || break
    i=$((i + 1))
  done
  i=0
  while [ "$i" -lt 16 ]; do
    iptables -t nat -D PREROUTING -i "$BRIDGE" -j ZTEPLUS_PLUG_MIHOMO_DNS_EX >/dev/null 2>&1 || break
    i=$((i + 1))
  done
  i=0
  while [ "$i" -lt 16 ]; do
    iptables -t nat -D PREROUTING -j ZTEPLUS_PLUG_MIHOMO_DNS_EX >/dev/null 2>&1 || break
    i=$((i + 1))
  done
  i=0
  while [ "$i" -lt 16 ]; do
    iptables -t filter -D FORWARD -i "$BRIDGE" -j ZTEPLUS_PLUG_MIHOMO_QUIC >/dev/null 2>&1 || break
    i=$((i + 1))
  done
  i=0
  while [ "$i" -lt 16 ]; do
    iptables -t filter -D INPUT -j ZTEPLUS_PLUG_MIHOMO_GUARD >/dev/null 2>&1 || break
    i=$((i + 1))
  done
  i=0
  while [ "$i" -lt 16 ]; do
    iptables -t filter -D INPUT -j ZTEPLUS_PLUG_MIHOMO_MIX >/dev/null 2>&1 || break
    i=$((i + 1))
  done

  for tbl in nat filter; do
    for ch in ZTEPLUS_PLUG_MIHOMO_IP ZTEPLUS_PLUG_MIHOMO_DNS_EX ZTEPLUS_PLUG_MIHOMO_QUIC ZTEPLUS_PLUG_MIHOMO_GUARD ZTEPLUS_PLUG_MIHOMO_MIX; do
      iptables -t "$tbl" -F "$ch" >/dev/null 2>&1 || true
      iptables -t "$tbl" -X "$ch" >/dev/null 2>&1 || true
    done
  done
fi

# Also clean legacy chains from old "mihome" plugin ID if present.
if command -v iptables >/dev/null 2>&1; then
  for pair in "nat PREROUTING ZTEPLUS_PLUG_MIHOME_IP" "filter FORWARD ZTEPLUS_PLUG_MIHOME_QUIC" "filter INPUT ZTEPLUS_PLUG_MIHOME_GUARD"; do
    set -- $pair
    i=0
    while [ "$i" -lt 16 ]; do
      iptables -t "$1" -D "$2" -j "$3" >/dev/null 2>&1 || break
      i=$((i + 1))
    done
    iptables -t "$1" -F "$3" >/dev/null 2>&1 || true
    iptables -t "$1" -X "$3" >/dev/null 2>&1 || true
  done
fi
# 3. Free tmpfs space occupied by the extracted mihomo core ELF so host .exec-cache (other plugins)
# and firmware OTA can use the full tmpfs while this plugin is stopped (Issue #9). It is re-extracted
# on next start by bin/run.sh within ~1 second.
for f in \
  /var/tmp/zteplus-mihomo-core/mihomo \
  /var/tmp/zteplus-mihomo-core/mihomo.stamp \
  /var/tmp/zteplus-mihomo-core/mihomo.part \
  /var/tmp/zteplus-mihome-core/mihomo \
  "${RPKG_RUNTIME_DIR:-/var/run/zteplus/rpkg-v1/mihomo}/core-bin/mihomo" \
  "${RPKG_RUNTIME_DIR:-/var/run/zteplus/rpkg-v1/mihomo}/core-bin/mihomo.stamp"; do
  rm -f "$f" 2>/dev/null || true
done
rm -rf /var/tmp/zteplus-mihomo-core/.stage 2>/dev/null || true
exit 0
