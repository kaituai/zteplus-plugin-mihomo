#!/bin/sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT HUP INT TERM

cat > "$tmp_dir/iptables" <<'MOCK'
#!/bin/sh
printf '%s\n' "$*" >> "$IPTABLES_LOG"
case " $* " in
  *' -D '*) exit 1 ;;
esac
exit 0
MOCK
chmod +x "$tmp_dir/iptables"

log_file="$tmp_dir/iptables.log"
IPTABLES_LOG="$log_file" \
PATH="$tmp_dir:$PATH" \
RPKG_LAN_BRIDGE=br-test \
MIHOMO_REDIR_PORT=7899 \
  sh "$script_dir/net_up.sh"

require_rule() {
  if ! grep -Fqx -- "$1" "$log_file"; then
    echo "expected iptables rule not found: $1" >&2
    exit 1
  fi
}

require_rule '-t filter -A ZTEPLUS_PLUG_MIHOMO_GUARD -i br-test -p tcp --dport 7899 -j ACCEPT'
require_rule '-t filter -A ZTEPLUS_PLUG_MIHOMO_GUARD -p tcp --dport 7899 -j DROP'
require_rule '-t filter -A ZTEPLUS_PLUG_MIHOMO_GUARD -j RETURN'

if grep -Fq -- '-i br-test -j ACCEPT' "$log_file"; then
  echo 'LAN traffic must not bypass host INPUT rules' >&2
  exit 1
fi

echo 'net_up firewall guard regression checks passed'
