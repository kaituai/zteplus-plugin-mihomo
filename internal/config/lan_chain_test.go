package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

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

func TestSaveUserNormalizesCopyWithoutMutatingInput(t *testing.T) {
	s := Default()
	s.Groups[0].Name = " PROXY "
	s.Groups[0].Proxies[0] = " node "
	s.SubProviders = []SubProvider{{ID: " provider ", URL: " https://example.com/sub "}}
	s.ChainProxies = []ChainProxySpec{{Name: "chain", Front: "front", Landing: "landing", Groups: []string{" PROXY "}}}

	dataDir := t.TempDir()
	if err := SaveUser(dataDir, s); err != nil {
		t.Fatal(err)
	}

	if s.Groups[0].Name != " PROXY " || s.Groups[0].Proxies[0] != " node " {
		t.Fatalf("SaveUser modified source group: %+v", s.Groups[0])
	}
	if s.SubProviders[0].ID != " provider " || s.SubProviders[0].URL != " https://example.com/sub " {
		t.Fatalf("SaveUser modified source provider: %+v", s.SubProviders[0])
	}
	if s.ChainProxies[0].Groups[0] != " PROXY " {
		t.Fatalf("SaveUser modified source chain groups: %+v", s.ChainProxies[0])
	}

	stored, err := os.ReadFile(filepath.Join(dataDir, "user_settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var normalized Settings
	if err := json.Unmarshal(stored, &normalized); err != nil {
		t.Fatal(err)
	}
	if normalized.Groups[0].Name != "PROXY" || normalized.SubProviders[0].ID != "provider" || normalized.SubProviders[0].URL != "https://example.com/sub" {
		t.Fatalf("saved settings were not normalized: group=%+v provider=%+v", normalized.Groups[0], normalized.SubProviders[0])
	}
}

func TestSaveUserConcurrentWritesAreComplete(t *testing.T) {
	dataDir := t.TempDir()
	const writers = 16
	var wg sync.WaitGroup
	errCh := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s := Default()
			s.DefaultTarget = "PROXY"
			s.Groups[0].Proxies = []string{"node-" + itoa(i)}
			errCh <- SaveUser(dataDir, s)
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatal(err)
		}
	}

	path := filepath.Join(dataDir, "user_settings.json")
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got Settings
	if err := json.Unmarshal(stored, &got); err != nil {
		t.Fatalf("concurrent save left invalid JSON: %v", err)
	}
	if got.DefaultTarget != "PROXY" {
		t.Fatalf("unexpected partial settings after concurrent saves: %+v", got)
	}

	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != "user_settings.json" {
			t.Errorf("temporary save file was not cleaned up: %s", entry.Name())
		}
	}
}
