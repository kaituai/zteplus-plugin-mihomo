package engine

import (
	"strings"
	"testing"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"gopkg.in/yaml.v3"
)

func nonLoopbackListeners(cfg map[string]any) []map[string]any {
	lst, _ := cfg["listeners"].([]any)
	var nonLoop []map[string]any
	for _, item := range lst {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if m["listen"] != "127.0.0.1" {
			nonLoop = append(nonLoop, m)
		}
	}
	return nonLoop
}

func TestLANSharedListenerSecurityAndAuth(t *testing.T) {
	s := config.Default()
	s.LANProxyEnabled = true
	s.LANProxyPort = 7890
	s.LANProxyUser = "alice"
	s.LANProxyPass = "secretpw"

	// 1) LANProxyEnabled with public/0.0.0.0 LANIP must NOT emit a wildcard/public listener.
	for _, badIP := range []string{"0.0.0.0", "8.8.8.8", ""} {
		b, _, err := BuildMihomoConfigWithOptions(s, nil, "", 17890, 7892, 1058, 19097, "sec", BuildOptions{LANIP: badIP})
		if err != nil {
			t.Fatalf("build err: %v", err)
		}
		var cfg map[string]any
		if err := yaml.Unmarshal(b, &cfg); err != nil {
			t.Fatalf("yaml unmarshal: %v", err)
		}
		if nl := nonLoopbackListeners(cfg); len(nl) != 0 {
			t.Fatalf("unsafe LANIP %q must not produce non-loopback listener, got %v", badIP, nl)
		}
	}

	// 2) Valid private LANIP emits mixed listener on exactly that IP with users auth.
	b, _, err := BuildMihomoConfigWithOptions(s, nil, "", 17890, 7892, 1058, 19097, "sec", BuildOptions{LANIP: "10.10.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	_ = yaml.Unmarshal(b, &cfg)
	nl := nonLoopbackListeners(cfg)
	if len(nl) != 1 {
		t.Fatalf("expected exactly 1 non-loopback LAN listener, got %d", len(nl))
	}
	lanL := nl[0]
	if lanL["listen"] != "10.10.0.1" || lanL["type"] != "mixed" {
		t.Fatalf("unexpected lan listener: %#v", lanL)
	}
	users := lanL["users"].([]any)
	u0 := users[0].(map[string]any)
	if u0["username"] != "alice" || u0["password"] != "secretpw" {
		t.Fatalf("unexpected users auth: %#v", u0)
	}

	// 3) Default (LANProxyEnabled=false) only binds 127.0.0.1.
	s.LANProxyEnabled = false
	b2, _, _ := BuildMihomoConfigWithOptions(s, nil, "", 17890, 7892, 1058, 19097, "sec", BuildOptions{LANIP: "10.10.0.1"})
	var cfg2 map[string]any
	_ = yaml.Unmarshal(b2, &cfg2)
	if len(nonLoopbackListeners(cfg2)) != 0 || !strings.Contains(string(b2), "listen: 127.0.0.1") {
		t.Fatalf("LAN listener must be off by default: %s", string(b2))
	}
}

func TestSubUpdateListenerAndLowMemoryGroupDefaults(t *testing.T) {
	s := config.Default()
	s.SubUpdateGroup = "PROXY"
	b, _, err := BuildMihomoConfigWithOptions(s, nil, "", 17890, 7892, 1058, 19097, "sec", BuildOptions{SubFetchPort: 17892, SubUpdateGroup: "PROXY"})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	_ = yaml.Unmarshal(b, &cfg)

	groups := cfg["proxy-groups"].([]any)
	var foundSubUpdate, foundAutoDelay bool
	for _, g := range groups {
		gm := g.(map[string]any)
		switch gm["name"] {
		case "SUB-UPDATE":
			foundSubUpdate = true
			if gm["type"] != "select" {
				t.Fatalf("SUB-UPDATE must be select, got %v", gm["type"])
			}
		case "AUTO-DELAY":
			foundAutoDelay = true
			if gm["lazy"] != true {
				t.Fatalf("AUTO-DELAY must default to lazy=true, got %v", gm["lazy"])
			}
		}
	}
	if !foundSubUpdate || !foundAutoDelay {
		t.Fatalf("missing expected groups: sub=%v auto=%v", foundSubUpdate, foundAutoDelay)
	}

	lst := cfg["listeners"].([]any)
	var foundSubListener bool
	for _, l := range lst {
		lm := l.(map[string]any)
		if lm["port"] == 17892 {
			foundSubListener = true
			if lm["listen"] != "127.0.0.1" || lm["proxy"] != "SUB-UPDATE" {
				t.Fatalf("sub-fetch listener must bind 127.0.0.1 and proxy SUB-UPDATE: %#v", lm)
			}
		}
	}
	if !foundSubListener {
		t.Fatalf("sub-fetch listener not found in %v", lst)
	}
}
