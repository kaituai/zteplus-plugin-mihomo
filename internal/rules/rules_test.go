package rules

import (
	"testing"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

func TestCompileAndDiagnoseModes(t *testing.T) {
	s := config.Default()
	s.DefaultTarget = "DIRECT"
	s.Rules = []config.RuleItem{
		{Type: "suffix", Value: "google.com", Target: "PROXY", Enabled: true},
		{Type: "ipc", Value: "93.184.216.0/24", Target: "PROXY", Enabled: true},
		{Type: "src-ipc", Value: "10.10.0.17/32", Target: "PROXY", Enabled: true},
	}
	out := Compile(s)
	if len(out.ProxyIPCIDRs) != 1 || out.ProxyIPCIDRs[0] != "93.184.216.0/24" {
		t.Fatalf("unexpected proxy CIDRs: %v", out.ProxyIPCIDRs)
	}
	if len(out.ProxySrcCIDRs) != 1 || out.ProxySrcCIDRs[0] != "10.10.0.17/32" {
		t.Fatalf("unexpected proxy src CIDRs: %v", out.ProxySrcCIDRs)
	}
	if last := out.FakeIPFilter[len(out.FakeIPFilter)-1]; last != "MATCH,real-ip" {
		t.Fatalf("expected MATCH,real-ip tail for DIRECT default, got %q", last)
	}
	r, target, fake := Diagnose(s, "sub.google.com")
	if target != "PROXY" || !fake {
		t.Fatalf("expected sub.google.com -> PROXY fake-ip, got rule=%s target=%s fake=%v", r, target, fake)
	}
	_, target2, _ := Diagnose(s, "192.168.5.20")
	if target2 != "DIRECT" {
		t.Fatalf("private IP must always be DIRECT")
	}

	// DefaultTarget = PROXY must switch Fake-IP tail to MATCH,fake-ip so unmatched domains enter tunnel.
	s.DefaultTarget = "PROXY"
	outProxyDefault := Compile(s)
	if last := outProxyDefault.FakeIPFilter[len(outProxyDefault.FakeIPFilter)-1]; last != "MATCH,fake-ip" {
		t.Fatalf("expected MATCH,fake-ip tail when DefaultTarget=PROXY, got %q", last)
	}

	// CoreModeGlobal must emit MATCH,fake-ip while preserving intranet real-ip.
	s.DefaultTarget = "DIRECT"
	s.CoreMode = config.CoreModeGlobal
	outGlobal := Compile(s)
	if last := outGlobal.FakeIPFilter[len(outGlobal.FakeIPFilter)-1]; last != "MATCH,fake-ip" {
		t.Fatalf("expected MATCH,fake-ip in global mode, got %q", last)
	}
	_, gTgt, gFake := Diagnose(s, "example.org")
	if gTgt != "PROXY" || !gFake {
		t.Fatalf("expected global mode diagnose -> PROXY fake-ip, got %s %v", gTgt, gFake)
	}

	// CoreModeDirect must disable Fake-IP completely and clear custom redirect CIDRs -> 100% stock FFE direct.
	s.CoreMode = config.CoreModeDirect
	outDirect := Compile(s)
	if len(outDirect.FakeIPFilter) != 1 || outDirect.FakeIPFilter[0] != "MATCH,real-ip" || len(outDirect.ProxyIPCIDRs) != 0 || len(outDirect.ProxySrcCIDRs) != 0 {
		t.Fatalf("direct mode must disable Fake-IP and custom iptables redirects: %#v", outDirect)
	}
}

func TestDevicePoliciesPriorityAndKeywordRule(t *testing.T) {
	s := config.Default()
	s.RuleProviders = []config.RuleProviderSpec{
		{ID: "rs-cn", Name: "CN", URL: "https://example.com/cn.mrs", Behavior: "domain", Target: "DIRECT", Enabled: true, DownloadVia: "DIRECT"},
	}
	s.Rules = []config.RuleItem{
		{Type: "keyword", Value: "openai", Target: "PROXY", Enabled: true},
	}
	s.DevicePolicies = []config.DevicePolicy{
		{IP: "10.10.0.10", Name: "NAS", Mode: config.DeviceModeDirect, Target: "DIRECT", Enabled: true},
		{IP: "10.10.0.17", Name: "Phone", Mode: config.DeviceModeOversea, Target: "PROXY", Enabled: true},
		{IP: "10.10.0.20", Name: "TV", Mode: config.DeviceModeGlobal, Target: "PROXY", Enabled: true},
	}
	s.Normalize()
	out := Compile(s)

	idxOf := func(needle string) int {
		for i, ln := range out.MihomoRules {
			if ln == needle {
				return i
			}
		}
		return -1
	}
	iDirect := idxOf("SRC-IP-CIDR,10.10.0.10/32,DIRECT")
	iGlobal := idxOf("SRC-IP-CIDR,10.10.0.20/32,PROXY")
	iKw := idxOf("DOMAIN-KEYWORD,openai,PROXY")
	iCN := idxOf("RULE-SET,rs-cn,DIRECT")
	iOversea := idxOf("SRC-IP-CIDR,10.10.0.17/32,PROXY")
	iMatch := idxOf("MATCH,DIRECT")

	if !(iDirect > 0 && iDirect < iKw && iGlobal > 0 && iGlobal < iKw && iKw < iCN && iCN < iOversea && iOversea < iMatch) {
		t.Fatalf("unexpected rule order: direct=%d global=%d kw=%d cn=%d oversea=%d match=%d\nrules=%v",
			iDirect, iGlobal, iKw, iCN, iOversea, iMatch, out.MihomoRules)
	}
	if len(out.DirectSrcCIDRs) != 1 || out.DirectSrcCIDRs[0] != "10.10.0.10/32" {
		t.Fatalf("expected direct src CIDR 10.10.0.10/32, got %v", out.DirectSrcCIDRs)
	}
	if len(out.ProxySrcCIDRs) != 2 {
		t.Fatalf("expected 2 proxy src CIDRs (oversea + global), got %v", out.ProxySrcCIDRs)
	}
	_, kwTarget, kwFake := Diagnose(s, "api.openai.com")
	if kwTarget != "PROXY" || !kwFake {
		t.Fatalf("expected keyword rule match for api.openai.com, got %s %v", kwTarget, kwFake)
	}
}

func TestFakeIPFilterDedupAndCaptivePortal(t *testing.T) {
	s := config.Default()
	s.Rules = []config.RuleItem{
		{Type: "suffix", Value: "play.google.com", Target: "PROXY", Enabled: true},
		{Type: "suffix", Value: "play.google.com", Target: "PROXY", Enabled: true},
	}
	s.SceneRules = []config.SceneRuleSpec{
		{ID: "sc-1", Name: "Play", Enabled: true, Target: "PROXY", Domains: []string{"play.google.com"}},
	}
	s.Normalize()
	out := Compile(s)
	count := 0
	for _, f := range out.FakeIPFilter {
		if f == "DOMAIN-SUFFIX,play.google.com,fake-ip" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected deduplicated FakeIPFilter entry once, got %d: %v", count, out.FakeIPFilter)
	}
	foundCaptive := false
	for _, f := range out.FakeIPFilter {
		if f == "DOMAIN,connectivitycheck.gstatic.com,real-ip" {
			foundCaptive = true
		}
	}
	if !foundCaptive {
		t.Fatalf("expected captive portal connectivity-check domain excluded from Fake-IP")
	}
}
