#!/bin/sh
set -eu

# net_up hook: protect mihomo's LAN-facing transparent redir port from external/WAN access.
# Companion Web UI (9119), DNS (1058), and internal mixed port (17890) all bind strictly to 127.0.0.1.
# Never modify global /proc/sys/net/ipv4/ip_forward (preserves stock FFE/NPU hardware acceleration).

LAN_BR="${RPKG_LAN_BRIDGE:-br0}"
REDIR_PORT="${MIHOMO_REDIR_PORT:-7892}"
CH="ZTEPLUS_PLUG_MIHOMO_GUARD"

cleanup_guard() {
  if command -v iptables >/dev/null 2>&1; then
    i=0
    while [ "$i" -lt 16 ]; do
      iptables -t filter -D INPUT -j "$CH" >/dev/null 2>&1 || break
      i=$((i + 1))
    done
    iptables -t filter -F "$CH" >/dev/null 2>&1 || true
    iptables -t filter -X "$CH" >/dev/null 2>&1 || true
  fi
}

cleanup_guard
if command -v iptables >/dev/null 2>&1; then
  iptables -t filter -N "$CH" >/dev/null 2>&1 || true
  iptables -t filter -A "$CH" -i lo -j ACCEPT >/dev/null 2>&1 || true
  iptables -t filter -A "$CH" -i "$LAN_BR" -j ACCEPT >/dev/null 2>&1 || true
  iptables -t filter -A "$CH" -p tcp --dport "$REDIR_PORT" -j DROP >/dev/null 2>&1 || true
  iptables -t filter -I INPUT 1 -j "$CH" >/dev/null 2>&1 || true
fi

# Clean legacy guard chain from old "mihome" plugin ID if still hooked.
if command -v iptables >/dev/null 2>&1; then
  i=0
  while [ "$i" -lt 16 ]; do
    iptables -t filter -D INPUT -j ZTEPLUS_PLUG_MIHOME_GUARD >/dev/null 2>&1 || break
    i=$((i + 1))
  done
  iptables -t filter -F ZTEPLUS_PLUG_MIHOME_GUARD >/dev/null 2>&1 || true
  iptables -t filter -X ZTEPLUS_PLUG_MIHOME_GUARD >/dev/null 2>&1 || true
fi
exit 0
