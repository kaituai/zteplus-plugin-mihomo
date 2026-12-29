package engine

import (
	"strings"
	"testing"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"gopkg.in/yaml.v3"
)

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
		lst := cfg["listeners"].([]any)
		if len(lst) != 1 {
			t.Fatalf("unsafe LANIP %q must not produce LAN listener, got %d", badIP, len(lst))
		}
	}

	// 2) Valid private LANIP emits mixed listener on exactly that IP with users auth.
	b, _, err := BuildMihomoConfigWithOptions(s, nil, "", 17890, 7892, 1058, 19097, "sec", BuildOptions{LANIP: "10.10.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	_ = yaml.Unmarshal(b, &cfg)
	lst := cfg["listeners"].([]any)
	if len(lst) != 2 {
		t.Fatalf("expected internal + lan listener, got %d", len(lst))
	}
	lanL := lst[1].(map[string]any)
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
	if len(cfg2["listeners"].([]any)) != 1 || !strings.Contains(string(b2), "listen: 127.0.0.1") {
		t.Fatalf("LAN listener must be off by default: %s", string(b2))
	}
}
