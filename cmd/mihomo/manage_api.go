package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/nodes"
)

func sanitizeGroupName(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", "")
	s = strings.ReplaceAll(s, "\r", "")
	runes := []rune(s)
	if len(runes) > 32 {
		s = string(runes[:32])
	}
	return s
}

// handleGroupUpsert creates or edits a proxy group (including regex filters).
// Supports rename with cascading reference updates across groups, rules, scene rules, rule providers, and default target.
func (a *App) handleGroupUpsert(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OldName       string   `json:"old_name"`
		Name          string   `json:"name"`
		Type          string   `json:"type"`
		Proxies       []string `json:"proxies"`
		Use           []string `json:"use"`
		Filter        string   `json:"filter"`
		ExcludeFilter string   `json:"exclude_filter"`
		URL           string   `json:"url"`
		Interval      int      `json:"interval"`
		Tolerance     int      `json:"tolerance"`
		BandwidthAuto bool     `json:"bandwidth_auto"`
		ClearUse      bool     `json:"clear_use,omitempty"` // from "挑成员": explicit selection overrides subscription `use`
	}
	if err := decodeJSON(r, 2<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	req.Name = sanitizeGroupName(req.Name)
	req.OldName = sanitizeGroupName(req.OldName)
	if req.Name == "" || req.Name == "DIRECT" || req.Name == "REJECT" || req.Name == "GLOBAL" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("分组名称无效"))
		return
	}
	if (req.OldName == "PROXY" || req.OldName == "AUTO-DELAY") && req.OldName != req.Name {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("内置分组 %s 不可改名，可编辑其类型、成员和订阅过滤", req.OldName))
		return
	}
	switch req.Type {
	case config.GroupTypeSelect, config.GroupTypeURLTest, config.GroupTypeFallback, config.GroupTypeLoadBal:
	default:
		req.Type = config.GroupTypeSelect
	}
	if req.Interval <= 0 {
		req.Interval = 180
	}

	a.mu.Lock()
	dup := false
	for _, g := range a.settings.Groups {
		if g.Name == req.Name && (req.OldName == "" || g.Name != req.OldName) {
			dup = true
			break
		}
	}
	if dup {
		a.mu.Unlock()
		writeErr(w, http.StatusBadRequest, fmt.Errorf("分组名称「%s」已存在", req.Name))
		return
	}
	spec := config.ProxyGroupSpec{
		Name:          req.Name,
		Type:          req.Type,
		Proxies:       appendStrOnce(nil, req.Proxies...),
		Use:           appendStrOnce(nil, req.Use...),
		Filter:        strings.TrimSpace(req.Filter),
		ExcludeFilter: strings.TrimSpace(req.ExcludeFilter),
		URL:           strings.TrimSpace(req.URL),
		Interval:      req.Interval,
		Tolerance:     req.Tolerance,
	}
	if req.ClearUse {
		spec.Use = nil
	}
	if req.OldName == "" {
		a.settings.Groups = append(a.settings.Groups, spec)
	} else {
		found := false
		for i := range a.settings.Groups {
			if a.settings.Groups[i].Name == req.OldName {
				a.settings.Groups[i] = spec
				found = true
				break
			}
		}
		if !found {
			a.settings.Groups = append(a.settings.Groups, spec)
		} else if req.OldName != req.Name {
			for i := range a.settings.Groups {
				if a.settings.Groups[i].Name == req.Name {
					continue
				}
				a.settings.Groups[i].Proxies = replaceStr(a.settings.Groups[i].Proxies, req.OldName, req.Name)
			}
			for i := range a.settings.Rules {
				if a.settings.Rules[i].Target == req.OldName {
					a.settings.Rules[i].Target = req.Name
				}
			}
			for i := range a.settings.SceneRules {
				if a.settings.SceneRules[i].Target == req.OldName {
					a.settings.SceneRules[i].Target = req.Name
				}
			}
			for i := range a.settings.RuleProviders {
				if a.settings.RuleProviders[i].Target == req.OldName {
					a.settings.RuleProviders[i].Target = req.Name
				}
				if a.settings.RuleProviders[i].DownloadVia == req.OldName {
					a.settings.RuleProviders[i].DownloadVia = req.Name
				}
			}
			for i := range a.settings.DevicePolicies {
				if a.settings.DevicePolicies[i].Target == req.OldName {
					a.settings.DevicePolicies[i].Target = req.Name
				}
			}
			if a.settings.DefaultTarget == req.OldName {
				a.settings.DefaultTarget = req.Name
			}
		}
	}
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	// Also flush stale Fake-IP mappings so devices pick up real-ip vs fake-ip transitions promptly.
	_ = a.client.FlushFakeIP(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleGroupDelete removes a user group (built-in PROXY / AUTO-DELAY are protected) and cleans references.
func (a *App) handleGroupDelete(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name string }
	if err := decodeJSON(r, 64<<10, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	name := sanitizeGroupName(req.Name)
	if name == "PROXY" || name == "AUTO-DELAY" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("内置主分组（PROXY / AUTO-DELAY）不可删除，仅可编辑；自建分组可随时删除"))
		return
	}
	a.mu.Lock()
	var next []config.ProxyGroupSpec
	found := false
	for _, g := range a.settings.Groups {
		if g.Name == name {
			found = true
			continue
		}
		g.Proxies = removeStr(g.Proxies, name)
		next = append(next, g)
	}
	if !found {
		a.mu.Unlock()
		writeErr(w, http.StatusNotFound, fmt.Errorf("分组不存在"))
		return
	}
	a.settings.Groups = next
	for i := range a.settings.Groups {
		if len(a.settings.Groups[i].Proxies) == 0 && len(a.settings.Groups[i].Use) == 0 {
			a.settings.Groups[i].Proxies = []string{"DIRECT"}
		}
	}
	for i := range a.settings.Rules {
		if a.settings.Rules[i].Target == name {
			a.settings.Rules[i].Target = "DIRECT"
		}
	}
	for i := range a.settings.SceneRules {
		if a.settings.SceneRules[i].Target == name {
			a.settings.SceneRules[i].Enabled = false
			a.settings.SceneRules[i].Target = "PROXY"
		}
	}
	for i := range a.settings.RuleProviders {
		if a.settings.RuleProviders[i].Target == name {
			a.settings.RuleProviders[i].Target = "PROXY"
		}
	}
	for i := range a.settings.DevicePolicies {
		if a.settings.DevicePolicies[i].Target == name {
			a.settings.DevicePolicies[i].Target = "PROXY"
		}
	}
	if a.settings.DefaultTarget == name {
		a.settings.DefaultTarget = "DIRECT"
	}
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	// Also flush stale Fake-IP mappings so devices pick up real-ip vs fake-ip transitions promptly.
	_ = a.client.FlushFakeIP(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleManualUpsert edits a manual node losslessly (preserving original share link parameters like flow/alpn/xhttp)
// and updates its display name and group memberships without clobbering group.Use.
func (a *App) handleManualUpsert(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OldName    string   `json:"old_name"`
		Links      string   `json:"links"`
		VlessLinks string   `json:"vless_links"`
		Name       string   `json:"name"`
		Groups     []string `json:"groups"`
		NewGroup   string   `json:"new_group"`
	}
	if err := decodeJSON(r, 2<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	rawLink := strings.TrimSpace(req.Links)
	if rawLink == "" {
		rawLink = strings.TrimSpace(req.VlessLinks)
	}
	// Take first valid share link when editing a single node.
	var firstRaw string
	var parsedProxy nodes.Proxy
	for _, field := range strings.Fields(rawLink) {
		if !strings.Contains(field, "://") {
			continue
		}
		if p, err := nodes.ParseShareLink(field); err == nil {
			firstRaw = field
			parsedProxy = p
			break
		}
	}
	if firstRaw == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("未解析到有效的节点分享链接"))
		return
	}
	newName := strings.TrimSpace(req.Name)
	if newName == "" {
		newName = strings.TrimSpace(fmt.Sprint(parsedProxy["name"]))
	}
	if newName == "" {
		newName = req.OldName
	}

	targetGroups := appendStrOnce(nil, req.Groups...)
	if ng := sanitizeGroupName(req.NewGroup); ng != "" {
		targetGroups = appendStrOnce(targetGroups, ng)
	}

	a.mu.Lock()
	// Check duplicate name against other manual nodes.
	for _, mn := range a.settings.ManualNodes {
		if mn.Name == newName && mn.Name != req.OldName {
			a.mu.Unlock()
			writeErr(w, http.StatusBadRequest, fmt.Errorf("已存在同名手动节点「%s」", newName))
			return
		}
	}
	updated := false
	for i := range a.settings.ManualNodes {
		if a.settings.ManualNodes[i].Name == req.OldName {
			a.settings.ManualNodes[i].Name = newName
			a.settings.ManualNodes[i].RawURL = firstRaw
			updated = true
			break
		}
	}
	if !updated {
		a.settings.ManualNodes = append(a.settings.ManualNodes, config.ManualNode{
			Name: newName, RawURL: firstRaw,
		})
	}

	wantSet := map[string]bool{}
	for _, tg := range targetGroups {
		wantSet[tg] = true
	}
	for gi := range a.settings.Groups {
		g := &a.settings.Groups[gi]
		if req.OldName != "" && req.OldName != newName {
			g.Proxies = removeStr(g.Proxies, req.OldName)
		}
		if wantSet[g.Name] {
			g.Proxies = appendStrOnce(removeStr(g.Proxies, "DIRECT"), newName)
		} else {
			g.Proxies = removeStr(g.Proxies, newName)
			if req.OldName != "" {
				g.Proxies = removeStr(g.Proxies, req.OldName)
			}
		}
		if len(g.Proxies) == 0 && len(g.Use) == 0 {
			g.Proxies = []string{"DIRECT"}
		}
	}
	for _, tg := range targetGroups {
		found := false
		for _, g := range a.settings.Groups {
			if g.Name == tg {
				found = true
				break
			}
		}
		if !found {
			a.settings.Groups = append(a.settings.Groups, config.ProxyGroupSpec{
				Name: sanitizeGroupName(tg), Type: config.GroupTypeSelect, Proxies: []string{newName},
			})
		}
	}
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": newName})
}

// handleSceneRulesGet / Save manage scenario-based routing.
func (a *App) handleSceneRulesGet(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "scene_rules": a.settings.SceneRules})
}

func (a *App) handleSceneRulesSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SceneRules []config.SceneRuleSpec `json:"scene_rules"`
	}
	if err := decodeJSON(r, 2<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.mu.Lock()
	a.settings.SceneRules = req.SceneRules
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	// Also flush stale Fake-IP mappings so devices pick up real-ip vs fake-ip transitions promptly.
	_ = a.client.FlushFakeIP(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleScenePresetSetup creates missing scene groups (下载加速 + PLAY-低延迟) or enables game-direct preset.
func (a *App) handleScenePresetSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Preset string `json:"preset"` // "play" (default) | "game"
	}
	if err := decodeJSON(r, 64<<10, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	a.mu.Lock()
	if req.Preset == "game" {
		found := false
		for i := range a.settings.SceneRules {
			if a.settings.SceneRules[i].ID == "scene-game-direct" {
				a.settings.SceneRules[i].Target = "DIRECT"
				a.settings.SceneRules[i].Enabled = true
				found = true
			}
		}
		if !found {
			for _, preset := range config.DefaultSceneRules() {
				if preset.ID == "scene-game-direct" {
					preset.Target = "DIRECT"
					preset.Enabled = true
					a.settings.SceneRules = append(a.settings.SceneRules, preset)
				}
			}
		}
		a.settings.Normalize()
		a.mu.Unlock()
		if err := a.saveCurrentSettings(); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		if err := a.applyEngine(ctx); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "preset": "game"})
		return
	}

	existing := map[string]bool{}
	for _, g := range a.settings.Groups {
		existing[g.Name] = true
	}
	if !existing["下载加速"] {
		a.settings.Groups = append(a.settings.Groups, config.ProxyGroupSpec{
			Name: "下载加速", Type: config.GroupTypeSelect, Proxies: []string{"PROXY"},
			URL: a.settings.DelayTestURL, Interval: 180,
		})
	}
	if !existing["PLAY-低延迟"] {
		a.settings.Groups = append(a.settings.Groups, config.ProxyGroupSpec{
			Name: "PLAY-低延迟", Type: config.GroupTypeURLTest,
			Use: []string{"all-providers"}, URL: "https://play-fe.googleapis.com/generate_204", Interval: 180, Tolerance: 50,
		})
	}
	for i := range a.settings.SceneRules {
		sc := &a.settings.SceneRules[i]
		if sc.ID == "scene-play-store" {
			sc.Target = "PLAY-低延迟"
			sc.Enabled = true
		}
		if sc.ID == "scene-play-download" {
			sc.Target = "下载加速"
			sc.Enabled = true
		}
	}
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	// Also flush stale Fake-IP mappings so devices pick up real-ip vs fake-ip transitions promptly.
	_ = a.client.FlushFakeIP(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func replaceStr(list []string, oldV, newV string) []string {
	out := make([]string, 0, len(list))
	seen := map[string]bool{}
	for _, x := range list {
		if x == oldV {
			x = newV
		}
		if x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

func (a *App) handleGroupsList(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "groups": a.settings.Groups})
}

func (a *App) handleDevicePoliciesGet(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"device_policies": a.settings.DevicePolicies,
	})
}

func (a *App) handleDevicePoliciesSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DevicePolicies []config.DevicePolicy `json:"device_policies"`
	}
	if err := decodeJSON(r, 2<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.mu.Lock()
	a.settings.DevicePolicies = req.DevicePolicies
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	// Also flush stale Fake-IP mappings so devices pick up real-ip vs fake-ip transitions promptly.
	_ = a.client.FlushFakeIP(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
