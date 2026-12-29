package config

import "testing"

func TestLANProxyAndChainNormalize(t *testing.T) {
	s := Default()
	if s.LANProxyEnabled || s.LANProxyPort != 7890 {
		t.Fatalf("LAN proxy must default to disabled on port 7890: %+v", s)
	}
	s.LANProxyPort = 1058 // reserved DNS port -> reset to 7890
	s.LANProxyUser = "  user:name  "
	s.LANProxyPass = "pass\nword"
	s.ChainProxies = []ChainProxySpec{
		{Name: "链式-落地1", Front: "台湾-1", Landing: "香港-落地", Groups: []string{"PROXY", "不存在组", "PROXY"}, Enabled: true},
		{Name: "PROXY", Front: "a", Landing: "b", Enabled: true}, // collides with group name -> dropped
		{Name: "链式-落地2", Front: "", Landing: "b", Enabled: true}, // empty front -> dropped
	}
	s.Normalize()
	if s.LANProxyPort != 7890 {
		t.Fatalf("reserved port should be normalized to 7890, got %d", s.LANProxyPort)
	}
	if s.LANProxyUser != "username" || s.LANProxyPass != "password" {
		t.Fatalf("credential sanitization failed: %q / %q", s.LANProxyUser, s.LANProxyPass)
	}
	if len(s.ChainProxies) != 1 || s.ChainProxies[0].Groups == nil || len(s.ChainProxies[0].Groups) != 1 || s.ChainProxies[0].Groups[0] != "PROXY" {
		t.Fatalf("chain normalize failed: %+v", s.ChainProxies)
	}
}
