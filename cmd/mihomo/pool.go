package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/nodes"
	"gopkg.in/yaml.v3"
)

type subscriptionYAML struct {
	Proxies []map[string]any `yaml:"proxies"`
}

type poolEntry struct {
	ID         string      `json:"id,omitempty"`
	Key        string      `json:"key"`
	Name       string      `json:"name"`
	Display    string      `json:"display"`
	Type       string      `json:"type"`
	Server     string      `json:"server"`
	Port       string      `json:"port,omitempty"`
	SourceType string      `json:"source_type"` // "manual" | "sub"
	SourceName string      `json:"source_name"`
	SourceID   string      `json:"source_id"`
	Tag        string      `json:"tag"`
	RawURL     string      `json:"raw_url,omitempty"`
	Groups     []string    `json:"groups"`
	Proxy      nodes.Proxy `json:"-"`
}

func (a *App) cacheSubDir() string {
	return filepath.Join(a.runDir, "cache", "providers")
}

// readySubProviderIDs returns which enabled subscriptions currently have a valid YAML file in core-data/providers.
func (a *App) readySubProviderIDs(subs []config.SubProvider) map[string]bool {
	ready := map[string]bool{}
	dir := filepath.Join(a.runDir, "core-data", "providers")
	for _, s := range subs {
		if !s.Enabled {
			continue
		}
		p := filepath.Join(dir, s.ID+".yaml")
		if fi, err := os.Stat(p); err == nil && fi.Size() > 10 {
			ready[s.ID] = true
		}
	}
	return ready
}

// loadProviderNodesFrom reads converted provider YAML from tmpfs (falling back to tmpfs cache and flash backup).
func (a *App) loadProviderNodesFrom(subs []config.SubProvider) (byName map[string]nodes.Proxy, byProvider map[string][]string) {
	byName = map[string]nodes.Proxy{}
	byProvider = map[string][]string{}
	dir := filepath.Join(a.runDir, "core-data", "providers")
	cacheDir := a.cacheSubDir()
	flashDir := filepath.Join(a.dataDir, "sub_cache")

	for _, s := range subs {
		if !s.Enabled {
			continue
		}
		var b []byte
		for _, path := range []string{
			filepath.Join(dir, s.ID+".yaml"),
			filepath.Join(cacheDir, s.ID+".yaml"),
			filepath.Join(flashDir, s.ID+".yaml"),
		} {
			if raw, err := os.ReadFile(path); err == nil && len(raw) >= 10 {
				b = raw
				break
			}
		}
		if len(b) == 0 {
			continue
		}
		var doc subscriptionYAML
		if err := yaml.Unmarshal(b, &doc); err != nil || len(doc.Proxies) == 0 {
			continue
		}
		var names []string
		for _, m := range doc.Proxies {
			name := strings.TrimSpace(fmt.Sprint(m["name"]))
			if name == "" || name == "<nil>" {
				continue
			}
			p := nodes.Proxy(m)
			delete(p, "alive")
			delete(p, "history")
			delete(p, "extra")
			delete(p, "id")
			delete(p, "provider-name")
			scopedKey := s.ID + "::" + name
			byName[scopedKey] = p
			if _, exists := byName[name]; !exists {
				byName[name] = p
			}
			names = append(names, scopedKey)
		}
		byProvider[s.ID] = names
	}
	return byName, byProvider
}

// writeSubProviderFiles writes converted subscription YAML to tmpfs (core-data + cache),
// and only writes a reboot snapshot to flash when content changed AND /Plugin has >= 4 MiB headroom.
func (a *App) writeSubProviderFiles(subID string, body []byte) {
	corePath := filepath.Join(a.runDir, "core-data", "providers", subID+".yaml")
	_ = os.MkdirAll(filepath.Dir(corePath), 0o755)
	if os.WriteFile(corePath+".tmp", body, 0o600) == nil {
		_ = os.Rename(corePath+".tmp", corePath)
	}

	cachePath := filepath.Join(a.cacheSubDir(), subID+".yaml")
	_ = os.MkdirAll(filepath.Dir(cachePath), 0o755)
	if os.WriteFile(cachePath+".tmp", body, 0o600) == nil {
		_ = os.Rename(cachePath+".tmp", cachePath)
	}

	// Flash reboot backup: bounded <= 1 MiB, hash-checked to avoid redundant writes, guarded by /Plugin >= 4 MiB floor.
	if len(body) > 1<<20 || !hasFlashHeadroom(a.dataDir, uint64(len(body))) {
		return
	}
	flashPath := filepath.Join(a.dataDir, "sub_cache", subID+".yaml")
	if existing, err := os.ReadFile(flashPath); err == nil && sha256HexBytes(existing) == sha256HexBytes(body) {
		return
	}
	_ = os.MkdirAll(filepath.Dir(flashPath), 0o700)
	if os.WriteFile(flashPath+".tmp", body, 0o600) == nil {
		_ = os.Rename(flashPath+".tmp", flashPath)
	}
}

// cleanupDeletedSubCaches removes stale subscription cache files for subscriptions no longer present.
func (a *App) cleanupDeletedSubCaches(subs []config.SubProvider) {
	keep := map[string]bool{}
	for _, s := range subs {
		keep[s.ID+".yaml"] = true
	}
	for _, dir := range []string{
		filepath.Join(a.runDir, "core-data", "providers"),
		a.cacheSubDir(),
		filepath.Join(a.dataDir, "sub_cache"),
	} {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".yaml") && !keep[e.Name()] {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
}

// restoreProviderCacheToTmpfs seeds core-data/providers from tmpfs cache (or flash reboot backup) on startup.
func (a *App) restoreProviderCacheToTmpfs() {
	dstDir := filepath.Join(a.runDir, "core-data", "providers")
	_ = os.MkdirAll(dstDir, 0o755)
	restored := 0
	for _, srcDir := range []string{a.cacheSubDir(), filepath.Join(a.dataDir, "sub_cache")} {
		entries, _ := os.ReadDir(srcDir)
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".yaml") {
				continue
			}
			dst := filepath.Join(dstDir, e.Name())
			if _, err := os.Stat(dst); err == nil {
				continue
			}
			b, err := os.ReadFile(filepath.Join(srcDir, e.Name()))
			if err == nil && len(b) > 10 {
				if os.WriteFile(dst, b, 0o600) == nil {
					restored++
				}
			}
		}
	}
	if restored > 0 {
		os.Stdout.WriteString(fmt.Sprintf("[mihomo] restored %d subscription caches to tmpfs\n", restored))
	}
}

// parseManualNodes converts structured Settings.ManualNodes into mihomo proxies without mutating raw links.
func parseManualNodes(list []config.ManualNode) (map[string]nodes.Proxy, []nodes.Proxy, map[string]config.ManualNode) {
	byName := map[string]nodes.Proxy{}
	meta := map[string]config.ManualNode{}
	ordered := make([]nodes.Proxy, 0, len(list))
	seen := map[string]bool{}
	for _, mn := range list {
		p, err := nodes.ParseShareLink(mn.RawURL)
		if err != nil {
			continue
		}
		name := strings.TrimSpace(mn.Name)
		if name == "" {
			name = fmt.Sprint(p["name"])
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		p["name"] = name
		byName[name] = p
		meta[name] = mn
		ordered = append(ordered, p)
	}
	sort.Slice(ordered, func(i, j int) bool { return fmt.Sprint(ordered[i]["name"]) < fmt.Sprint(ordered[j]["name"]) })
	return byName, ordered, meta
}

func sha256HexBytes(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}
