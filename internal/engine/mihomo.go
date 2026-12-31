package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/nodes"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/rules"
	"gopkg.in/yaml.v3"
)

const GroupSpeedBench = "BENCH-SPEED"
const DefaultSubFetchPort = 17892

// BuildOptions carries optional context when generating mihomo config.yaml.
type BuildOptions struct {
	ExtraProxies   map[string]nodes.Proxy // materialized pool nodes referenced by groups
	ReadyFileSubs  map[string]bool        // subscription IDs whose converted YAML exists on tmpfs
	HostDNSPort    int                    // optional RPKG_DNS_PORT to guard against loops
	LANIP          string                 // RPKG_LAN_IP for optional LAN explicit mixed listener
	SubFetchPort   int                    // loopback-only mixed listener dedicated to subscription fetching
	SubUpdateGroup string                 // target group selected inside SUB-UPDATE
}

// ValidateUpstreamDNS verifies that host-injected RPKG_UPSTREAM_DNS is a safe loopback address
// whose port is valid and does not loop back to our own dnsPort or hostDNSPort.
func ValidateUpstreamDNS(raw string, selfDNSPort, hostDNSPort int) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	scheme := "udp"
	hostPort := raw
	if idx := strings.Index(raw, "://"); idx > 0 {
		scheme = strings.ToLower(raw[:idx])
		hostPort = raw[idx+3:]
		if slash := strings.Index(hostPort, "/"); slash >= 0 {
			hostPort = hostPort[:slash]
		}
	}
	if scheme != "udp" && scheme != "tcp" {
		return "", false
	}
	host, portStr, err := net.SplitHostPort(hostPort)
	if err != nil {
		return "", false
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 || port > 65535 {
		return "", false
	}
	if port == selfDNSPort || (hostDNSPort > 0 && port == hostDNSPort) {
		return "", false
	}
	return fmt.Sprintf("%s://%s", scheme, net.JoinHostPort(ip.String(), strconv.Itoa(port))), true
}

// BuildMihomoConfig renders a complete mihomo YAML config using native:
//   - file-based proxy-providers (converted by companion from Clash YAML / Base64 / share links)
//   - proxy-groups (select / url-test / fallback / load-balance) with optional regex filter/exclude-filter
//   - loopback-only DNS (127.0.0.1:dnsPort) and loopback-only internal mixed listener (127.0.0.1:httpPort)
//   - sniffer (TLS SNI / HTTP Host)
//   - prioritized rules + mode-aware Fake-IP filter.
func BuildMihomoConfig(s config.Settings, manualProxies []nodes.Proxy, upstreamDNS string, httpPort, redirPort, dnsPort, ctlPort int, secret string, extraProxies ...map[string]nodes.Proxy) ([]byte, rules.CompileOutput, error) {
	opts := BuildOptions{}
	if len(extraProxies) > 0 && extraProxies[0] != nil {
		opts.ExtraProxies = extraProxies[0]
	}
	return BuildMihomoConfigWithOptions(s, manualProxies, upstreamDNS, httpPort, redirPort, dnsPort, ctlPort, secret, opts)
}

func BuildMihomoConfigWithOptions(s config.Settings, manualProxies []nodes.Proxy, upstreamDNS string, httpPort, redirPort, dnsPort, ctlPort int, secret string, opts BuildOptions) ([]byte, rules.CompileOutput, error) {
	comp := rules.Compile(s)
	poolExtra := opts.ExtraProxies
	if poolExtra == nil {
		poolExtra = map[string]nodes.Proxy{}
	}

	// Build file-based proxy-providers for enabled subscriptions whose converted YAML is ready on tmpfs.
	// Companion handles universal downloading & parsing (Clash YAML / Base64 / share links), so mihomo
	// never overwrites converted files or fails on non-YAML subscription formats.
	providers := map[string]any{}
	var activeProviderIDs []string
	for _, p := range s.SubProviders {
		if !p.Enabled || strings.TrimSpace(p.URL) == "" {
			continue
		}
		if opts.ReadyFileSubs != nil && !opts.ReadyFileSubs[p.ID] {
			continue
		}
		providers[p.ID] = map[string]any{
			"type": "file",
			"path": "./providers/" + p.ID + ".yaml",
			// Disable independent provider-wide periodic health checks: url-test groups already test their own
			// resolved members (with lazy=true), and standalone provider checks on 100+ nodes multiply memory spikes.
			"health-check": map[string]any{
				"enable": false,
				"lazy":   true,
			},
		}
		activeProviderIDs = append(activeProviderIDs, p.ID)
	}
	sort.Strings(activeProviderIDs)

	manualNames := make([]string, 0, len(manualProxies))
	for _, p := range manualProxies {
		manualNames = append(manualNames, fmt.Sprint(p["name"]))
	}
	sort.Strings(manualNames)

	finalTopMap := map[string]nodes.Proxy{}
	for _, p := range manualProxies {
		finalTopMap[fmt.Sprint(p["name"])] = p
	}
	for name, p := range poolExtra {
		finalTopMap[name] = p
	}
	finalTopProxies := make([]nodes.Proxy, 0, len(finalTopMap))
	for _, p := range finalTopMap {
		finalTopProxies = append(finalTopProxies, p)
	}
	sort.Slice(finalTopProxies, func(i, j int) bool {
		return fmt.Sprint(finalTopProxies[i]["name"]) < fmt.Sprint(finalTopProxies[j]["name"])
	})

	allGroupNames := map[string]bool{"DIRECT": true, "REJECT": true}
	for _, gs := range s.Groups {
		allGroupNames[gs.Name] = true
	}
	providerSet := map[string]bool{}
	for _, id := range activeProviderIDs {
		providerSet[id] = true
	}

	proxyGroups := make([]map[string]any, 0, len(s.Groups)+2)
	for _, gs := range s.Groups {
		var members []string
		for _, m := range gs.Proxies {
			m = strings.TrimSpace(m)
			if m == "" || m == gs.Name {
				continue
			}
			if m == "DIRECT" || m == "REJECT" || allGroupNames[m] || finalTopMap[m] != nil {
				members = appendUniqueStr(members, m)
			}
		}
		if len(gs.Proxies) == 0 && (gs.Name == "PROXY" || gs.Name == "AUTO-DELAY") {
			for _, mn := range manualNames {
				members = appendUniqueStr(members, mn)
			}
		}

		var useList []string
		for _, u := range gs.Use {
			if u == "all-providers" {
				useList = appendUniqueStr(useList, activeProviderIDs...)
			} else if providerSet[u] {
				useList = appendUniqueStr(useList, u)
			}
		}

		item := map[string]any{
			"name": gs.Name,
			"type": gs.Type,
		}
		if len(members) > 0 {
			item["proxies"] = members
		}
		if len(useList) > 0 {
			item["use"] = useList
		}
		if gs.Filter != "" {
			item["filter"] = gs.Filter
		}
		if gs.ExcludeFilter != "" {
			item["exclude-filter"] = gs.ExcludeFilter
		}

		// Ensure no group is left completely empty (mihomo rejects groups with neither proxies nor use).
		if gs.Name == "AUTO-DELAY" && len(useList) == 0 {
			if len(members) > 0 {
				item["proxies"] = members
			} else if len(manualNames) > 0 {
				item["proxies"] = append([]string(nil), manualNames...)
			} else {
				item["proxies"] = []string{"DIRECT"}
			}
		} else if len(members) == 0 && len(useList) == 0 {
			if gs.Type == config.GroupTypeSelect {
				item["proxies"] = []string{"DIRECT"}
			} else {
				var autoPool []string
				for n := range finalTopMap {
					if n != "DIRECT" && n != "REJECT" {
						autoPool = append(autoPool, n)
					}
				}
				sort.Strings(autoPool)
				for _, mn := range manualNames {
					autoPool = appendUniqueStr(autoPool, mn)
				}
				if len(autoPool) == 0 {
					autoPool = []string{"DIRECT"}
				}
				item["proxies"] = autoPool
			}
		}

		switch gs.Type {
		case config.GroupTypeURLTest, config.GroupTypeFallback, config.GroupTypeLoadBal:
			u := gs.URL
			if u == "" {
				u = s.DelayTestURL
			}
			item["url"] = u
			// Lazy=true prevents startup/idle periodic background storms across 100+ subscription nodes;
			// tests run only when traffic actually uses the group or user clicks "测延迟".
			item["lazy"] = true
			interval := gs.Interval
			if interval < 300 {
				interval = 300
			}
			item["interval"] = interval
			item["timeout"] = 5000
			if gs.Type == config.GroupTypeURLTest {
				tol := gs.Tolerance
				if tol == 0 {
					tol = 80 // anti-flapping default: avoid switching exit IP on tiny 5ms noise
				}
				item["tolerance"] = tol
			}
			if gs.Type == config.GroupTypeLoadBal {
				item["strategy"] = "consistent-hashing"
			}
		}
		proxyGroups = append(proxyGroups, item)
	}

	// Explicit GLOBAL group so switching to `mode: global` routes through PROXY (instead of mihomo default DIRECT).
	globalMembers := []string{"PROXY"}
	for _, gs := range s.Groups {
		if gs.Name != "PROXY" {
			globalMembers = appendUniqueStr(globalMembers, gs.Name)
		}
	}
	globalMembers = appendUniqueStr(globalMembers, "DIRECT")
	proxyGroups = append(proxyGroups, map[string]any{
		"name":    "GLOBAL",
		"type":    "select",
		"proxies": globalMembers,
	})

	// Dedicated subscription-update selector (used by the loopback sub-fetch listener's `proxy` field).
	subTarget := strings.TrimSpace(opts.SubUpdateGroup)
	if subTarget == "" {
		subTarget = "PROXY"
	}
	subCandidates := []string{"DIRECT", "PROXY"}
	for _, gs := range s.Groups {
		if gs.Name != "PROXY" && gs.Name != "SUB-UPDATE" {
			subCandidates = appendUniqueStr(subCandidates, gs.Name)
		}
	}
	subCandidates = appendUniqueStr(subCandidates, "DIRECT")
	subProxies := subCandidates
	if subTarget != "DIRECT" {
		subProxies = append([]string{subTarget}, subCandidates...)
		subProxies = appendUniqueStr(nil, subProxies...)
	}
	proxyGroups = append(proxyGroups, map[string]any{
		"name":    "SUB-UPDATE",
		"type":    "select",
		"proxies": subProxies,
	})

	// Isolated benchmark group (used exclusively by companion loopback mixed-port traffic).
	// When pool nodes are materialized at top-level (finalTopMap), reference them directly so the core
	// never instantiates duplicate provider-only adapters just for benchmarking; otherwise fall back
	// to manual names / provider `use`.
	benchMembers := append([]string(nil), manualNames...)
	if len(poolExtra) > 0 {
		benchMembers = nil
		for n := range poolExtra {
			if n != "DIRECT" && n != "REJECT" && finalTopMap[n] != nil {
				benchMembers = appendUniqueStr(benchMembers, n)
			}
		}
		sort.Strings(benchMembers)
	}
	if len(benchMembers) == 0 {
		benchMembers = []string{"DIRECT"}
	}
	benchItem := map[string]any{"name": GroupSpeedBench, "type": "select", "proxies": benchMembers}
	if len(activeProviderIDs) > 0 && len(poolExtra) == 0 {
		benchItem["use"] = activeProviderIDs
	}
	proxyGroups = append(proxyGroups, benchItem)

	// Validate host-injected RPKG_UPSTREAM_DNS before wiring into DNS upstreams to guarantee loop-freedom.
	proxyServerNS := []string{"https://223.5.5.5/dns-query", "https://1.12.12.12/dns-query"}
	dnsUpstream := []string{}
	if validUp, ok := ValidateUpstreamDNS(upstreamDNS, dnsPort, opts.HostDNSPort); ok {
		proxyServerNS = append([]string{validUp}, proxyServerNS...)
		dnsUpstream = append(dnsUpstream, validUp)
	}
	dnsUpstream = append(dnsUpstream, "https://223.5.5.5/dns-query", "https://1.12.12.12/dns-query")

	// Listen strictly on 127.0.0.1 for DNS (per RPKG v1 network.dns_port spec) and internal mixed-port.
	// Transparent redir-port remains accessible to br0 (WAN blocked by ZTEPLUS_PLUG_MIHOMO_GUARD).
	dns := map[string]any{
		"enable":                  true,
		"listen":                  fmt.Sprintf("127.0.0.1:%d", dnsPort),
		"ipv6":                    s.IPv6Enabled,
		"enhanced-mode":           "fake-ip",
		"fake-ip-range":           "198.18.128.1/17",
		"fake-ip-filter-mode":     "rule",
		"fake-ip-filter":          comp.FakeIPFilter,
		"default-nameserver":      []string{"223.5.5.5", "119.29.29.29"},
		"nameserver":              dnsUpstream,
		"proxy-server-nameserver": proxyServerNS,
		"use-hosts":               true,
		"hosts":                   map[string]any{"localhost": "127.0.0.1"},
	}

	listeners := []map[string]any{
		{
			"name":   "internal-mixed",
			"type":   "mixed",
			"port":   httpPort,
			"listen": "127.0.0.1",
			"udp":    false,
		},
	}
	// Loopback-only listener dedicated to subscription fetching: `proxy: SUB-UPDATE` bypasses rule & GLOBAL
	// mode matching so pulling subscriptions never drags LAN traffic into proxy or crashes the core.
	subPort := opts.SubFetchPort
	if subPort <= 0 {
		subPort = DefaultSubFetchPort
	}
	if subPort != httpPort && subPort != redirPort {
		listeners = append(listeners, map[string]any{
			"name":   "sub-fetch-mixed",
			"type":   "mixed",
			"port":   subPort,
			"listen": "127.0.0.1",
			"udp":    false,
			"proxy":  "SUB-UPDATE",
		})
	}
	if s.LANProxyEnabled {
		bindIP := net.ParseIP(strings.TrimSpace(opts.LANIP))
		// Hard safety: only ever bind to a private LAN IPv4 — never 0.0.0.0 / public addresses.
		if bindIP != nil && bindIP.To4() != nil && bindIP.IsPrivate() {
			lanListener := map[string]any{
				"name":   "lan-shared-mixed",
				"type":   "mixed",
				"port":   s.LANProxyPort,
				"listen": bindIP.String(),
				"udp":    false,
			}
			if s.LANProxyUser != "" && s.LANProxyPass != "" {
				lanListener["users"] = []map[string]any{
					{"username": s.LANProxyUser, "password": s.LANProxyPass},
				}
			}
			listeners = append(listeners, lanListener)
		}
	}

	// Keep TCPConcurrent and UnifiedDelay enabled by default for faster dialing & consistent latency comparison.
	cfg := map[string]any{
		"redir-port":                redirPort,
		"allow-lan":                 true,
		"bind-address":              "*",
		"listeners":                 listeners,
		"mode":                      s.CoreMode,
		"log-level":                 "info",
		"ipv6":                      s.IPv6Enabled,
		"tcp-concurrent":            s.TCPConcurrent,
		"unified-delay":             s.UnifiedDelay,
		"keep-alive-idle":           30,
		"keep-alive-interval":       15,
		"external-controller":       fmt.Sprintf("127.0.0.1:%d", ctlPort),
		"secret":                    secret,
		"profile": map[string]any{
			"store-selected": true,
			"store-fake-ip":  true,
		},
		"dns":          dns,
		"proxy-groups": proxyGroups,
		"rules":        append([]string{"SRC-IP-CIDR,127.0.0.1/32," + GroupSpeedBench + ",no-resolve"}, comp.MihomoRules...),
	}
	if len(finalTopProxies) > 0 {
		// mihomo v1.19.36+ removed top-level global-client-fingerprint; inject per-proxy default when unset.
		normalizedProxies := make([]nodes.Proxy, 0, len(finalTopProxies))
		for _, p := range finalTopProxies {
			cp := make(nodes.Proxy, len(p)+1)
			for k, v := range p {
				cp[k] = v
			}
			if fp, ok := cp["client-fingerprint"]; !ok || strings.TrimSpace(fmt.Sprint(fp)) == "" {
				cp["client-fingerprint"] = "chrome"
			}
			normalizedProxies = append(normalizedProxies, cp)
		}
		cfg["proxies"] = normalizedProxies
	}
	if len(providers) > 0 {
		cfg["proxy-providers"] = providers
	}
	if len(comp.RuleProviders) > 0 {
		cfg["rule-providers"] = comp.RuleProviders
	}

	// Enable TLS/HTTP Sniffer for domain-based rules. Only enable `parse-pure-ip` when per-device proxy rules
	// exist (redirected raw IPs need SNI recovery); otherwise restrict to standard web ports to save CPU.
	hasDeviceProxy := false
	for _, dp := range s.DevicePolicies {
		if dp.Enabled && (dp.Mode == config.DeviceModeGlobal || dp.Mode == config.DeviceModeOversea) {
			hasDeviceProxy = true
			break
		}
	}
	if s.SnifferEnabled || hasDeviceProxy {
		var tlsPorts, httpPorts, quicPorts []int
		if hasDeviceProxy {
			// Proxy-scoped sniffing runs on connections entering redir-port, keep standard ports broad enough.
			tlsPorts = []int{443, 8443}
			httpPorts = []int{80, 8080}
			quicPorts = []int{443, 8443}
		} else {
			tlsPorts = []int{443, 8443}
			httpPorts = []int{80, 8080}
			quicPorts = []int{443}
		}
		cfg["sniffer"] = map[string]any{
			"enable":               true,
			"force-dns-mapping":    true,
			"parse-pure-ip":        hasDeviceProxy,
			"override-destination": true,
			"sniff": map[string]any{
				"HTTP": map[string]any{"ports": httpPorts, "override-destination": true},
				"TLS":  map[string]any{"ports": tlsPorts},
				"QUIC": map[string]any{"ports": quicPorts},
			},
		}
	}

	b, err := yaml.Marshal(cfg)
	return b, comp, err
}

func appendUniqueStr(base []string, vals ...string) []string {
	seen := map[string]bool{}
	for _, b := range base {
		seen[b] = true
	}
	for _, v := range vals {
		if v != "" && !seen[v] {
			seen[v] = true
			base = append(base, v)
		}
	}
	return base
}

// Client talks to mihomo's external-controller REST API on loopback.
type Client struct {
	Addr   string
	Secret string
	HTTP   *http.Client
}

func NewClient(port int, secret string) *Client {
	tr := &http.Transport{Proxy: nil, MaxIdleConns: 24, MaxIdleConnsPerHost: 24, IdleConnTimeout: 30 * time.Second}
	// 90s client timeout covers large bounded-group probes (which run up to 6 concurrent per-node tests internally).
	// Per-node context timeouts inside companion still enforce tight per-node deadlines.
	return &Client{
		Addr:   fmt.Sprintf("127.0.0.1:%d", port),
		Secret: secret,
		HTTP:   &http.Client{Transport: tr, Timeout: 90 * time.Second},
	}
}

func (c *Client) do(ctx context.Context, method, path string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+c.Addr+path, rd)
	if err != nil {
		return nil, err
	}
	if c.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.Secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("mihomo API %s %s -> %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return b, nil
}

func (c *Client) Ping(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodGet, "/version", nil)
	return err
}

func (c *Client) ReloadConfig(ctx context.Context, yamlBytes []byte, force bool) error {
	_, err := c.do(ctx, http.MethodPut, "/configs?force="+strconv.FormatBool(force), map[string]any{"payload": string(yamlBytes)})
	return err
}

func (c *Client) PatchConfig(ctx context.Context, fields map[string]any) error {
	_, err := c.do(ctx, http.MethodPatch, "/configs", fields)
	return err
}

func (c *Client) SelectProxy(ctx context.Context, group, target string) error {
	_, err := c.do(ctx, http.MethodPut, "/proxies/"+url.PathEscape(group), map[string]any{"name": target})
	return err
}

func (c *Client) GetGroupNow(ctx context.Context, group string) (string, error) {
	b, err := c.do(ctx, http.MethodGet, "/proxies/"+url.PathEscape(group), nil)
	if err != nil {
		return "", err
	}
	var m struct {
		Now string `json:"now"`
	}
	_ = json.Unmarshal(b, &m)
	return m.Now, nil
}

func (c *Client) ProxiesRaw(ctx context.Context) (json.RawMessage, error) {
	b, err := c.do(ctx, http.MethodGet, "/proxies", nil)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

func (c *Client) ProxyDelay(ctx context.Context, name, testURL string, timeoutMs int) (int, error) {
	q := url.Values{"timeout": {strconv.Itoa(timeoutMs)}, "url": {testURL}}
	b, err := c.do(ctx, http.MethodGet, "/proxies/"+url.PathEscape(name)+"/delay?"+q.Encode(), nil)
	if err != nil {
		return 0, err
	}
	var m struct {
		Delay int `json:"delay"`
	}
	_ = json.Unmarshal(b, &m)
	return m.Delay, nil
}

func (c *Client) GroupDelay(ctx context.Context, group, testURL string, timeoutMs int) (map[string]int, error) {
	q := url.Values{"timeout": {strconv.Itoa(timeoutMs)}, "url": {testURL}}
	b, err := c.do(ctx, http.MethodGet, "/group/"+url.PathEscape(group)+"/delay?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var m map[string]int
	_ = json.Unmarshal(b, &m)
	return m, nil
}

func (c *Client) ConnectionsRaw(ctx context.Context) (json.RawMessage, error) {
	b, err := c.do(ctx, http.MethodGet, "/connections", nil)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

func (c *Client) CloseConnection(ctx context.Context, id string) error {
	_, err := c.do(ctx, http.MethodDelete, "/connections/"+url.PathEscape(id), nil)
	return err
}

func (c *Client) CloseAllConnections(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodDelete, "/connections", nil)
	return err
}

func (c *Client) ProvidersRaw(ctx context.Context) (json.RawMessage, error) {
	b, err := c.do(ctx, http.MethodGet, "/providers/proxies", nil)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

func (c *Client) UpdateProvider(ctx context.Context, name string) error {
	_, err := c.do(ctx, http.MethodPut, "/providers/proxies/"+url.PathEscape(name), map[string]any{})
	return err
}

func (c *Client) UpdateRuleProvider(ctx context.Context, name string) error {
	_, err := c.do(ctx, http.MethodPut, "/providers/rules/"+url.PathEscape(name), map[string]any{})
	return err
}

func (c *Client) GetRulesProviders(ctx context.Context) ([]byte, error) {
	return c.do(ctx, http.MethodGet, "/providers/rules", nil)
}

func (c *Client) ProviderHealthcheck(ctx context.Context, name string) error {
	_, err := c.do(ctx, http.MethodGet, "/providers/proxies/"+url.PathEscape(name)+"/healthcheck", nil)
	return err
}

func (c *Client) QueryDNS(ctx context.Context, name string) (json.RawMessage, error) {
	q := url.Values{"name": {name}}
	b, err := c.do(ctx, http.MethodGet, "/dns/query?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

// FlushFakeIP clears mihomo's in-memory Fake-IP cache so updated rules/modes take effect immediately.
func (c *Client) FlushFakeIP(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodPost, "/cache/fakeip/flush", nil)
	return err
}

// CoreVersion queries mihomo /version via loopback API.
func (c *Client) CoreVersion(ctx context.Context) (string, error) {
	b, err := c.do(ctx, http.MethodGet, "/version", nil)
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(b, &v) == nil {
		return v.Version, nil
	}
	return "", nil
}
