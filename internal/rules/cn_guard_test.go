package rules

import (
	"strings"
	"testing"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

func TestOverseaBuiltinChinaDirectAndDirectExempt(t *testing.T) {
	s := config.Default()
	s.DefaultTarget = "DIRECT"
	s.DevicePolicies = []config.DevicePolicy{
		{IP: "192.168.5.10", Mode: config.DeviceModeOversea, Target: "PROXY", Enabled: true},
		{IP: "192.168.5.11", Mode: config.DeviceModeDirect, Target: "DIRECT", Enabled: true},
	}
	out := Compile(s)
	if !out.HasOversea {
		t.Fatal("expected HasOversea true")
	}
	if len(out.ExemptSrcCIDRs) != 1 || out.ExemptSrcCIDRs[0] != "192.168.5.11/32" {
		t.Fatalf("unexpected ExemptSrcCIDRs: %v", out.ExemptSrcCIDRs)
	}
	var hasAND, hasWeChat, hasBuiltinProvider, hasOverseaTail bool
	for _, r := range out.MihomoRules {
		if strings.Contains(r, "RULE-SET,cn-builtin-ipcidr") && strings.HasPrefix(r, "AND,") {
			hasAND = true
		}
		if r == "DOMAIN-SUFFIX,qq.com,DIRECT" {
			hasWeChat = true
		}
		if r == "SRC-IP-CIDR,192.168.5.10/32,PROXY" {
			hasOverseaTail = true
		}
	}
	if rp, ok := out.RuleProviders["cn-builtin-ipcidr"]; ok {
		p := rp.(map[string]any)
		payload := p["payload"].([]string)
		hasBuiltinProvider = len(payload) > 5000
	}
	if !hasAND || !hasWeChat || !hasBuiltinProvider || !hasOverseaTail {
		t.Fatalf("missing oversea direct protections: and=%v wechat=%v provider=%v tail=%v", hasAND, hasWeChat, hasBuiltinProvider, hasOverseaTail)
	}
	// Verify real-ip is in FakeIPFilter for qq.com
	var qqReal bool
	for _, f := range out.FakeIPFilter {
		if f == "DOMAIN-SUFFIX,qq.com,real-ip" {
			qqReal = true
		}
	}
	if !qqReal {
		t.Fatal("qq.com must be real-ip in FakeIPFilter")
	}
}
