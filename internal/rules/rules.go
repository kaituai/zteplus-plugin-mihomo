package rules

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"sort"
	"strings"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

var privateCIDRs = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8",
	"169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24",
	"192.168.0.0/16", "198.51.100.0/24", "203.0.113.0/24",
	"224.0.0.0/4", "240.0.0.0/4", "255.255.255.255/32",
}

// PrivateIPv4Prefixes returns reserved/private IPv4 blocks excluded from any proxy path.
func PrivateIPv4Prefixes() []netip.Prefix {
	out := make([]netip.Prefix, 0, len(privateCIDRs))
	for _, c := range privateCIDRs {
		if p, err := netip.ParsePrefix(c); err == nil {
			out = append(out, p)
		}
	}
	return out
}

var wildcardChars = regexp.MustCompile(`[*?]`)

// RuleToMihomo converts a RuleItem into a mihomo rule payload (without target) or false if invalid/private-proxied.
func RuleToMihomo(r config.RuleItem) (string, bool) {
	v := strings.TrimSpace(strings.ToLower(r.Value))
	if v == "" {
		return "", false
	}
	switch r.Type {
	case "src-ipc":
		cidr, ok := normalizeIPv4CIDR(v)
		if !ok {
			return "", false
		}
		return "SRC-IP-CIDR," + cidr, true

	case "ipc":
		if strings.Contains(v, "/") {
			_, ipnet, err := net.ParseCIDR(v)
			if err != nil {
				return "", false
			}
			v = ipnet.String()
			if ip4 := ipnet.IP.To4(); ip4 != nil {
				if r.Target != "DIRECT" && overlapsPrivate(ipnet) {
					return "", false
				}
				return "IP-CIDR," + v, true
			}
			return "IP-CIDR6," + v, true
		}
		ip := net.ParseIP(v)
		if ip == nil {
			return "", false
		}
		if ip4 := ip.To4(); ip4 != nil {
			_, ipnet, _ := net.ParseCIDR(ip4.String() + "/32")
			if r.Target != "DIRECT" && overlapsPrivate(ipnet) {
				return "", false
			}
			return "IP-CIDR," + ip4.String() + "/32", true
		}
		return "IP-CIDR6," + v + "/128", true

	case "domain":
		v = strings.TrimPrefix(v, "*.")
		if v == "" || strings.ContainsAny(v, " /\\:@") {
			return "", false
		}
		return "DOMAIN," + v, true

	case "keyword":
		if v == "" || strings.ContainsAny(v, " /\\:@,") {
			return "", false
		}
		return "DOMAIN-KEYWORD," + v, true

	case "wildcard":
		if !wildcardChars.MatchString(v) {
			return "DOMAIN-SUFFIX," + strings.TrimPrefix(v, "."), true
		}
		return "DOMAIN-WILDCARD," + v, true

	default: // suffix
		v = strings.TrimPrefix(v, "*.")
		v = strings.TrimPrefix(v, "+.")
		if v == "" || strings.ContainsAny(v, " /\\:@") {
			return "", false
		}
		return "DOMAIN-SUFFIX," + v, true
	}
}

func normalizeIPv4CIDR(v string) (string, bool) {
	if strings.Contains(v, "/") {
		_, ipnet, err := net.ParseCIDR(v)
		if err != nil || ipnet.IP.To4() == nil {
			return "", false
		}
		return ipnet.String(), true
	}
	ip := net.ParseIP(v)
	if ip == nil || ip.To4() == nil {
		return "", false
	}
	return ip.To4().String() + "/32", true
}

func directMirrorURL(rawURL string) string {
	const p = "https://raw.githubusercontent.com/"
	if strings.HasPrefix(rawURL, p) {
		return "https://gh-proxy.com/" + rawURL
	}
	return rawURL
}

func overlapsPrivate(target *net.IPNet) bool {
	for _, p := range PrivateIPv4Prefixes() {
		_, pn, _ := net.ParseCIDR(p.String())
		if pn == nil || target == nil {
			continue
		}
		if pn.Contains(target.IP) || target.Contains(pn.IP) {
			return true
		}
	}
	return false
}

// CompileOutput is the result of compiling user rules into mihomo config & iptables sections.
type CompileOutput struct {
	MihomoRules    []string
	FakeIPFilter   []string
	RuleProviders  map[string]any
	ProxyIPCIDRs   []string
	DirectIPCIDRs  []string
	ProxySrcCIDRs  []string
	DirectSrcCIDRs []string
	// OverseaSrcCIDRs are `oversea` (海外代理·国内直连) device CIDRs. They are NOT iptables-redirected:
	// domestic traffic stays on the stock FFE hardware-accelerated kernel path (full bandwidth), while
	// overseas traffic enters the tunnel via Fake-IP DNS + stock 198.18.0.0/15 redirect. They only need
	// the QUIC/UDP-443 guard so QUIC falls back to capturable TCP.
	OverseaSrcCIDRs []string
	RuleCount      int
	ExemptSrcCIDRs []string // `direct` (整机直连·豁免) source CIDRs that must also bypass DNS redirect/Fake-IP
	HasOversea     bool
	// QuicExemptIPCIDRs are destination CIDRs exempted from QUIC/UDP-443 rejection so Telegram mini-apps and calls work while other QUIC is forced to TCP (Issue #11).
	QuicExemptIPCIDRs []string
}

var builtinCaptiveDomains = []string{
	"connectivitycheck.gstatic.com", "connect.rom.miui.com", "captive.apple.com",
	"www.msftconnecttest.com", "www.msftncsi.com", "connectivitycheck.android.com",
}

var builtinIntranetSuffixes = []string{
	"lan", "local", "localhost", "home.arpa", "internal", "arpa", "home", "invalid", "test", "onion",
}

// BuiltinFakeIPFilterDomains returns human-readable built-in real-ip exclusions for UI display.
func BuiltinFakeIPFilterDomains() []string {
	out := make([]string, 0, len(builtinIntranetSuffixes)+len(builtinCaptiveDomains))
	for _, d := range builtinIntranetSuffixes {
		out = append(out, "+."+d)
	}
	out = append(out, builtinCaptiveDomains...)
	return out
}

// NormalizeFakeIPFilterRule converts a user-entered fake-ip-filter line into a valid mihomo
// `fake-ip-filter-mode: rule` real-ip entry. Supports Clash domain rules (DOMAIN/DOMAIN-SUFFIX/
// DOMAIN-KEYWORD/DOMAIN-WILDCARD), wildcard/suffix shorthand (+., *., .), and exact hostnames.
func NormalizeFakeIPFilterRule(raw string) (string, bool) {
	v := strings.TrimSpace(raw)
	if v == "" || strings.HasPrefix(v, "#") {
		return "", false
	}
	if hi := strings.Index(v, " #"); hi >= 0 {
		v = strings.TrimSpace(v[:hi])
	}
	v = strings.TrimSpace(strings.TrimPrefix(v, "- "))
	v = strings.Trim(v, `"'`)
	if v == "" {
		return "", false
	}

	// Explicit Clash rule syntax: TYPE,payload[,real-ip|fake-ip]
	if strings.Contains(v, ",") {
		parts := strings.Split(v, ",")
		if len(parts) < 2 {
			return "", false
		}
		kind := strings.ToUpper(strings.TrimSpace(parts[0]))
		payload := strings.ToLower(strings.TrimSpace(parts[1]))
		if payload == "" || strings.ContainsAny(payload, " /\\:@") {
			return "", false
		}
		switch kind {
		case "DOMAIN":
			payload = strings.TrimSuffix(strings.TrimPrefix(payload, "*."), ".")
			if payload == "" {
				return "", false
			}
			return "DOMAIN," + payload + ",real-ip", true
		case "DOMAIN-SUFFIX":
			payload = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(payload, "+."), "*."), "."), ".")
			if payload == "" {
				return "", false
			}
			return "DOMAIN-SUFFIX," + payload + ",real-ip", true
		case "DOMAIN-KEYWORD":
			return "DOMAIN-KEYWORD," + payload + ",real-ip", true
		case "DOMAIN-WILDCARD":
			return "DOMAIN-WILDCARD," + payload + ",real-ip", true
		default:
			return "", false
		}
	}

	lower := strings.ToLower(strings.TrimSuffix(v, "."))
	if lower == "" || strings.ContainsAny(lower, " /\\:@") {
		return "", false
	}
	if strings.HasPrefix(lower, "+.") || strings.HasPrefix(lower, ".") {
		dom := strings.TrimLeft(lower, "+.")
		if dom == "" {
			return "", false
		}
		if wildcardChars.MatchString(dom) {
			return "DOMAIN-WILDCARD," + lower + ",real-ip", true
		}
		return "DOMAIN-SUFFIX," + dom + ",real-ip", true
	}
	if strings.HasPrefix(lower, "*.") {
		dom := strings.TrimPrefix(lower, "*.")
		if dom == "" {
			return "", false
		}
		if wildcardChars.MatchString(dom) {
			return "DOMAIN-WILDCARD," + lower + ",real-ip", true
		}
		return "DOMAIN-SUFFIX," + dom + ",real-ip", true
	}
	if wildcardChars.MatchString(lower) {
		return "DOMAIN-WILDCARD," + lower + ",real-ip", true
	}
	return "DOMAIN," + lower + ",real-ip", true
}

func matchFakeIPFilterEntry(entry, host string) bool {
	ruleLine, ok := NormalizeFakeIPFilterRule(entry)
	if !ok {
		return false
	}
	parts := strings.Split(ruleLine, ",")
	if len(parts) < 2 {
		return false
	}
	kind, payload := parts[0], parts[1]
	switch kind {
	case "DOMAIN":
		return host == payload
	case "DOMAIN-SUFFIX":
		return host == payload || strings.HasSuffix(host, "."+payload)
	case "DOMAIN-KEYWORD":
		return strings.Contains(host, payload)
	case "DOMAIN-WILDCARD":
		return matchSimpleWildcard(payload, host)
	default:
		return false
	}
}

// Compile builds mihomo rules + Fake-IP filter rules + custom iptables CIDR lists.
//
// Strict rule priority (first match wins):
//  1. Private/reserved CIDRs & intranet/reserved suffixes -> DIRECT (hard lock, never overridable)
//  2. Direct/proxy overrides (优先直连例外 + 额外代理域名; exact entries before suffix, direct wins ties)
//  3. User custom DIRECT rules & optional game platform direct
//  4. Per-device policies (whitelist mode disables blanket proxy so unlisted domains stay direct)
//  5. Built-in domestic direct protection / custom rules / scenes / enabled rule-providers
//  6. Built-in offline community proxy list (whitelist mode)
//  7. MATCH,<DefaultTarget>
//
// Fake-IP strategy (critical for ZTEPlus redirect_cidrs=["198.18.0.0/15"] + FFE hardware offload):
//   - CoreModeDirect: FakeIPFilter=["MATCH,real-ip"] and zero custom iptables redirects -> 100% stock FFE direct.
//   - CoreModeGlobal: Intranet stays real-ip, tail is "MATCH,fake-ip" so all external domains enter tunnel.
//   - CoreModeRule:   Each rule emits real-ip (DIRECT/REJECT) or fake-ip (proxy group);
//     tail is "MATCH,real-ip" when DefaultTarget is DIRECT/REJECT (or whitelist mode), or "MATCH,fake-ip" when DefaultTarget is a proxy group.
type overrideEntry struct {
	Exact bool
	Dom   string
}

// parseOverrideDomains parses direct_overrides / proxy_overrides into canonical exact/suffix entries.
func parseOverrideDomains(list []string) []overrideEntry {
	var out []overrideEntry
	seen := map[string]bool{}
	for _, key := range config.ParseOverrideTokens(strings.Join(list, "\n")) {
		if seen[key] {
			continue
		}
		seen[key] = true
		exact := strings.HasPrefix(key, "=")
		out = append(out, overrideEntry{Exact: exact, Dom: strings.TrimPrefix(key, "=")})
	}
	return out
}

// matchExactOverride matches an exact (=domain) override entry.
func matchExactOverride(entries []overrideEntry, host string) (overrideEntry, bool) {
	for _, e := range entries {
		if e.Exact && host == e.Dom {
			return e, true
		}
	}
	return overrideEntry{}, false
}

// matchSuffixOverride matches a suffix override entry (domain or subdomain).
func matchSuffixOverride(entries []overrideEntry, host string) (overrideEntry, bool) {
	for _, e := range entries {
		if !e.Exact && (host == e.Dom || strings.HasSuffix(host, "."+e.Dom)) {
			return e, true
		}
	}
	return overrideEntry{}, false
}

// effectiveRulePolicy resolves the active diversion preset (whitelist / outside / custom) and whether
// whitelist mode is active. WhitelistMode remains authoritative when mutated directly (e.g. tests).
func effectiveRulePolicy(s config.Settings) (mode string, whitelist bool, rawDT string) {
	rawDT = strings.TrimSpace(s.DefaultTarget)
	whitelist = s.WhitelistMode
	mode = strings.ToLower(strings.TrimSpace(s.RulePolicyMode))
	if whitelist {
		mode = "whitelist"
	}
	if mode == "whitelist" && !whitelist {
		mode = ""
	}
	if mode == "" {
		if rawDT != "" && rawDT != "DIRECT" && rawDT != "REJECT" {
			mode = "outside"
		} else {
			mode = "custom"
		}
	}
	if mode == "outside" && (rawDT == "DIRECT" || rawDT == "REJECT") {
		mode = "custom"
	}
	return mode, whitelist, rawDT
}

func Compile(s config.Settings) CompileOutput {
	out := CompileOutput{RuleProviders: map[string]any{}}

	// System captive-portal / connectivity-check domains MUST return real IPs so phones/PCs never
	// show "connected to Wi-Fi but no internet" false-alarms when routed or intercepted.
	var fakeFilterRaw []string
	for _, d := range builtinCaptiveDomains {
		fakeFilterRaw = append(fakeFilterRaw, "DOMAIN,"+d+",real-ip")
		out.MihomoRules = append(out.MihomoRules, "DOMAIN,"+d+",DIRECT")
	}

	// Hard intranet locks (always first in both rules and FakeIPFilter).
	out.MihomoRules = append(out.MihomoRules, "IP-CIDR,127.0.0.0/8,DIRECT,no-resolve")
	for _, p := range PrivateIPv4Prefixes() {
		if p.String() == "127.0.0.0/8" {
			continue
		}
		out.MihomoRules = append(out.MihomoRules, fmt.Sprintf("IP-CIDR,%s,DIRECT,no-resolve", p.String()))
	}
	for _, d := range builtinIntranetSuffixes {
		out.MihomoRules = append(out.MihomoRules, "DOMAIN-SUFFIX,"+d+",DIRECT")
		fakeFilterRaw = append(fakeFilterRaw, "DOMAIN-SUFFIX,"+d+",real-ip")
	}

	// User-defined custom fake-ip-filter entries (always take precedence over proxy rules so LAN/hosts
	// domains resolve to their real IPs instead of 198.18.x.x Fake-IPs).
	var customFakeFilter []string
	for _, raw := range s.FakeIPFilter {
		if ruleLine, ok := NormalizeFakeIPFilterRule(raw); ok {
			customFakeFilter = append(customFakeFilter, ruleLine)
			fakeFilterRaw = append(fakeFilterRaw, ruleLine)
		}
	}

	directCIDRSet := map[string]bool{}

	groupTargets := map[string]bool{"DIRECT": true, "REJECT": true}
	for _, g := range s.Groups {
		groupTargets[g.Name] = true
	}
	validTarget := func(t string) bool { return groupTargets[t] }

	mode, whitelist, rawDT := effectiveRulePolicy(s)
	ruleProxyTarget := s.ResolveProxyTarget(s.RuleProxyTarget)
	if ruleProxyTarget == "" {
		ruleProxyTarget = s.ResolveProxyTarget(rawDT)
	}
	if ruleProxyTarget == "" || !validTarget(ruleProxyTarget) {
		ruleProxyTarget = "DIRECT"
	}
	overrideProxyTarget := ruleProxyTarget
	if !whitelist && rawDT != "" && rawDT != "DIRECT" && rawDT != "REJECT" && validTarget(rawDT) {
		overrideProxyTarget = rawDT
	}

	// Priority direct/proxy overrides (优先直连例外 + 额外代理域名): BEFORE any per-device proxy policies and
	// remote proxy rule sets. Exact entries (=domain) precede suffix entries; direct wins on equal keys (Issue #11).
	directEntries := parseOverrideDomains(s.DirectOverrides)
	proxyEntries := parseOverrideDomains(s.ProxyOverrides)
	if len(directEntries) > 0 && len(proxyEntries) > 0 {
		directKeys := map[string]bool{}
		for _, e := range directEntries {
			k := e.Dom
			if e.Exact {
				k = "=" + e.Dom
			}
			directKeys[k] = true
		}
		kept := make([]overrideEntry, 0, len(proxyEntries))
		for _, e := range proxyEntries {
			k := e.Dom
			if e.Exact {
				k = "=" + e.Dom
			}
			if !directKeys[k] {
				kept = append(kept, e)
			}
		}
		proxyEntries = kept
	}
	emitOverride := func(e overrideEntry, target string) {
		kind := "DOMAIN-SUFFIX"
		if e.Exact {
			kind = "DOMAIN"
		}
		m := kind + "," + e.Dom
		out.MihomoRules = append(out.MihomoRules, m+","+target)
		action := "fake-ip"
		if target == "DIRECT" || target == "REJECT" {
			action = "real-ip"
		}
		fakeFilterRaw = append(fakeFilterRaw, m+","+action)
		out.RuleCount++
	}
	for _, e := range directEntries {
		if e.Exact {
			emitOverride(e, "DIRECT")
		}
	}
	for _, e := range proxyEntries {
		if e.Exact {
			emitOverride(e, overrideProxyTarget)
		}
	}
	for _, e := range directEntries {
		if !e.Exact {
			emitOverride(e, "DIRECT")
		}
	}
	for _, e := range proxyEntries {
		if !e.Exact {
			emitOverride(e, overrideProxyTarget)
		}
	}
	// User explicit DIRECT rules (except SRC-IP-CIDR) also precede `global` per-device full-proxy so a
	// user-added direct rule is never shadowed by a device-level blanket proxy policy (Issue #11).
	prioritizeDirectCustomRules := s.CoreMode == config.CoreModeRule
	emitCustomDirectRule := func(r config.RuleItem) bool {
		m, ok := RuleToMihomo(r)
		if !ok || strings.HasPrefix(m, "SRC-IP-CIDR,") {
			return false
		}
		if strings.HasPrefix(m, "IP-CIDR") {
			cidr := strings.TrimPrefix(strings.TrimPrefix(m, "IP-CIDR6,"), "IP-CIDR,")
			directCIDRSet[cidr] = true
			out.MihomoRules = append(out.MihomoRules, m+",DIRECT,no-resolve")
		} else {
			fakeFilterRaw = append(fakeFilterRaw, m+",real-ip")
			out.MihomoRules = append(out.MihomoRules, m+",DIRECT")
		}
		out.RuleCount++
		return true
	}
	if prioritizeDirectCustomRules {
		for _, r := range s.Rules {
			if r.Enabled && r.Target == "DIRECT" {
				emitCustomDirectRule(r)
			}
		}
	}

	// Apple Store & system update domains direct (默认开启补齐兜底策略短板): stays on DIRECT + real-ip
	// before device proxy policies and remote rule sets; user explicit direct/proxy overrides above still win.
	if s.CoreMode == config.CoreModeRule && !s.AppleDirectOff {
		for _, dom := range AppleDirectDomains() {
			out.MihomoRules = append(out.MihomoRules, "DOMAIN-SUFFIX,"+dom+",DIRECT")
			fakeFilterRaw = append(fakeFilterRaw, "DOMAIN-SUFFIX,"+dom+",real-ip")
			out.RuleCount++
		}
	}

	// Game platform domains direct (游戏平台域名直连): wins over device policies and rule providers;
	// explicit direct/proxy overrides and custom DIRECT rules above still win.
	if s.CoreMode == config.CoreModeRule && s.DirectGames {
		for _, dom := range BuiltinGamesDomains() {
			out.MihomoRules = append(out.MihomoRules, "DOMAIN-SUFFIX,"+dom+",DIRECT")
			fakeFilterRaw = append(fakeFilterRaw, "DOMAIN-SUFFIX,"+dom+",real-ip")
			out.RuleCount++
		}
	}

	proxyCIDRSet := map[string]bool{}

	// 0) Per-device policies: `direct` (exempt) & `global` (full proxy) apply immediately after intranet locks.
	// Track source CIDR mode per IP so changing mode replaces cleanly (no stale conflict between direct/proxy sets).
	proxySrcSet := map[string]bool{}
	directSrcSet := map[string]bool{}
	srcModeOf := map[string]string{}
	hasOversea := false
	var overseaCIDRs []string
	var overseaDeviceRules []string

	setSrcMode := func(cidr, mode string) {
		if srcModeOf[cidr] == "direct" && mode != "direct" {
			delete(directSrcSet, cidr)
		}
		if srcModeOf[cidr] == "oversea" {
			// oversea never entered proxy/direct sets, nothing to clean up
		} else if srcModeOf[cidr] == "proxy" && mode != "proxy" {
			delete(proxySrcSet, cidr)
		}
		srcModeOf[cidr] = mode
		if mode == "direct" {
			directSrcSet[cidr] = true
		} else if mode == "proxy" {
			proxySrcSet[cidr] = true
		}
		// `oversea` mode is tracked in srcModeOf only (for custom-rule precedence); oversea devices are
		// deliberately NOT iptables-redirected so domestic traffic keeps full FFE kernel bandwidth.
	}

	for _, dp := range s.DevicePolicies {
		if !dp.Enabled {
			continue
		}
		cidr, ok := normalizeIPv4CIDR(dp.IP)
		if !ok {
			continue
		}
		switch dp.Mode {
		case config.DeviceModeDirect:
			setSrcMode(cidr, "direct")
			out.ExemptSrcCIDRs = append(out.ExemptSrcCIDRs, cidr)
			out.MihomoRules = append(out.MihomoRules, "SRC-IP-CIDR,"+cidr+",DIRECT")
			out.RuleCount++
		case config.DeviceModeGlobal:
			tgt := dp.Target
			if !validTarget(tgt) || tgt == "DIRECT" || tgt == "REJECT" {
				tgt = "PROXY"
			}
			if whitelist {
				// Whitelist mode: do NOT blanket-proxy the device; only domains matched by proxy rules
				// enter the tunnel, everything else stays DIRECT (Issue #11).
				setSrcMode(cidr, "oversea")
				continue
			}
			setSrcMode(cidr, "proxy")
			out.MihomoRules = append(out.MihomoRules, "SRC-IP-CIDR,"+cidr+","+tgt)
			out.RuleCount++
		case config.DeviceModeOversea:
			tgt := dp.Target
			if !validTarget(tgt) || tgt == "DIRECT" || tgt == "REJECT" {
				tgt = "PROXY"
			}
			if whitelist {
				// Whitelist mode: do NOT blanket-proxy the device via SRC-IP-CIDR; let explicit proxy rules
				// (and matched Fake-IP domains) decide proxy, while everything else falls through to DIRECT.
				setSrcMode(cidr, "oversea")
				continue
			}
			hasOversea = true
			setSrcMode(cidr, "oversea")
			overseaCIDRs = append(overseaCIDRs, cidr)
			overseaDeviceRules = append(overseaDeviceRules, "SRC-IP-CIDR,"+cidr+","+tgt)
		}
	}
	sort.Strings(out.ExemptSrcCIDRs)
	out.HasOversea = hasOversea

	// 1) User custom rules in exact priority order.
	for _, r := range s.Rules {
		if !r.Enabled {
			continue
		}
		if prioritizeDirectCustomRules && r.Target == "DIRECT" {
			continue // already emitted before device policies
		}
		m, ok := RuleToMihomo(r)
		if !ok {
			continue
		}
		tgt := r.Target
		if !validTarget(tgt) {
			tgt = "DIRECT"
		}
		line := m + "," + tgt
		switch {
		case strings.HasPrefix(m, "SRC-IP-CIDR,"):
			cidr := strings.TrimPrefix(m, "SRC-IP-CIDR,")
			// Respect explicit per-device policy precedence: custom SRC-IP-CIDR rules only fill in when
			// device policy hasn't already assigned that source IP (device policies are authoritative for devices).
			if _, assigned := srcModeOf[cidr]; !assigned {
				if tgt == "DIRECT" {
					setSrcMode(cidr, "direct")
				} else if tgt != "REJECT" {
					setSrcMode(cidr, "proxy")
				}
			}
		case strings.HasPrefix(m, "IP-CIDR"):
			line += ",no-resolve"
			cidr := strings.TrimPrefix(strings.TrimPrefix(m, "IP-CIDR6,"), "IP-CIDR,")
			if tgt == "DIRECT" {
				directCIDRSet[cidr] = true
			} else if tgt != "REJECT" {
				proxyCIDRSet[cidr] = true
			}
		default:
			if tgt == "DIRECT" || tgt == "REJECT" {
				fakeFilterRaw = append(fakeFilterRaw, m+",real-ip")
			} else {
				fakeFilterRaw = append(fakeFilterRaw, m+",fake-ip")
			}
		}
		out.MihomoRules = append(out.MihomoRules, line)
		out.RuleCount++
	}

	// Built-in domestic service domain direct-protection (WeChat/QQ, Alipay/Taobao, Douyin, Baidu, Bilibili, etc.).
	// Active whenever any `oversea` device policy exists or outside mode (国内域名直连，其他代理) is active so users
	// never hit domestic-apps-over-proxy spinning just because remote rs-cn wasn't enabled or failed to download.
	// Placed AFTER user custom rules so explicit custom rules/overrides still take precedence.
	needBuiltinCN := hasOversea || (s.CoreMode == config.CoreModeRule && !whitelist && mode == "outside")
	if needBuiltinCN && s.CoreMode != config.CoreModeDirect {
		out.RuleProviders["cn-builtin-ipcidr"] = map[string]any{
			"type": "inline", "behavior": "ipcidr", "payload": BuiltinChinaIPv4CIDRs(),
		}
		for _, dom := range BuiltinChinaDirectDomains() {
			out.MihomoRules = append(out.MihomoRules, "DOMAIN-SUFFIX,"+dom+",DIRECT")
			out.RuleCount++
			fakeFilterRaw = append(fakeFilterRaw, "DOMAIN-SUFFIX,"+dom+",real-ip")
		}
	}

	// 2) Scenario-based rules.
	for _, sc := range s.SceneRules {
		if !sc.Enabled || !validTarget(sc.Target) {
			continue
		}
		for _, dom := range sc.Domains {
			m, ok := RuleToMihomo(config.RuleItem{Type: "suffix", Value: dom, Target: sc.Target})
			if !ok {
				continue
			}
			out.MihomoRules = append(out.MihomoRules, m+","+sc.Target)
			out.RuleCount++
			action := "fake-ip"
			if sc.Target == "DIRECT" || sc.Target == "REJECT" {
				action = "real-ip"
			}
			fakeFilterRaw = append(fakeFilterRaw, m+","+action)
		}
	}

	// 3) Native remote rule-providers (MRS).
	for _, rp := range s.RuleProviders {
		if !rp.Enabled {
			continue
		}
		u := rp.URL
		if rp.DownloadVia == "DIRECT" {
			u = directMirrorURL(u)
		}
		prov := map[string]any{
			"type": "http", "behavior": rp.Behavior, "format": "mrs", "url": u,
			"path": "./rule-providers/" + rp.ID + ".mrs", "interval": 86400, "proxy": rp.DownloadVia,
		}
		out.RuleProviders[rp.ID] = prov
		tgt := rp.Target
		line := "RULE-SET," + rp.ID + "," + tgt
		if rp.Behavior == "ipcidr" {
			line += ",no-resolve"
		}
		out.MihomoRules = append(out.MihomoRules, line)
		out.RuleCount++
		if rp.Behavior == "domain" {
			action := "fake-ip"
			if tgt == "DIRECT" || tgt == "REJECT" {
				action = "real-ip"
			}
			fakeFilterRaw = append(fakeFilterRaw, "RULE-SET,"+rp.ID+","+action)
		}
	}

	// 3a) Community proxy lists for whitelist mode: built-in offline list (inline) + custom remote sources.
	if whitelist && s.CoreMode == config.CoreModeRule && ruleProxyTarget != "DIRECT" {
		if !s.CommunityBuiltinOff {
			out.RuleProviders["cs-builtin"] = map[string]any{
				"type": "inline", "behavior": "domain", "payload": BuiltinCommunityPayload(),
			}
			out.MihomoRules = append(out.MihomoRules, "RULE-SET,cs-builtin,"+ruleProxyTarget)
			fakeFilterRaw = append(fakeFilterRaw, "RULE-SET,cs-builtin,fake-ip")
			out.RuleCount++
		}
		for _, cs := range s.CommunitySources {
			if !cs.Enabled {
				continue
			}
			u := cs.URL
			if cs.DownloadVia == "DIRECT" {
				u = directMirrorURL(u)
			}
			fmtName := config.InferRuleListFormat(cs.URL, cs.Format)
			beh := "domain"
			if cs.Behavior == "classical" {
				beh = "classical"
			}
			ext := ".txt"
			if fmtName == "mrs" {
				ext = ".mrs"
			} else if fmtName == "yaml" {
				ext = ".yaml"
			}
			out.RuleProviders[cs.ID] = map[string]any{
				"type": "http", "behavior": beh, "format": fmtName, "url": u,
				"path": "./rule-providers/" + cs.ID + ext, "interval": 86400, "proxy": cs.DownloadVia,
			}
			out.MihomoRules = append(out.MihomoRules, "RULE-SET,"+cs.ID+","+ruleProxyTarget)
			if beh == "domain" {
				fakeFilterRaw = append(fakeFilterRaw, "RULE-SET,"+cs.ID+",fake-ip")
			}
			out.RuleCount++
		}
	}

	// Telegram mini-apps / official DC IP ranges proxy (默认开启补齐白名单域名规则盲区):
	// Telegram mini-apps & voice/data sockets connect directly to official Telegram IP ranges without a domain,
	// which otherwise fall through MATCH,DIRECT (or fake-ip-filter real-ip) and time out (Issue #11).
	// Emitted after user direct/proxy overrides so user's node IP direct overrides always win.
	if s.CoreMode == config.CoreModeRule && !s.TelegramProxyOff && ruleProxyTarget != "" && ruleProxyTarget != "DIRECT" {
		tgPayload := make([]string, 0, len(TelegramProxyDomains()))
		for _, dom := range TelegramProxyDomains() {
			tgPayload = append(tgPayload, "+."+dom)
		}
		out.RuleProviders["tg-builtin-domain"] = map[string]any{
			"type": "inline", "behavior": "domain", "payload": tgPayload,
		}
		out.MihomoRules = append(out.MihomoRules, "RULE-SET,tg-builtin-domain,"+ruleProxyTarget)
		fakeFilterRaw = append(fakeFilterRaw, "RULE-SET,tg-builtin-domain,fake-ip")
		out.RuleCount += len(tgPayload)
		for _, cidr := range TelegramCIDRs() {
			out.MihomoRules = append(out.MihomoRules, "IP-CIDR,"+cidr+","+ruleProxyTarget+",no-resolve")
			proxyCIDRSet[cidr] = true
			out.RuleCount++
		}
	}

	// 3b) Per-device `oversea` policies: first protect pure-IP connections to China mainland IP ranges
	// (critical for WeChat/long-connection sockets without SNI), then route remaining traffic to group.
	if hasOversea && s.CoreMode != config.CoreModeDirect {
		for _, cidr := range overseaCIDRs {
			out.MihomoRules = append(out.MihomoRules, "AND,((SRC-IP-CIDR,"+cidr+"),(RULE-SET,cn-builtin-ipcidr)),DIRECT")
			out.RuleCount++
		}
	}
	for _, line := range overseaDeviceRules {
		out.MihomoRules = append(out.MihomoRules, line)
		out.RuleCount++
	}

	dt := rawDT
	if dt == "" || !validTarget(dt) {
		dt = "DIRECT"
	}
	switch mode {
	case "whitelist":
		// Whitelist mode: unlisted domains are real-ip DIRECT by design; matched proxy rules use RuleProxyTarget.
		dt = "DIRECT"
	case "outside":
		// Outside mode: domestic direct, everything else uses the selected proxy group.
		if dt == "DIRECT" || dt == "REJECT" {
			dt = ruleProxyTarget
			if dt == "" || !validTarget(dt) {
				dt = "DIRECT"
			}
		}
	}
	out.MihomoRules = append(out.MihomoRules, "MATCH,"+dt)

	// Finalize Fake-IP tail and iptables lists based on CoreMode.
	dtTailDirect := dt == "DIRECT" || dt == "REJECT"
	switch s.CoreMode {
	case config.CoreModeDirect:
		fakeFilterRaw = []string{"MATCH,real-ip"}
	case config.CoreModeGlobal:
		globalFilter := []string{}
		for _, d := range builtinCaptiveDomains {
			globalFilter = append(globalFilter, "DOMAIN,"+d+",real-ip")
		}
		for _, d := range builtinIntranetSuffixes {
			globalFilter = append(globalFilter, "DOMAIN-SUFFIX,"+d+",real-ip")
		}
		globalFilter = append(globalFilter, customFakeFilter...)
		globalFilter = append(globalFilter, "MATCH,fake-ip")
		fakeFilterRaw = globalFilter
	default:
		// Per-device `oversea` (海外代理·国内直连) relies on DNS Fake-IP to route overseas traffic into
		// mihomo (Issue #7, v1.4.11 removed blanket TCP REDIRECT for FFE offload). With `DefaultTarget=DIRECT`
		// the default tail would be `MATCH,real-ip`, leaking overseas domains not in rs-gfw to direct real IPs
		// (blocked -> ERR_CONNECTION_RESET). When any `oversea` policy exists, all non-real-ip (domestic/custom)
		// domains receive Fake-IP and enter mihomo, where overseaCIDR rules and direct rules decide the exit.
		if (dtTailDirect || whitelist) && !(hasOversea && s.CoreMode == config.CoreModeRule && !whitelist) {
			fakeFilterRaw = append(fakeFilterRaw, "MATCH,real-ip")
		} else {
			fakeFilterRaw = append(fakeFilterRaw, "MATCH,fake-ip")
		}
	}

	// Deduplicate FakeIPFilter while preserving first-seen priority.
	seenFF := map[string]bool{}
	var cleanFF []string
	for _, item := range fakeFilterRaw {
		if item == "" || seenFF[item] {
			continue
		}
		seenFF[item] = true
		cleanFF = append(cleanFF, item)
	}
	out.FakeIPFilter = cleanFF

	if s.CoreMode == config.CoreModeDirect {
		return out
	}
	if !s.TelegramProxyOff {
		out.QuicExemptIPCIDRs = append([]string(nil), TelegramCIDRs()...)
	}

	for c := range directCIDRSet {
		delete(proxyCIDRSet, c)
		out.DirectIPCIDRs = append(out.DirectIPCIDRs, c)
	}
	for c := range proxyCIDRSet {
		out.ProxyIPCIDRs = append(out.ProxyIPCIDRs, c)
	}
	for c := range directSrcSet {
		delete(proxySrcSet, c)
		out.DirectSrcCIDRs = append(out.DirectSrcCIDRs, c)
	}
	for c := range proxySrcSet {
		out.ProxySrcCIDRs = append(out.ProxySrcCIDRs, c)
	}
	out.OverseaSrcCIDRs = append(out.OverseaSrcCIDRs, overseaCIDRs...)
	sort.Strings(out.DirectIPCIDRs)
	sort.Strings(out.ProxyIPCIDRs)
	sort.Strings(out.DirectSrcCIDRs)
	sort.Strings(out.ProxySrcCIDRs)
	sort.Strings(out.OverseaSrcCIDRs)
	return out
}

// DiagnoseResult holds structured diagnosis output for a domain or IP.
type DiagnoseResult struct {
	RuleText string
	Target   string
	FakeIP   bool
	Matched  bool // true if matched a concrete local rule/intranet/mode; false if fell through to MRS/MATCH
}

// Diagnose simulates rule evaluation for a given host/IP against core mode, intranet locks, custom rules, and scenes.
func Diagnose(s config.Settings, input string) (ruleText string, target string, fakeIP bool) {
	r := DiagnoseDetailed(s, input)
	return r.RuleText, r.Target, r.FakeIP
}

// DiagnoseDetailed returns whether the match was definitive locally or fell through to remote MRS / MATCH.
func DiagnoseDetailed(s config.Settings, input string) DiagnoseResult {
	v := strings.ToLower(strings.TrimSpace(input))
	isIP := net.ParseIP(v) != nil
	for _, d := range builtinIntranetSuffixes {
		if !isIP && (v == d || strings.HasSuffix(v, "."+d)) {
			return DiagnoseResult{"DOMAIN-SUFFIX," + d + " (内网/保留域名直连)", "DIRECT", false, true}
		}
	}
	if isIP {
		if addr, err := netip.ParseAddr(v); err == nil {
			for _, p := range PrivateIPv4Prefixes() {
				if p.Contains(addr) {
					return DiagnoseResult{"IP-CIDR," + p.String() + " (私网保护直连)", "DIRECT", false, true}
				}
			}
		}
	}
	mode, whitelist, rawDT := effectiveRulePolicy(s)
	ruleProxyTarget := s.ResolveProxyTarget(s.RuleProxyTarget)
	if ruleProxyTarget == "" {
		ruleProxyTarget = s.ResolveProxyTarget(rawDT)
	}
	if ruleProxyTarget == "" {
		ruleProxyTarget = "DIRECT"
	}
	overrideProxyTarget := ruleProxyTarget
	if !whitelist && rawDT != "" && rawDT != "DIRECT" && rawDT != "REJECT" {
		overrideProxyTarget = rawDT
	}
	if !isIP {
		directEntries := parseOverrideDomains(s.DirectOverrides)
		proxyEntries := parseOverrideDomains(s.ProxyOverrides)
		overrideRule := func(e overrideEntry, label, tgt string) DiagnoseResult {
			kind := "DOMAIN-SUFFIX"
			if e.Exact {
				kind = "DOMAIN"
			}
			return DiagnoseResult{kind + "," + e.Dom + " (" + label + ")", tgt, tgt != "DIRECT" && tgt != "REJECT", true}
		}
		// Same precedence as Compile: exact direct -> exact proxy -> suffix direct -> suffix proxy.
		if e, ok := matchExactOverride(directEntries, v); ok {
			return overrideRule(e, "优先直连例外", "DIRECT")
		}
		if e, ok := matchExactOverride(proxyEntries, v); ok {
			return overrideRule(e, "额外代理域名", overrideProxyTarget)
		}
		if e, ok := matchSuffixOverride(directEntries, v); ok {
			return overrideRule(e, "优先直连例外", "DIRECT")
		}
		if e, ok := matchSuffixOverride(proxyEntries, v); ok {
			return overrideRule(e, "额外代理域名", overrideProxyTarget)
		}
		for _, entry := range s.FakeIPFilter {
			if matchFakeIPFilterEntry(entry, v) {
				return DiagnoseResult{"Fake-IP 跳过清单: " + entry + " (返回真实 IP)", "DIRECT", false, true}
			}
		}
	}
	if s.CoreMode == config.CoreModeDirect {
		return DiagnoseResult{"代理总开关已关闭（直连模式）", "DIRECT", false, true}
	}
	if s.CoreMode == config.CoreModeGlobal {
		return DiagnoseResult{"全局代理模式（非内网全部走隧道）", "PROXY", !isIP, true}
	}
	if s.CoreMode == config.CoreModeRule {
		if !s.AppleDirectOff && !isIP {
			for _, dom := range AppleDirectDomains() {
				if v == dom || strings.HasSuffix(v, "."+dom) {
					return DiagnoseResult{"DOMAIN-SUFFIX," + dom + " (Apple 商店/更新直连保护)", "DIRECT", false, true}
				}
			}
		}
		if !s.TelegramProxyOff {
			if isIP {
				for _, cidr := range TelegramCIDRs() {
					_, ipnet, err := net.ParseCIDR(cidr)
					if err == nil && ipnet.Contains(net.ParseIP(v)) {
						return DiagnoseResult{"IP-CIDR," + cidr + " (Telegram 官方网段代理)", ruleProxyTarget, true, true}
					}
				}
			} else {
				for _, dom := range TelegramProxyDomains() {
					if v == dom || strings.HasSuffix(v, "."+dom) {
						return DiagnoseResult{"DOMAIN-SUFFIX," + dom + " (Telegram 代理保护)", ruleProxyTarget, ruleProxyTarget != "DIRECT" && ruleProxyTarget != "REJECT", true}
					}
				}
			}
		}
	}
	if !isIP && s.DirectGames {
		for _, dom := range BuiltinGamesDomains() {
			if v == dom || strings.HasSuffix(v, "."+dom) {
				return DiagnoseResult{"DOMAIN-SUFFIX," + dom + " (游戏平台域名直连)", "DIRECT", false, true}
			}
		}
	}
	for _, r := range s.Rules {
		if !r.Enabled {
			continue
		}
		m, ok := RuleToMihomo(r)
		if !ok {
			continue
		}
		parts := strings.SplitN(m, ",", 2)
		rt, payload := parts[0], parts[1]
		switch rt {
		case "DOMAIN-SUFFIX":
			if !isIP && (v == payload || strings.HasSuffix(v, "."+payload)) {
				return DiagnoseResult{m + " (自定义规则)", r.Target, r.Target != "DIRECT" && r.Target != "REJECT", true}
			}
		case "DOMAIN":
			if !isIP && v == payload {
				return DiagnoseResult{m + " (自定义规则)", r.Target, r.Target != "DIRECT" && r.Target != "REJECT", true}
			}
		case "DOMAIN-KEYWORD":
			if !isIP && strings.Contains(v, payload) {
				return DiagnoseResult{m + " (自定义规则)", r.Target, r.Target != "DIRECT" && r.Target != "REJECT", true}
			}
		case "DOMAIN-WILDCARD":
			if !isIP && matchSimpleWildcard(payload, v) {
				return DiagnoseResult{m + " (自定义规则)", r.Target, r.Target != "DIRECT" && r.Target != "REJECT", true}
			}
		case "IP-CIDR", "IP-CIDR6":
			if isIP {
				if _, ipnet, err := net.ParseCIDR(payload); err == nil && ipnet.Contains(net.ParseIP(v)) {
					return DiagnoseResult{m + " (自定义规则)", r.Target, false, true}
				}
			}
		}
	}
	for _, sc := range s.SceneRules {
		if !sc.Enabled {
			continue
		}
		for _, dom := range sc.Domains {
			d := strings.ToLower(strings.TrimSpace(dom))
			if !isIP && d != "" && (v == d || strings.HasSuffix(v, "."+d)) {
				return DiagnoseResult{"场景分流: " + sc.Name + " (" + d + ")", sc.Target, sc.Target != "DIRECT" && sc.Target != "REJECT", true}
			}
		}
	}
	if mode == "whitelist" {
		if !isIP && !s.CommunityBuiltinOff {
			for _, dom := range BuiltinCommunityProxyDomains() {
				if v == dom || strings.HasSuffix(v, "."+dom) {
					return DiagnoseResult{"DOMAIN-SUFFIX," + dom + " (内置社区代理列表)", ruleProxyTarget, ruleProxyTarget != "DIRECT" && ruleProxyTarget != "REJECT", true}
				}
			}
		}
		return DiagnoseResult{"白名单模式未命中代理规则（直连）", "DIRECT", false, false}
	}
	if mode == "outside" {
		if !isIP {
			for _, dom := range BuiltinChinaDirectDomains() {
				if v == dom || strings.HasSuffix(v, "."+dom) {
					return DiagnoseResult{"DOMAIN-SUFFIX," + dom + " (国内域名直连保护)", "DIRECT", false, true}
				}
			}
		}
		dt := rawDT
		if dt == "" || dt == "DIRECT" || dt == "REJECT" {
			dt = ruleProxyTarget
		}
		return DiagnoseResult{"MATCH (国内域名直连，其他代理)", dt, dt != "DIRECT" && dt != "REJECT", false}
	}
	dt := rawDT
	if dt == "" {
		dt = "DIRECT"
	}
	return DiagnoseResult{"MATCH (兜底策略)", dt, dt != "DIRECT" && dt != "REJECT", false}
}

func matchSimpleWildcard(pat, s string) bool {
	reStr := regexp.QuoteMeta(pat)
	reStr = strings.ReplaceAll(reStr, `\*`, ".*")
	reStr = strings.ReplaceAll(reStr, `\?`, ".")
	m, err := regexp.MatchString("^"+reStr+"$", s)
	return err == nil && m
}
