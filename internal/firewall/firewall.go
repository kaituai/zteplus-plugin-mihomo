package firewall

import (
	"context"
	"fmt"
	"net"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Chain names MUST start with ZTEPLUS_PLUG_ so ZTEPlus emergency rescue sweeps them automatically.
const (
	ChainNat   = "ZTEPLUS_PLUG_MIHOMO_IP"
	ChainGuard = "ZTEPLUS_PLUG_MIHOMO_QUIC"
	ChainDNSEx = "ZTEPLUS_PLUG_MIHOMO_DNS_EX"
	ChainLAN   = "ZTEPLUS_PLUG_MIHOMO_MIX"
)

// Private / reserved IPv4 blocks that MUST NEVER be redirected to proxy.
var reservedDstCIDRs = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
	"169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16",
	"224.0.0.0/4", "240.0.0.0/4",
}

// Manager maintains custom iptables rules for public IP/CIDR and per-device (SRC-IP) proxy rules
// (host native REDIRECT handles 198.18.0.0/15 Fake-IP via manifest redirect_cidrs).
// It never modifies global /proc/sys/net/ipv4/ip_forward or non-ZTEPLUS chains.
type Manager struct {
	LanIface   string
	RedirPort  int
	RejectQUIC bool
	QuicExemptIPCIDRs []string
}

// Apply reconciles custom chains idempotently (compatible with iptables v1.4.13: no -w, no --comment).
// exemptSrcCIDRs lists `direct` (整机直连·豁免) device CIDRs whose DNS (port 53) must ALSO bypass
// DNS redirection (ZTEPLUS_DNS_REDIR / mihomo 1058) so they receive REAL IPs instead of Fake-IP 198.18.x.x
// (otherwise exempt devices get fake IPs from DNS while their packets bypass mihomo -> blackhole).
func (m *Manager) Apply(ctx context.Context, proxyDstCIDRs, directDstCIDRs, proxySrcCIDRs, directSrcCIDRs, exemptSrcCIDRs []string) error {
	return m.ApplyOversea(ctx, proxyDstCIDRs, directDstCIDRs, proxySrcCIDRs, directSrcCIDRs, exemptSrcCIDRs, nil)
}

// ApplyOversea additionally accepts overseaSrcCIDRs (`oversea` 海外代理·国内直连 device CIDRs).
// Oversea devices are deliberately NOT TCP-redirected into mihomo: domestic traffic keeps the stock
// FFE hardware-accelerated kernel path at full bandwidth, and overseas traffic enters the tunnel via
// Fake-IP DNS + the stock 198.18.0.0/15 redirect. Only the QUIC/UDP-443 guard still applies so QUIC
// falls back to capturable TCP (Issue #7: game boosters & downloads must run at full bandwidth).
func (m *Manager) ApplyOversea(ctx context.Context, proxyDstCIDRs, directDstCIDRs, proxySrcCIDRs, directSrcCIDRs, exemptSrcCIDRs, overseaSrcCIDRs []string) error {
	m.Cleanup(ctx)

	dstProxy := dedupeValidCIDRs(proxyDstCIDRs, directDstCIDRs)
	dstDirect := dedupeValidCIDRs(directDstCIDRs, nil)
	srcProxy := dedupeValidCIDRs(proxySrcCIDRs, directSrcCIDRs)
	srcDirect := dedupeValidCIDRs(directSrcCIDRs, nil)

	exDirect := dedupeValidCIDRs(exemptSrcCIDRs, nil)
	exOversea := dedupeValidCIDRs(overseaSrcCIDRs, nil)
	needNat := len(dstProxy) > 0 || len(srcProxy) > 0
	needQuic := m.RejectQUIC || len(srcProxy) > 0 || len(exOversea) > 0
	needDNSEx := len(exDirect) > 0

	if needDNSEx {
		if _, err := m.exec(ctx, "-t", "nat", "-N", ChainDNSEx); err == nil {
			// ACCEPT in nat PREROUTING stops traversing subsequent nat PREROUTING chains
			// (including host ZTEPLUS_DNS_REDIR on 53 and Fake-IP redirect on 198.18/15).
			for _, sc := range exDirect {
				_, _ = m.exec(ctx, "-t", "nat", "-A", ChainDNSEx, "-s", sc, "-p", "udp", "--dport", "53", "-j", "ACCEPT")
				_, _ = m.exec(ctx, "-t", "nat", "-A", ChainDNSEx, "-s", sc, "-p", "tcp", "--dport", "53", "-j", "ACCEPT")
			}
			// Insert at position 1 on LAN bridge (and fallback without -i if bridge insert fails) so
			// it precedes host ZTEPLUS_DNS_REDIR rules.
			inserted := false
			if m.LanIface != "" {
				if _, err := m.exec(ctx, "-t", "nat", "-I", "PREROUTING", "1", "-i", m.LanIface, "-j", ChainDNSEx); err == nil {
					inserted = true
				}
			}
			if !inserted {
				_, _ = m.exec(ctx, "-t", "nat", "-I", "PREROUTING", "1", "-j", ChainDNSEx)
			}
		}
	}
	if !needNat && !needQuic {
		return nil
	}

	if needNat {
		if out, err := m.exec(ctx, "-t", "nat", "-N", ChainNat); err != nil {
			return fmt.Errorf("create chain %s: %s", ChainNat, out)
		}
		// 1. Always bypass private/reserved destinations first (never hijack LAN/router).
		for _, priv := range reservedDstCIDRs {
			_, _ = m.exec(ctx, "-t", "nat", "-A", ChainNat, "-d", priv, "-j", "RETURN")
		}
		// 2. Explicit direct source-device exceptions.
		for _, sc := range srcDirect {
			_, _ = m.exec(ctx, "-t", "nat", "-A", ChainNat, "-s", sc, "-j", "RETURN")
		}
		// 3. Explicit direct destination IP exceptions.
		for _, dc := range dstDirect {
			_, _ = m.exec(ctx, "-t", "nat", "-A", ChainNat, "-d", dc, "-j", "RETURN")
		}
		// 4. Per-device full-proxy TCP redirect (non-private destinations only).
		for _, sc := range srcProxy {
			_, _ = m.exec(ctx, "-t", "nat", "-A", ChainNat, "-p", "tcp", "-s", sc, "-j", "REDIRECT", "--to-ports", fmt.Sprint(m.RedirPort))
		}
		// 5. Explicit public destination IP/CIDR proxy TCP redirect.
		for _, pc := range dstProxy {
			_, _ = m.exec(ctx, "-t", "nat", "-A", ChainNat, "-p", "tcp", "-d", pc, "-j", "REDIRECT", "--to-ports", fmt.Sprint(m.RedirPort))
		}
		// Hook into PREROUTING from LAN bridge.
		if m.LanIface != "" {
			if out, err := m.exec(ctx, "-t", "nat", "-A", "PREROUTING", "-i", m.LanIface, "-j", ChainNat); err != nil {
				m.Cleanup(ctx)
				return fmt.Errorf("hook PREROUTING: %s", out)
			}
		}
	}

	if needQuic {
		if out, err := m.exec(ctx, "-t", "filter", "-N", ChainGuard); err != nil {
			return fmt.Errorf("create chain %s: %s", ChainGuard, out)
		}
		// Telegram official IP ranges keep UDP 443 allowed so mini-apps & voice/video calls work
		// even while QUIC rejection is enabled for all other traffic (Issue #11).
		for _, qc := range m.QuicExemptIPCIDRs {
			_, _ = m.exec(ctx, "-t", "filter", "-A", ChainGuard, "-d", qc, "-p", "udp", "-j", "RETURN")
		}
		for _, priv := range reservedDstCIDRs {
			_, _ = m.exec(ctx, "-t", "filter", "-A", ChainGuard, "-d", priv, "-j", "RETURN")
		}
		// Exempted direct devices keep native QUIC even when global QUIC reject is enabled.
		for _, sc := range srcDirect {
			_, _ = m.exec(ctx, "-t", "filter", "-A", ChainGuard, "-s", sc, "-j", "RETURN")
		}
		if m.RejectQUIC {
			_, _ = m.exec(ctx, "-t", "filter", "-A", ChainGuard, "-p", "udp", "--dport", "443", "-j", "REJECT")
		} else {
			// Global QUIC reject is off, but full/oversea-proxied devices still fall back to TCP so SNI & redir capture all HTTPS.
			for _, sc := range srcProxy {
				_, _ = m.exec(ctx, "-t", "filter", "-A", ChainGuard, "-s", sc, "-p", "udp", "--dport", "443", "-j", "REJECT")
			}
			for _, sc := range exOversea {
				_, _ = m.exec(ctx, "-t", "filter", "-A", ChainGuard, "-s", sc, "-p", "udp", "--dport", "443", "-j", "REJECT")
			}
		}
		if m.LanIface != "" {
			_, _ = m.exec(ctx, "-t", "filter", "-A", "FORWARD", "-i", m.LanIface, "-j", ChainGuard)
		}
	}
	return nil
}

// ReconcileLANProxyGuard maintains ZTEPLUS_PLUG_MIHOMO_LAN on INPUT so the optional LAN mixed
// listener is reachable ONLY from loopback and LAN bridge (never WAN/other interfaces), and fully
// DROP-blocked on all interfaces when disabled.
func (m *Manager) ReconcileLANProxyGuard(ctx context.Context, enabled bool, port int) {
	if port < 1024 || port > 65535 {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	for i := 0; i < 16; i++ {
		if _, err := m.exec(cctx, "-t", "filter", "-D", "INPUT", "-j", ChainLAN); err != nil {
			break
		}
	}
	_, _ = m.exec(cctx, "-t", "filter", "-F", ChainLAN)
	_, _ = m.exec(cctx, "-t", "filter", "-X", ChainLAN)
	if _, err := m.exec(cctx, "-t", "filter", "-N", ChainLAN); err != nil {
		return
	}
	portStr := strconv.Itoa(port)
	_, _ = m.exec(cctx, "-t", "filter", "-A", ChainLAN, "-i", "lo", "-p", "tcp", "--dport", portStr, "-j", "ACCEPT")
	if enabled && m.LanIface != "" {
		_, _ = m.exec(cctx, "-t", "filter", "-A", ChainLAN, "-i", m.LanIface, "-p", "tcp", "--dport", portStr, "-j", "ACCEPT")
	}
	// DROP both tcp and udp packets to this port arriving on non-LAN interfaces or when disabled.
	_, _ = m.exec(cctx, "-t", "filter", "-A", ChainLAN, "-p", "tcp", "--dport", portStr, "-j", "DROP")
	_, _ = m.exec(cctx, "-t", "filter", "-A", ChainLAN, "-p", "udp", "--dport", portStr, "-j", "DROP")
	_, _ = m.exec(cctx, "-t", "filter", "-I", "INPUT", "1", "-j", ChainLAN)
}

// CleanupLANProxyGuard removes the LAN proxy INPUT guard chain on plugin shutdown.
func (m *Manager) CleanupLANProxyGuard(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for i := 0; i < 16; i++ {
		if _, err := m.exec(cctx, "-t", "filter", "-D", "INPUT", "-j", ChainLAN); err != nil {
			break
		}
	}
	_, _ = m.exec(cctx, "-t", "filter", "-F", ChainLAN)
	_, _ = m.exec(cctx, "-t", "filter", "-X", ChainLAN)
}

// Cleanup removes jumps and deletes owned chains. Safe to call repeatedly.
func (m *Manager) Cleanup(ctx context.Context) {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	type spec struct{ table, hook, chain string }
	for _, s := range []spec{
		{"nat", "PREROUTING", ChainNat},
		{"nat", "PREROUTING", ChainDNSEx},
		{"filter", "FORWARD", ChainGuard},
	} {
		for i := 0; i < 16; i++ {
			args := []string{"-t", s.table, "-D", s.hook}
			if m.LanIface != "" {
				args = append(args, "-i", m.LanIface)
			}
			args = append(args, "-j", s.chain)
			if _, err := m.exec(cctx, args...); err != nil {
				break
			}
		}
		// Also remove non-interface-specific hook rules (fallback insertions).
		for i := 0; i < 16; i++ {
			if _, err := m.exec(cctx, "-t", s.table, "-D", s.hook, "-j", s.chain); err != nil {
				break
			}
		}
		_, _ = m.exec(cctx, "-t", s.table, "-F", s.chain)
		_, _ = m.exec(cctx, "-t", s.table, "-X", s.chain)
	}
}

func (m *Manager) exec(ctx context.Context, args ...string) (string, error) {
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "iptables", args...)
	b, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(b)), err
}

func dedupeValidCIDRs(in, exclude []string) []string {
	ex := map[string]bool{}
	for _, e := range exclude {
		ex[strings.TrimSpace(e)] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range in {
		c = strings.TrimSpace(c)
		if c == "" || seen[c] || ex[c] || !isValidIPv4CIDR(c) {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func isValidIPv4CIDR(s string) bool {
	ip, _, err := net.ParseCIDR(s)
	return err == nil && ip != nil && ip.To4() != nil
}
