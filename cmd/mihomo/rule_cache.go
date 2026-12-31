package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// cacheRuleDir returns the tmpfs cache directory (${RPKG_RUNTIME_DIR}/cache/rule-providers).
// Per ZTEPlus RPKG v1 guidelines, regenerable caches live under ${RPKG_RUNTIME_DIR}/cache/
// so they persist across plugin restarts without wearing /Plugin flash and can be reclaimed by host OTA.
func (a *App) cacheRuleDir() string {
	return filepath.Join(a.runDir, "cache", "rule-providers")
}

// restoreRuleProvidersFromCache copies cached .mrs files from ${RPKG_RUNTIME_DIR}/cache/ (and cleans legacy flash rule_cache)
// into core-data/rule-providers so mihomo boots immediately without network stalls or flash wear.
func (a *App) restoreRuleProvidersFromCache() {
	dstDir := filepath.Join(a.runDir, "core-data", "rule-providers")
	_ = os.MkdirAll(dstDir, 0o755)

	// Migrate any legacy flash rule_cache files into tmpfs cache once, then remove legacy flash copies to reclaim /Plugin space.
	legacyFlashDir := filepath.Join(a.dataDir, "rule_cache")
	if entries, err := os.ReadDir(legacyFlashDir); err == nil && len(entries) > 0 {
		_ = os.MkdirAll(a.cacheRuleDir(), 0o755)
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".mrs") {
				continue
			}
			src := filepath.Join(legacyFlashDir, e.Name())
			if b, err := os.ReadFile(src); err == nil && len(b) >= 16 {
				_ = os.WriteFile(filepath.Join(a.cacheRuleDir(), e.Name()), b, 0o600)
			}
		}
		_ = os.RemoveAll(legacyFlashDir)
		fmt.Printf("[mihomo] migrated legacy flash rule_cache into tmpfs cache to protect /Plugin flash\n")
	}

	entries, _ := os.ReadDir(a.cacheRuleDir())
	n := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		isMRS := strings.HasSuffix(name, ".mrs")
		isCSList := strings.HasPrefix(name, "cs-") && (strings.HasSuffix(name, ".txt") || strings.HasSuffix(name, ".yaml"))
		if !isMRS && !isCSList {
			continue
		}
		b, err := os.ReadFile(filepath.Join(a.cacheRuleDir(), name))
		if err != nil || len(b) < 16 {
			continue
		}
		dst := filepath.Join(dstDir, name)
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if os.WriteFile(dst, b, 0o600) == nil {
			n++
		}
	}
	if n > 0 {
		fmt.Printf("[mihomo] restored %d rule-provider files from tmpfs cache\n", n)
	}
}

// syncRuleProvidersToCache mirrors downloaded .mrs files into ${RPKG_RUNTIME_DIR}/cache/rule-providers (tmpfs only, zero flash writes).
func (a *App) syncRuleProvidersToCache() {
	srcDir := filepath.Join(a.runDir, "core-data", "rule-providers")
	dstDir := a.cacheRuleDir()
	entries, _ := os.ReadDir(srcDir)
	if len(entries) == 0 {
		return
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".mrs") && !strings.HasPrefix(e.Name(), "cs-")) {
			continue
		}
		if strings.HasPrefix(e.Name(), "cs-") && !strings.HasSuffix(e.Name(), ".txt") && !strings.HasSuffix(e.Name(), ".yaml") && !strings.HasSuffix(e.Name(), ".mrs") {
			continue
		}
		src := filepath.Join(srcDir, e.Name())
		fi, err := os.Stat(src)
		if err != nil || fi.Size() < 2 || fi.Size() > 16<<20 {
			continue
		}
		dst := filepath.Join(dstDir, e.Name())
		if dfi, err := os.Stat(dst); err == nil && dfi.Size() == fi.Size() {
			continue
		}
		b, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		tmp := dst + ".tmp"
		if os.WriteFile(tmp, b, 0o600) == nil {
			_ = os.Rename(tmp, dst)
		}
	}
}
