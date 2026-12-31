package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

func (a *App) handleRuleProvidersGet(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	rps := a.settings.RuleProviders
	a.mu.RUnlock()
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	state := map[string]any{}
	if raw, err := a.client.GetRulesProviders(ctx); err == nil {
		var doc struct {
			Providers map[string]struct {
				Name        string `json:"name"`
				VehicleType string `json:"vehicleType"`
				RuleCount   int    `json:"ruleCount"`
				UpdatedAt   string `json:"updatedAt"`
			} `json:"providers"`
		}
		if json.Unmarshal(raw, &doc) == nil {
			for k, v := range doc.Providers {
				state[k] = map[string]any{"count": v.RuleCount, "updated_at": v.UpdatedAt, "type": v.VehicleType}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "rule_providers": rps, "provider_state": state})
}

func (a *App) handleRuleProvidersSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Providers []config.RuleProviderSpec `json:"providers"`
	}
	if err := decodeJSON(r, 2<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.mu.Lock()
	prev := map[string]config.RuleProviderSpec{}
	for _, p := range a.settings.RuleProviders {
		prev[p.ID] = p
	}
	merged := make([]config.RuleProviderSpec, 0, len(req.Providers))
	for _, p := range req.Providers {
		if old, ok := prev[p.ID]; ok {
			if p.URL == "" {
				p.URL = old.URL
			}
			if p.Name == "" {
				p.Name = old.Name
			}
			if p.Description == "" {
				p.Description = old.Description
			}
			if p.Behavior == "" {
				p.Behavior = old.Behavior
			}
			if p.DownloadVia == "" {
				p.DownloadVia = old.DownloadVia
			}
		}
		merged = append(merged, p)
	}
	a.settings.RuleProviders = merged
	a.settings.Normalize()
	rps := append([]config.RuleProviderSpec(nil), a.settings.RuleProviders...)
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	go func() {
		time.Sleep(500 * time.Millisecond)
		for _, p := range rps {
			if p.Enabled {
				uCtx, uCancel := context.WithTimeout(context.Background(), 45*time.Second)
				_ = a.client.UpdateRuleProvider(uCtx, p.ID)
				uCancel()
			}
		}
		a.syncRuleProvidersToCache()
	}()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleRuleProvidersPreset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Preset      string `json:"preset"`
		ClearCustom bool   `json:"clear_custom"`
	}
	if err := decodeJSON(r, 1<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	catalog := map[string]config.RuleProviderSpec{}
	for _, c := range config.RuleProviderCatalog() {
		catalog[c.ID] = c
	}
	enableSet := func(targets map[string]string, keepCustom []config.RuleProviderSpec) []config.RuleProviderSpec {
		out := []config.RuleProviderSpec{}
		ids := []string{"rs-gfw", "rs-oversea", "rs-ai", "rs-google", "rs-youtube", "rs-github", "rs-telegram", "rs-netflix", "rs-twitter", "rs-cn", "rs-bank-cn", "rs-ads"}
		for _, id := range ids {
			c := catalog[id]
			if tgt, on := targets[id]; on && tgt != "" {
				c.Enabled = true
				c.Target = tgt
			} else {
				c.Enabled = false
			}
			out = append(out, c)
		}
		for _, cu := range keepCustom {
			if cu.Custom {
				out = append(out, cu)
			}
		}
		return out
	}

	a.mu.Lock()
	existing := a.settings.RuleProviders
	switch req.Preset {
	case "cn-classic":
		a.settings.RuleProviders = enableSet(map[string]string{
			"rs-gfw": "PROXY", "rs-ai": "PROXY", "rs-cn": "DIRECT", "rs-bank-cn": "DIRECT",
		}, existing)
		a.settings.RulePolicyMode = "custom"
		a.settings.WhitelistMode = false
		a.settings.DefaultTarget = "DIRECT"
		if req.ClearCustom {
			a.settings.Rules = nil
		}
	case "cn-broad":
		a.settings.RuleProviders = enableSet(map[string]string{
			"rs-oversea": "PROXY", "rs-ai": "PROXY", "rs-cn": "DIRECT", "rs-bank-cn": "DIRECT",
		}, existing)
		a.settings.RulePolicyMode = "custom"
		a.settings.WhitelistMode = false
		a.settings.DefaultTarget = "DIRECT"
		if req.ClearCustom {
			a.settings.Rules = nil
		}
	case "reset":
		a.settings.RuleProviders = config.RuleProviderCatalog()
	default:
		a.mu.Unlock()
		writeErr(w, http.StatusBadRequest, fmt.Errorf("unknown preset %q", req.Preset))
		return
	}
	a.settings.Normalize()
	rps := append([]config.RuleProviderSpec(nil), a.settings.RuleProviders...)
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	errMsgs := make(chan string, 16)
	for _, p := range rps {
		if !p.Enabled {
			continue
		}
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			uCtx, uCancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer uCancel()
			if err := a.client.UpdateRuleProvider(uCtx, id); err != nil {
				errMsgs <- fmt.Sprintf("%s: %v", id, err)
			}
		}(p.ID)
	}
	wg.Wait()
	close(errMsgs)
	a.syncRuleProvidersToCache()
	var errs []string
	for e := range errMsgs {
		errs = append(errs, e)
	}
	msg := "规则库模板已应用，规则已下载并生效"
	if len(errs) > 0 {
		msg = fmt.Sprintf("规则库已保存（部分下载失败：%s，可稍后点「更新规则库」重试）", strings.Join(errs, "; "))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

func (a *App) handleRuleProvidersRefresh(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	rps := append([]config.RuleProviderSpec(nil), a.settings.RuleProviders...)
	a.mu.RUnlock()
	go func() {
		for _, p := range rps {
			if p.Enabled {
				uCtx, uCancel := context.WithTimeout(context.Background(), 60*time.Second)
				_ = a.client.UpdateRuleProvider(uCtx, p.ID)
				uCancel()
			}
		}
		a.syncRuleProvidersToCache()
	}()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleRulesGet(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{"rules": a.settings.Rules, "default_target": a.settings.DefaultTarget})
}

func (a *App) handleRulesSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Rules         []config.RuleItem `json:"rules"`
		DefaultTarget string            `json:"default_target"`
	}
	if err := decodeJSON(r, 4<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.mu.Lock()
	if req.Rules != nil {
		a.settings.Rules = req.Rules
	}
	if req.DefaultTarget != "" {
		a.settings.DefaultTarget = req.DefaultTarget
		if a.settings.RulePolicyMode == "outside" && (req.DefaultTarget == "DIRECT" || req.DefaultTarget == "REJECT") {
			a.settings.RulePolicyMode = "custom"
		}
	}
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleRulesAdd atomically prepends one or more rules to existing Settings.Rules (never clobbers existing rules)
// and optionally closes active connections matching the added host/IP so the new rule takes effect immediately.
func (a *App) handleRulesAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type        string            `json:"type"`
		Value       string            `json:"value"`
		Target      string            `json:"target"`
		Label       string            `json:"label"`
		Lines       string            `json:"lines"`
		Items       []config.RuleItem `json:"items"`
		CloseMatch  bool              `json:"close_match"`
		CloseConnID string            `json:"close_conn_id"`
	}
	if err := decodeJSON(r, 2<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		target = "DIRECT"
	}

	var added []config.RuleItem
	if len(req.Items) > 0 {
		for _, it := range req.Items {
			it.Value = strings.TrimSpace(it.Value)
			if it.Value == "" {
				continue
			}
			if it.Target == "" {
				it.Target = target
			}
			it.Enabled = true
			added = append(added, it)
		}
	} else if strings.TrimSpace(req.Value) != "" {
		t := strings.TrimSpace(req.Type)
		if t == "" {
			t = "suffix"
		}
		added = append(added, config.RuleItem{
			Type: t, Value: strings.TrimSpace(req.Value), Target: target, Enabled: true, Label: strings.TrimSpace(req.Label),
		})
	} else if strings.TrimSpace(req.Lines) != "" {
		a.mu.RLock()
		validTargets := map[string]bool{"DIRECT": true, "REJECT": true}
		for _, g := range a.settings.Groups {
			validTargets[g.Name] = true
		}
		a.mu.RUnlock()
		seen := map[string]bool{}
		for _, line := range strings.Split(req.Lines, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			t, val, lineTarget, ok := parseRuleBatchLine(line, req.Type, target, validTargets)
			if !ok {
				continue
			}
			key := t + "|" + strings.ToLower(val)
			if seen[key] {
				continue
			}
			seen[key] = true
			added = append(added, config.RuleItem{Type: t, Value: val, Target: lineTarget, Enabled: true, Label: strings.TrimSpace(req.Label)})
		}
	}

	if len(added) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("请提供至少一条有效的规则"))
		return
	}

	// Deduplicate against existing rules of the same (type, value): replace old duplicate at the top.
	addedKey := map[string]bool{}
	for _, it := range added {
		addedKey[it.Type+"|"+strings.ToLower(strings.TrimSpace(it.Value))] = true
	}

	a.mu.Lock()
	var kept []config.RuleItem
	for _, old := range a.settings.Rules {
		if addedKey[old.Type+"|"+strings.ToLower(strings.TrimSpace(old.Value))] {
			continue
		}
		kept = append(kept, old)
	}
	a.settings.Rules = append(added, kept...)
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if req.CloseConnID != "" {
		_ = a.client.CloseConnection(ctx, req.CloseConnID)
	} else if req.CloseMatch {
		a.closeConnectionsMatching(ctx, added)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "added": len(added)})
}

func (a *App) closeConnectionsMatching(ctx context.Context, items []config.RuleItem) {
	raw, err := a.client.ConnectionsRaw(ctx)
	if err != nil {
		return
	}
	var doc struct {
		Connections []struct {
			ID       string `json:"id"`
			Metadata struct {
				Host          string `json:"host"`
				DestinationIP string `json:"destinationIP"`
				SourceIP      string `json:"sourceIP"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return
	}
	for _, cn := range doc.Connections {
		host := strings.ToLower(cn.Metadata.Host)
		for _, it := range items {
			val := strings.ToLower(strings.TrimSuffix(it.Value, "/32"))
			hit := false
			switch it.Type {
			case "suffix":
				hit = host == val || strings.HasSuffix(host, "."+val)
			case "domain":
				hit = host == val
			case "ipc":
				hit = cn.Metadata.DestinationIP == val
			case "src-ipc":
				hit = cn.Metadata.SourceIP == val
			}
			if hit {
				_ = a.client.CloseConnection(ctx, cn.ID)
				break
			}
		}
	}
}

// parseRuleBatchLine parses both standard Clash rule lines (e.g. "- DOMAIN-SUFFIX,openai.com,PROXY" / "IP-CIDR,8.8.8.8/32,PROXY,no-resolve")
// and plain domains / URLs / CIDRs. If a Clash line carries a valid target group (or DIRECT/REJECT), it is honored automatically.
func parseRuleBatchLine(line, forcedType, fallbackTarget string, validTargets map[string]bool) (ruleType, value, target string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", "", false
	}
	// Strip inline comment and YAML list prefix ("- ").
	if hi := strings.Index(line, " #"); hi >= 0 {
		line = strings.TrimSpace(line[:hi])
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "- "))
	line = strings.Trim(line, `"'`)
	if line == "" {
		return "", "", "", false
	}

	target = fallbackTarget
	// Check for standard Clash comma-separated syntax first.
	if strings.Contains(line, ",") {
		parts := strings.Split(line, ",")
		if len(parts) >= 2 {
			kind := strings.ToUpper(strings.TrimSpace(parts[0]))
			val := strings.TrimSpace(parts[1])
			var mapped string
			switch kind {
			case "DOMAIN-SUFFIX":
				mapped = "suffix"
				val = strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(val, "*."), "+."))
			case "DOMAIN":
				mapped = "domain"
				val = strings.ToLower(strings.TrimPrefix(val, "*."))
			case "DOMAIN-KEYWORD":
				mapped = "keyword"
				val = strings.ToLower(val)
			case "DOMAIN-WILDCARD":
				mapped = "wildcard"
				val = strings.ToLower(val)
			case "IP-CIDR", "IP-CIDR6":
				mapped = "ipc"
			case "SRC-IP-CIDR":
				mapped = "src-ipc"
			}
			if mapped != "" && val != "" {
				if len(parts) >= 3 {
					cand := strings.TrimSpace(parts[2])
					if cand != "" && !strings.EqualFold(cand, "no-resolve") && validTargets[cand] {
						target = cand
					}
				}
				return mapped, val, target, true
			}
		}
	}

	t, val, good := parseRuleLine(line, forcedType)
	return t, val, target, good
}

func parseRuleLine(line, forcedType string) (string, string, bool) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", "", false
	}
	if forcedType == "keyword" {
		return "keyword", strings.ToLower(line), true
	}
	if forcedType == "src-ipc" || forcedType == "ipc" {
		return forcedType, strings.Fields(line)[0], true
	}
	if i := strings.Index(line, "://"); i >= 0 {
		line = line[i+3:]
	}
	firstTok := strings.Fields(line)[0]
	if _, _, err := net.ParseCIDR(firstTok); err == nil {
		return "ipc", firstTok, true
	}
	if ip := net.ParseIP(firstTok); ip != nil {
		if ip.To4() != nil {
			return "ipc", ip.String() + "/32", true
		}
		return "ipc", ip.String() + "/128", true
	}
	rest := line
	if i := strings.IndexAny(rest, ":/"); i >= 0 && !strings.Contains(rest[:minInt(i+1, len(rest))], "[") {
		rest = rest[:i]
	}
	rest = strings.TrimSuffix(rest, ".")
	lower := strings.ToLower(strings.TrimSpace(rest))
	if lower == "" || !strings.Contains(lower, ".") {
		return "", "", false
	}
	if forcedType == "domain" {
		return "domain", strings.TrimPrefix(lower, "*."), true
	}
	if strings.HasPrefix(lower, "*.") {
		return "suffix", strings.TrimPrefix(lower, "*."), true
	}
	if strings.ContainsAny(lower, "*?") || forcedType == "wildcard" {
		return "wildcard", lower, true
	}
	return "suffix", lower, true
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
