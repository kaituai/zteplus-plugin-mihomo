package rules

import (
	"strings"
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
	mFirst, okFirst := RuleToMihomo(s.Rules[1])
	wantProxyCIDR := strings.TrimPrefix(strings.TrimPrefix(mFirst, "IP-CIDR6,"), "IP-CIDR,")
	if !okFirst || len(out.ProxyIPCIDRs) != len(TelegramCIDRs())+1 || !containsStr(out.ProxyIPCIDRs, wantProxyCIDR) {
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
	if len(out.ProxySrcCIDRs) != 1 {
		t.Fatalf("expected 1 proxy src CIDR (global only; oversea is no longer iptables-redirected), got %v", out.ProxySrcCIDRs)
	}
	if len(out.OverseaSrcCIDRs) != 1 || out.OverseaSrcCIDRs[0] != "10.10.0.17/32" {
		t.Fatalf("expected oversea src CIDR 10.10.0.17/32, got %v", out.OverseaSrcCIDRs)
	}
	// With oversea device policy + DefaultTarget=DIRECT, Fake-IP tail must be MATCH,fake-ip so overseas
	// domains outside rs-gfw still get Fake-IP and enter tunnel instead of leaking to polluted direct IPs.
	if last := out.FakeIPFilter[len(out.FakeIPFilter)-1]; last != "MATCH,fake-ip" {
		t.Fatalf("expected MATCH,fake-ip tail when oversea policy active with DefaultTarget=DIRECT, got %q", last)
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

func TestCustomFakeIPFilterRuleAndGlobalModes(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"nas.example.com", "DOMAIN,nas.example.com,real-ip"},
		{"+.home.example.com", "DOMAIN-SUFFIX,home.example.com,real-ip"},
		{"*.corp.cn", "DOMAIN-SUFFIX,corp.cn,real-ip"},
		{".myintranet.net", "DOMAIN-SUFFIX,myintranet.net,real-ip"},
		{"*.home.*", "DOMAIN-WILDCARD,*.home.*,real-ip"},
		{"DOMAIN-KEYWORD,myrouter", "DOMAIN-KEYWORD,myrouter,real-ip"},
		{"- DOMAIN-SUFFIX,lan.test.io,fake-ip", "DOMAIN-SUFFIX,lan.test.io,real-ip"},
	}
	for _, tc := range cases {
		got, ok := NormalizeFakeIPFilterRule(tc.in)
		if !ok || got != tc.want {
			t.Fatalf("NormalizeFakeIPFilterRule(%q) = (%q, %v), want (%q, true)", tc.in, got, ok, tc.want)
		}
	}

	s := config.Default()
	s.DefaultTarget = "PROXY"
	s.FakeIPFilter = []string{"nas.example.com", "+.home.example.com", "# comment", "nas.example.com"}
	s.Rules = []config.RuleItem{
		{Type: "suffix", Value: "example.com", Target: "PROXY", Enabled: true},
	}
	s.Normalize()
	if len(s.FakeIPFilter) != 2 {
		t.Fatalf("expected 2 cleaned custom fake-ip-filter items, got %v", s.FakeIPFilter)
	}

	out := Compile(s)
	idxOf := func(list []string, target string) int {
		for i, v := range list {
			if v == target {
				return i
			}
		}
		return -1
	}
	iCustom := idxOf(out.FakeIPFilter, "DOMAIN,nas.example.com,real-ip")
	iProxy := idxOf(out.FakeIPFilter, "DOMAIN-SUFFIX,example.com,fake-ip")
	if iCustom < 0 || iProxy < 0 || iCustom >= iProxy {
		t.Fatalf("custom fake-ip-filter must precede proxy fake-ip rule: custom=%d proxy=%d list=%v", iCustom, iProxy, out.FakeIPFilter)
	}
	_, _, fake := Diagnose(s, "nas.example.com")
	if fake {
		t.Fatalf("expected nas.example.com to diagnose as real-ip (fake=false)")
	}
	_, _, fakeSub := Diagnose(s, "pve.home.example.com")
	if fakeSub {
		t.Fatalf("expected pve.home.example.com to diagnose as real-ip (fake=false)")
	}

	// Also verify global mode retains custom fake-ip-filter entries before MATCH,fake-ip.
	s.CoreMode = config.CoreModeGlobal
	outGlobal := Compile(s)
	igCustom := idxOf(outGlobal.FakeIPFilter, "DOMAIN-SUFFIX,home.example.com,real-ip")
	igMatch := idxOf(outGlobal.FakeIPFilter, "MATCH,fake-ip")
	if igCustom < 0 || igMatch < 0 || igCustom >= igMatch {
		t.Fatalf("global mode must preserve custom fake-ip-filter before MATCH,fake-ip: %v", outGlobal.FakeIPFilter)
	}
}

func TestDirectOverridesAndWhitelistMode(t *testing.T) {
	s := config.Default()
	s.CoreMode = config.CoreModeRule
	s.DefaultTarget = "DIRECT"
	s.DirectOverrides = []string{"+.Yue.TO", "example.com"}
	s.WhitelistMode = true
	s.DevicePolicies = []config.DevicePolicy{
		{IP: "192.168.5.5", Name: "PC", Mode: config.DeviceModeOversea, Target: "PROXY", Enabled: true},
	}
	s.Rules = []config.RuleItem{
		{Type: "suffix", Value: "userdirect.com", Target: "DIRECT", Enabled: true},
	}
	s.RuleProviders = []config.RuleProviderSpec{
		{ID: "rs-gfw", Behavior: "domain", Target: "PROXY", URL: "https://example.com/gfw.mrs", Enabled: true},
	}
	s.Normalize()
	out := Compile(s)
	idxOf := func(needle string) int {
		for i, r := range out.MihomoRules {
			if r == needle {
				return i
			}
		}
		return -1
	}
	iDO1 := idxOf("DOMAIN-SUFFIX,yue.to,DIRECT")
	iDO2 := idxOf("DOMAIN-SUFFIX,example.com,DIRECT")
	iProxySet := idxOf("RULE-SET,rs-gfw,PROXY")
	iMatch := idxOf("MATCH,DIRECT")
	if iDO1 < 0 || iDO2 < 0 || iProxySet < 0 || iMatch < 0 {
		t.Fatalf("missing expected rules: %#v", out.MihomoRules)
	}
	if !(iDO1 < iDO2 && iDO2 < iProxySet && iProxySet < iMatch) {
		t.Fatalf("direct overrides must precede proxy rules and MATCH: do1=%d do2=%d proxy=%d match=%d", iDO1, iDO2, iProxySet, iMatch)
	}
	if idxOf("SRC-IP-CIDR,192.168.5.5/32,PROXY") >= 0 {
		t.Fatalf("whitelist mode must NOT add blanket SRC-IP-CIDR proxy for oversea device")
	}
	if last := out.FakeIPFilter[len(out.FakeIPFilter)-1]; last != "MATCH,real-ip" {
		t.Fatalf("whitelist mode must use MATCH,real-ip tail, got %q", last)
	}
	s.WhitelistMode = false
	s.DevicePolicies[0].Mode = config.DeviceModeGlobal
	out2 := Compile(s)
	iUserDir := -1
	iGlobalDev := -1
	for i, r := range out2.MihomoRules {
		if r == "DOMAIN-SUFFIX,userdirect.com,DIRECT" && iUserDir < 0 {
			iUserDir = i
		}
		if r == "SRC-IP-CIDR,192.168.5.5/32,PROXY" {
			iGlobalDev = i
		}
	}
	if iUserDir < 0 || iGlobalDev < 0 || iUserDir > iGlobalDev {
		t.Fatalf("user DIRECT rule must precede device global proxy rule: userDir=%d globalDev=%d", iUserDir, iGlobalDev)
	}
}

func TestOverrideListsExactSuffixPriority(t *testing.T) {
	s := config.Default()
	s.RulePolicyMode = "custom"
	s.DefaultTarget = "DIRECT"
	s.RuleProxyTarget = "PROXY"
	s.DirectOverrides = []string{"example.com", "=api.example.com"}
	s.ProxyOverrides = []string{"=api.example.com", "=sub.example.com", "extra.org", "example.com"}
	s.Normalize()
	if len(s.ProxyOverrides) != 2 {
		t.Fatalf("expected proxy overrides deduped against direct (direct wins), got %v", s.ProxyOverrides)
	}
	out := Compile(s)
	idxOf := func(needle string) int {
		for i, r := range out.MihomoRules {
			if r == needle {
				return i
			}
		}
		return -1
	}
	iDirExact := idxOf("DOMAIN,api.example.com,DIRECT")
	iProxyExact := idxOf("DOMAIN,sub.example.com,PROXY")
	iDirSuffix := idxOf("DOMAIN-SUFFIX,example.com,DIRECT")
	iProxySuffix := idxOf("DOMAIN-SUFFIX,extra.org,PROXY")
	if iDirExact < 0 || iProxyExact < 0 || iDirSuffix < 0 || iProxySuffix < 0 {
		t.Fatalf("missing override rules: %v", out.MihomoRules)
	}
	if !(iDirExact < iProxyExact && iProxyExact < iDirSuffix && iDirSuffix < iProxySuffix) {
		t.Fatalf("unexpected override order: dirExact=%d proxyExact=%d dirSuffix=%d proxySuffix=%d",
			iDirExact, iProxyExact, iDirSuffix, iProxySuffix)
	}
	if idxOf("DOMAIN-SUFFIX,example.com,PROXY") >= 0 {
		t.Fatalf("direct suffix must win over proxy suffix on equal key: %v", out.MihomoRules)
	}
	if r := DiagnoseDetailed(s, "api.example.com"); r.Target != "DIRECT" || !r.Matched {
		t.Fatalf("api.example.com must hit direct exact override: %+v", r)
	}
	if r := DiagnoseDetailed(s, "sub.example.com"); r.Target != "PROXY" || !r.Matched {
		t.Fatalf("sub.example.com must hit proxy exact override above direct suffix: %+v", r)
	}
	if r := DiagnoseDetailed(s, "foo.example.com"); r.Target != "DIRECT" || !r.Matched {
		t.Fatalf("foo.example.com must hit direct suffix override: %+v", r)
	}
	if r := DiagnoseDetailed(s, "foo.extra.org"); r.Target != "PROXY" || !r.Matched {
		t.Fatalf("foo.extra.org must hit proxy suffix override: %+v", r)
	}
	parsed := config.NormalizeDomainOverrideList([]string{"DOMAIN,api.example.com,PROXY", "DOMAIN-SUFFIX,foo.org", "=bar.example.com", "*.baz.example.com"}, 10)
	want := []string{"=api.example.com", "foo.org", "=bar.example.com", "baz.example.com"}
	if len(parsed) != len(want) {
		t.Fatalf("unexpected parsed override tokens: %v", parsed)
	}
	for i := range want {
		if parsed[i] != want[i] {
			t.Fatalf("parsed[%d]=%q want %q (all=%v)", i, parsed[i], want[i], parsed)
		}
	}
}

func TestWhitelistModeBuiltinCommunityAndDevicePolicies(t *testing.T) {
	s := config.Default()
	s.RulePolicyMode = "whitelist"
	s.WhitelistMode = true
	s.DevicePolicies = []config.DevicePolicy{
		{IP: "192.168.5.5", Name: "PC", Mode: config.DeviceModeGlobal, Target: "PROXY", Enabled: true},
		{IP: "192.168.5.6", Name: "Phone", Mode: config.DeviceModeOversea, Target: "PROXY", Enabled: true},
	}
	s.Normalize()
	out := Compile(s)
	idxOf := func(needle string) int {
		for i, r := range out.MihomoRules {
			if r == needle {
				return i
			}
		}
		return -1
	}
	if idxOf("SRC-IP-CIDR,192.168.5.5/32,PROXY") >= 0 || idxOf("SRC-IP-CIDR,192.168.5.6/32,PROXY") >= 0 {
		t.Fatalf("whitelist mode must not blanket-proxy global/oversea devices: %v", out.MihomoRules)
	}
	iBuiltin := idxOf("RULE-SET,cs-builtin,PROXY")
	iMatch := idxOf("MATCH,DIRECT")
	if iBuiltin < 0 || iMatch < 0 || iBuiltin >= iMatch {
		t.Fatalf("expected builtin community ruleset before MATCH,DIRECT: ruleset=%d match=%d", iBuiltin, iMatch)
	}
	bp, ok := out.RuleProviders["cs-builtin"].(map[string]any)
	if !ok || bp["type"] != "inline" {
		t.Fatalf("expected inline cs-builtin provider: %#v", out.RuleProviders["cs-builtin"])
	}
	if last := out.FakeIPFilter[len(out.FakeIPFilter)-1]; last != "MATCH,real-ip" {
		t.Fatalf("whitelist mode tail must be MATCH,real-ip, got %q", last)
	}
	if r := DiagnoseDetailed(s, "www.google.com"); r.Target != "PROXY" || !r.FakeIP {
		t.Fatalf("www.google.com should proxy via builtin community list: %+v", r)
	}
	if r := DiagnoseDetailed(s, "unknown-domestic-only.cn"); r.Target != "DIRECT" || r.FakeIP {
		t.Fatalf("unmatched domain must stay DIRECT in whitelist mode: %+v", r)
	}
	s.CommunityBuiltinOff = true
	outOff := Compile(s)
	if _, ok := outOff.RuleProviders["cs-builtin"]; ok {
		t.Fatalf("community builtin off must not emit builtin provider")
	}
	if r := DiagnoseDetailed(s, "www.google.com"); r.Target != "DIRECT" {
		t.Fatalf("with builtin off, google.com should fall through to DIRECT: %+v", r)
	}
}

func TestOutsideModeBuiltinCNProtection(t *testing.T) {
	s := config.Default()
	s.RulePolicyMode = "outside"
	s.DefaultTarget = "PROXY"
	s.Normalize()
	out := Compile(s)
	idxOf := func(needle string) int {
		for i, r := range out.MihomoRules {
			if r == needle {
				return i
			}
		}
		return -1
	}
	iCN := idxOf("DOMAIN-SUFFIX,qq.com,DIRECT")
	iMatch := idxOf("MATCH,PROXY")
	if iCN < 0 || iMatch < 0 || iCN >= iMatch {
		t.Fatalf("outside mode must emit builtin CN direct protection before MATCH,PROXY: cn=%d match=%d", iCN, iMatch)
	}
	if r := DiagnoseDetailed(s, "www.qq.com"); r.Target != "DIRECT" || !r.Matched {
		t.Fatalf("www.qq.com should be DIRECT in outside mode: %+v", r)
	}
	if r := DiagnoseDetailed(s, "unknown-overseas.xyz"); r.Target != "PROXY" {
		t.Fatalf("unknown-overseas.xyz should fall back to PROXY in outside mode: %+v", r)
	}
}

func TestDirectGamesPriority(t *testing.T) {
	s := config.Default()
	s.RulePolicyMode = "custom"
	s.DefaultTarget = "DIRECT"
	s.DirectGames = true
	s.DevicePolicies = []config.DevicePolicy{
		{IP: "192.168.5.5", Name: "PC", Mode: config.DeviceModeGlobal, Target: "PROXY", Enabled: true},
	}
	s.Normalize()
	out := Compile(s)
	idxOf := func(needle string) int {
		for i, r := range out.MihomoRules {
			if r == needle {
				return i
			}
		}
		return -1
	}
	iGame := idxOf("DOMAIN-SUFFIX,steampowered.com,DIRECT")
	iDev := idxOf("SRC-IP-CIDR,192.168.5.5/32,PROXY")
	if iGame < 0 || iDev < 0 || iGame >= iDev {
		t.Fatalf("direct_games must precede device blanket proxy: game=%d dev=%d", iGame, iDev)
	}
	if r := DiagnoseDetailed(s, "store.steampowered.com"); r.Target != "DIRECT" || !r.Matched {
		t.Fatalf("store.steampowered.com should be DIRECT when DirectGames is on: %+v", r)
	}
}

func TestCommunitySourcesCompile(t *testing.T) {
	s := config.Default()
	s.RulePolicyMode = "whitelist"
	s.WhitelistMode = true
	s.DefaultTarget = "DIRECT"
	s.RuleProxyTarget = "PROXY"
	s.CommunityBuiltinOff = false
	s.CommunitySources = []config.CommunitySourceSpec{
		{ID: "cs-gfw", Name: "GFW", URL: "https://example.com/gfw.list", Format: "text", Behavior: "domain", Enabled: true, DownloadVia: "DIRECT"},
		{ID: "cs-custom-mrs", Name: "Custom MRS", URL: "https://example.com/custom.mrs", Format: "mrs", Behavior: "domain", Enabled: true, DownloadVia: "PROXY"},
		{ID: "cs-disabled", Name: "Disabled", URL: "https://example.com/off.list", Enabled: false},
	}
	s.Normalize()
	out := Compile(s)

	builtinProv, ok := out.RuleProviders["cs-builtin"].(map[string]any)
	if !ok || builtinProv["type"] != "inline" || builtinProv["behavior"] != "domain" {
		t.Fatalf("expected inline cs-builtin rule provider, got %#v", out.RuleProviders["cs-builtin"])
	}
	gfwProv, ok := out.RuleProviders["cs-gfw"].(map[string]any)
	if !ok || gfwProv["format"] != "text" || gfwProv["type"] != "http" {
		t.Fatalf("expected http text cs-gfw provider, got %#v", out.RuleProviders["cs-gfw"])
	}
	if _, ok := out.RuleProviders["cs-disabled"]; ok {
		t.Fatalf("disabled community source must not be in RuleProviders")
	}

	idxOf := func(needle string) int {
		for i, r := range out.MihomoRules {
			if r == needle {
				return i
			}
		}
		return -1
	}
	iBuiltin := idxOf("RULE-SET,cs-builtin,PROXY")
	iGFW := idxOf("RULE-SET,cs-gfw,PROXY")
	iMRS := idxOf("RULE-SET,cs-custom-mrs,PROXY")
	iMatch := idxOf("MATCH,DIRECT")
	if !(iBuiltin > 0 && iBuiltin < iGFW && iGFW < iMRS && iMRS < iMatch) {
		t.Fatalf("unexpected community source rule order: builtin=%d gfw=%d mrs=%d match=%d", iBuiltin, iGFW, iMRS, iMatch)
	}
	foundFF := false
	for _, ff := range out.FakeIPFilter {
		if ff == "RULE-SET,cs-gfw,fake-ip" {
			foundFF = true
		}
	}
	if !foundFF {
		t.Fatalf("expected RULE-SET,cs-gfw,fake-ip in FakeIPFilter: %v", out.FakeIPFilter)
	}

	// Disable builtin offline list and ensure cs-builtin is absent while custom source remains.
	s.CommunityBuiltinOff = true
	out2 := Compile(s)
	if _, ok := out2.RuleProviders["cs-builtin"]; ok {
		t.Fatalf("cs-builtin must be absent when CommunityBuiltinOff=true")
	}
	if idxOfIn(out2.MihomoRules, "RULE-SET,cs-gfw,PROXY") < 0 {
		t.Fatalf("cs-gfw must remain when only builtin offline list disabled")
	}
}

func idxOfIn(list []string, needle string) int {
	for i, v := range list {
		if v == needle {
			return i
		}
	}
	return -1
}

func containsStr(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func TestTelegramAndAppleGuardDefaults(t *testing.T) {
	s := config.Default()
	s.CoreMode = config.CoreModeRule
	s.RulePolicyMode = "whitelist"
	s.WhitelistMode = true
	s.DefaultTarget = "DIRECT"
	s.RuleProxyTarget = "PROXY"
	s.Normalize()
	out := Compile(s)

	// Telegram CIDRs must appear in both MihomoRules and ProxyIPCIDRs so pure-IP traffic enters the tunnel via iptables.
	idxTG := -1
	for i, r := range out.MihomoRules {
		if strings.HasPrefix(r, "IP-CIDR,") && strings.HasSuffix(r, ",PROXY,no-resolve") {
			cidr := strings.TrimSuffix(strings.TrimPrefix(r, "IP-CIDR,"), ",PROXY,no-resolve")
			if containsStr(TelegramCIDRs(), cidr) {
				idxTG = i
				break
			}
		}
	}
	if idxTG < 0 || !containsStr(out.ProxyIPCIDRs, TelegramCIDRs()[0]) {
		t.Fatalf("expected Telegram CIDRs in MihomoRules and ProxyIPCIDRs, got rules sample=%d proxyCIDRs=%v", idxTG, out.ProxyIPCIDRs)
	}
	if !containsStr(out.FakeIPFilter, "RULE-SET,tg-builtin-domain,fake-ip") {
		t.Fatalf("expected tg-builtin-domain in FakeIPFilter")
	}
	if r := DiagnoseDetailed(s, "91.108.56.10"); r.Target != "PROXY" || !r.Matched {
		t.Fatalf("Telegram IP 91.108.56.10 should proxy by default in whitelist mode, got %+v", r)
	}
	if r := DiagnoseDetailed(s, "api.telegram.org"); r.Target != "PROXY" {
		t.Fatalf("api.telegram.org should proxy by default in whitelist mode, got %+v", r)
	}

	// Apple domains must stay DIRECT even in outside mode and before Apple proxy rule sets.
	s2 := config.Default()
	s2.CoreMode = config.CoreModeRule
	s2.RulePolicyMode = "outside"
	s2.DefaultTarget = "PROXY"
	s2.RuleProxyTarget = "PROXY"
	s2.RuleProviders = []config.RuleProviderSpec{
		{ID: "rs-oversea", Behavior: "domain", Target: "PROXY", URL: "https://example.com/oversea.mrs", Enabled: true},
	}
	s2.Normalize()
	out2 := Compile(s2)
	iApple := -1
	iMatch := -1
	for i, r := range out2.MihomoRules {
		if r == "DOMAIN-SUFFIX:apps.apple.com,DIRECT" || r == "DOMAIN-SUFFIX,apps.apple.com,DIRECT" {
			iApple = i
		}
		if r == "MATCH,PROXY" {
			iMatch = i
		}
	}
	if iApple < 0 || iMatch < 0 || iApple >= iMatch {
		t.Fatalf("expected apps.apple.com DIRECT before MATCH,PROXY: apple=%d match=%d", iApple, iMatch)
	}
	if r := DiagnoseDetailed(s2, "apps.apple.com"); r.Target != "DIRECT" || !r.Matched {
		t.Fatalf("apps.apple.com should be DIRECT by default in outside mode, got %+v", r)
	}

	// User explicit proxy override for an Apple domain must still beat built-in Apple direct guard.
	s2.ProxyOverrides = []string{"apps.apple.com"}
	s2.Normalize()
	if r := DiagnoseDetailed(s2, "apps.apple.com"); r.Target != "PROXY" {
		t.Fatalf("user proxy override for apps.apple.com must beat Apple direct guard, got %+v", r)
	}

	// Disable guards via Off flags.
	s.TelegramProxyOff = true
	s.AppleDirectOff = true
	outOff := Compile(s)
	for _, cidr := range TelegramCIDRs() {
		if containsStr(outOff.ProxyIPCIDRs, cidr) {
			t.Fatalf("Telegram CIDRs must not be in ProxyIPCIDRs when TelegramProxyOff=true")
		}
	}
	if _, ok := outOff.RuleProviders["tg-builtin-domain"]; ok {
		t.Fatalf("tg-builtin-domain must not exist when TelegramProxyOff=true")
	}
}
