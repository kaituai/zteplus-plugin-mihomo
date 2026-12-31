package engine

import (
	"strings"
	"testing"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/nodes"
	"gopkg.in/yaml.v3"
)

func TestFakeIPRangeAvoidsGithubBoostSubnet(t *testing.T) {
	s := config.Default()
	raw, _, err := BuildMihomoConfig(s, nil, "127.0.0.1:44077", 17890, 7892, 1058, 19097, "sec")
	if err != nil {
		t.Fatalf("build config failed: %v", err)
	}
	var doc struct {
		DNS struct {
			FakeIPRange string `yaml:"fake-ip-range"`
		} `yaml:"dns"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	// Must stay inside 198.18/15 (host dataplane expects 198.18.x.x) but outside
	// 198.18.64.0/24 (reserved for zteplus-plugin-github-boost) to avoid REDIRECT overlap.
	if doc.DNS.FakeIPRange != "198.18.128.1/17" {
		t.Fatalf("fake-ip-range must be 198.18.128.1/17 to avoid github-boost 198.18.64.0/24, got %s", doc.DNS.FakeIPRange)
	}
}

func TestBenchSpeedUsesMaterializedPoolProxies(t *testing.T) {
	s := config.Default()
	opts := BuildOptions{
		ExtraProxies: map[string]nodes.Proxy{
			"未分组节点A": {"name": "未分组节点A", "type": "ss", "server": "1.2.3.4", "port": 8388},
		},
	}
	raw, _, err := BuildMihomoConfigWithOptions(s, nil, "127.0.0.1:44077", 17890, 7892, 1058, 19097, "sec", opts)
	if err != nil {
		t.Fatalf("build config failed: %v", err)
	}
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
		Groups  []map[string]any `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	foundTop := false
	for _, p := range doc.Proxies {
		if p["name"] == "未分组节点A" {
			foundTop = true
		}
	}
	if !foundTop {
		t.Fatalf("materialized pool node must appear in top-level proxies for /proxies/{name}/delay")
	}
	for _, g := range doc.Groups {
		if g["name"] == GroupSpeedBench {
			if _, hasUse := g["use"]; hasUse {
				t.Fatalf("BENCH-SPEED must not duplicate provider instances via use when poolExtra is materialized: %v", g)
			}
			members, _ := g["proxies"].([]any)
			if len(members) != 1 || members[0] != "未分组节点A" {
				t.Fatalf("BENCH-SPEED must list materialized pool node, got %v", g["proxies"])
			}
		}
	}
}

func TestBuildMihomoConfigSecurityAndGroups(t *testing.T) {
	s := config.Default()
	s.SubProviders = []config.SubProvider{
		{ID: "sub-1", Name: "机场A", URL: "https://sub.example.com/feed", Enabled: true, IntervalSec: 86400},
	}
	s.Groups = append(s.Groups, config.ProxyGroupSpec{
		Name: "香港自动", Type: config.GroupTypeURLTest,
		Use: []string{"sub-1"}, Filter: "香港|HK", ExcludeFilter: "官网", Interval: 180,
	})
	proxies := []nodes.Proxy{
		{"name": "台湾-1", "type": "vless", "server": "tw1.example.com", "port": 443, "uuid": "u1"},
		{"name": "台湾-2", "type": "vless", "server": "tw2.example.com", "port": 443, "uuid": "u2"},
	}
	opts := BuildOptions{
		ReadyFileSubs: map[string]bool{"sub-1": true},
		HostDNSPort:   1054,
	}
	raw, _, err := BuildMihomoConfigWithOptions(s, proxies, "127.0.0.1:44077", 17890, 7892, 1058, 19097, "sec123", opts)
	if err != nil {
		t.Fatalf("build failed: %v", err)
	}
	text := string(raw)
	if !strings.Contains(text, "listen: 127.0.0.1:1058") {
		t.Fatalf("DNS must bind strictly to 127.0.0.1:1058:\n%s", text)
	}
	if !strings.Contains(text, "listen: 127.0.0.1") || strings.Contains(text, "mixed-port:") {
		t.Fatalf("internal mixed listener must bind strictly to 127.0.0.1 via listeners:\n%s", text)
	}
	if !strings.Contains(text, "type: file") {
		t.Fatalf("subscription providers must use type: file managed by companion:\n%s", text)
	}
	if !strings.Contains(text, "tcp-concurrent: true") || !strings.Contains(text, "unified-delay: true") || !strings.Contains(text, "tolerance: 80") {
		t.Fatalf("expected speed knobs enabled by default:\n%s", text)
	}
	if !strings.Contains(text, "override-destination: true") || !strings.Contains(text, "force-dns-mapping: true") {
		t.Fatalf("sniffer must enable override-destination & force-dns-mapping:\n%s", text)
	}

	var doc struct {
		Groups []map[string]any `yaml:"proxy-groups"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("invalid yaml: %v", err)
	}
	foundGlobal, foundHK := false, false
	for _, g := range doc.Groups {
		if g["name"] == "GLOBAL" {
			foundGlobal = true
		}
		if g["name"] == "香港自动" && g["filter"] == "香港|HK" && g["exclude-filter"] == "官网" {
			foundHK = true
		}
	}
	if !foundGlobal || !foundHK {
		t.Fatalf("missing expected GLOBAL or regex-filtered group (global=%v hk=%v)", foundGlobal, foundHK)
	}
}

func TestValidateUpstreamDNS(t *testing.T) {
	if got, ok := ValidateUpstreamDNS("127.0.0.1:44077", 1058, 1054); !ok || got != "udp://127.0.0.1:44077" {
		t.Fatalf("expected valid loopback upstream, got %q %v", got, ok)
	}
	if _, ok := ValidateUpstreamDNS("127.0.0.1:1058", 1058, 1054); ok {
		t.Fatalf("must reject self dnsPort to avoid loop")
	}
	if _, ok := ValidateUpstreamDNS("127.0.0.1:1054", 1058, 1054); ok {
		t.Fatalf("must reject hostDNSPort to avoid loop")
	}
	if _, ok := ValidateUpstreamDNS("8.8.8.8:53", 1058, 1054); ok {
		t.Fatalf("must reject non-loopback RPKG_UPSTREAM_DNS")
	}
}

func TestBuildMihomoConfigIPv6Toggle(t *testing.T) {
	s := config.Default()
	// Default: IPv6 disabled
	rawOff, _, err := BuildMihomoConfig(s, nil, "127.0.0.1:44077", 17890, 7892, 1058, 19097, "sec")
	if err != nil {
		t.Fatalf("build default config failed: %v", err)
	}
	var docOff struct {
		IPv6 bool `yaml:"ipv6"`
		DNS  struct {
			IPv6 bool `yaml:"ipv6"`
		} `yaml:"dns"`
	}
	if err := yaml.Unmarshal(rawOff, &docOff); err != nil {
		t.Fatalf("unmarshal default config failed: %v", err)
	}
	if docOff.IPv6 || docOff.DNS.IPv6 {
		t.Fatalf("expected ipv6=false by default, got top=%v dns=%v", docOff.IPv6, docOff.DNS.IPv6)
	}

	// Enabled: both top-level ipv6 and dns.ipv6 become true
	s.IPv6Enabled = true
	rawOn, _, err := BuildMihomoConfig(s, nil, "127.0.0.1:44077", 17890, 7892, 1058, 19097, "sec")
	if err != nil {
		t.Fatalf("build ipv6-enabled config failed: %v", err)
	}
	var docOn struct {
		IPv6 bool `yaml:"ipv6"`
		DNS  struct {
			IPv6 bool `yaml:"ipv6"`
		} `yaml:"dns"`
	}
	if err := yaml.Unmarshal(rawOn, &docOn); err != nil {
		t.Fatalf("unmarshal ipv6-enabled config failed: %v", err)
	}
	if !docOn.IPv6 || !docOn.DNS.IPv6 {
		t.Fatalf("expected ipv6=true when IPv6Enabled=true, got top=%v dns=%v", docOn.IPv6, docOn.DNS.IPv6)
	}
}
