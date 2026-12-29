package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

// handleBackupOverview serves GET /api/backup/overview: what an export actually
// contains, how big it is, and how much room a restore needs — so the 配置备份
// tab reports real numbers instead of a static button row.
func (a *App) handleBackupOverview(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()

	enabledRules := 0
	for _, ru := range s.Rules {
		if ru.Enabled != false {
			enabledRules++
		}
	}
	enabledProviders := 0
	for _, p := range s.RuleProviders {
		if p.Enabled {
			enabledProviders++
		}
	}
	enabledScenes := 0
	for _, sc := range s.SceneRules {
		if sc.Enabled {
			enabledScenes++
		}
	}
	enabledDevices := 0
	for _, dp := range s.DevicePolicies {
		if dp.Enabled {
			enabledDevices++
		}
	}

	// settings.json is the actual backup payload stored on flash.
	settingsPath := filepath.Join(a.configDir, "settings.json")
	settingsBytes := int64(0)
	if fi, err := os.Stat(settingsPath); err == nil {
		settingsBytes = fi.Size()
	}

	// Regenerable MRS cache lives on tmpfs and is intentionally NOT backed up.
	cacheBytes, cacheFiles := dirFootprint(a.cacheRuleDir())

	flashFree, _ := dirFreeBytes(a.dataDir)

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	coreVer := ""
	if v, err := a.client.CoreVersion(ctx); err == nil {
		coreVer = v
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"counts": map[string]int{
			"groups":          len(s.Groups),
			"rules":           len(s.Rules),
			"scene_rules":     len(s.SceneRules),
			"device_policies": len(s.DevicePolicies),
			"rule_providers":  len(s.RuleProviders),
			"sub_providers":   len(s.SubProviders),
			"manual_nodes":    len(s.ManualNodes),
			"chain_proxies":   len(s.ChainProxies),
		},
		"enabled": map[string]int{
			"rules":           enabledRules,
			"scene_rules":     enabledScenes,
			"device_policies": enabledDevices,
			"rule_providers":  enabledProviders,
		},
		"default_target":   s.DefaultTarget,
		"core_mode":        s.CoreMode,
		"settings_path":    settingsPath,
		"settings_bytes":   settingsBytes,
		"cache_bytes":      cacheBytes,
		"cache_files":      cacheFiles,
		"flash_free_bytes": int64(flashFree),
		"core_version":     coreVer,
		"bundled_core":     a.bundledCoreVer,
		"generated_at":     time.Now().Format("2006-01-02 15:04:05"),
	})
}

// handleSettingsReset implements POST /api/settings/reset: wipe the user's
// proxy configuration back to the shipped defaults. Guarded by an explicit
// confirm token in the request body so a stray call cannot nuke a setup.
func (a *App) handleSettingsReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Confirm string `json:"confirm"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req)
	if strings.TrimSpace(req.Confirm) != "RESET-ALL-CONFIG" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("重置需要显式确认，请先导出备份"))
		return
	}

	a.mu.Lock()
	subs := append([]config.SubProvider(nil), a.settings.SubProviders...)
	// Notify prefs are operator settings, not proxy config: keep them.
	keepNotify := a.settings.Notify
	a.settings = config.Default()
	a.settings.Notify = keepNotify
	a.settings.Normalize()
	a.mu.Unlock()

	a.cleanupDeletedSubCaches(subs)
	a.saveCurrentSettings()

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "配置已重置为出厂默认并热生效"})
}

// dirFootprint sums bytes and counts regular files under a directory.
func dirFootprint(dir string) (int64, int) {
	var total int64
	var files int
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if fi, ierr := d.Info(); ierr == nil {
			total += fi.Size()
			files++
		}
		return nil
	})
	return total, files
}
