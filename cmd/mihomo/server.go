package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/engine"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/rules"
)

//go:embed web/*
var webAssets embed.FS

type benchJob struct {
	mu      sync.RWMutex
	Running bool               `json:"running"`
	Group   string             `json:"group,omitempty"`
	LastMsg string             `json:"message"`
	Results map[string]float64 `json:"results,omitempty"`
	Details map[string]string  `json:"details,omitempty"`
	Best    string             `json:"best,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()

	// Overview, mode switch, live traffic stream, rule diagnosis, runtime diagnostics
	mux.HandleFunc("GET /api/overview", a.handleOverview)
	mux.HandleFunc("GET /api/state", a.handleOverview) // alias for scripts/status.sh
	mux.HandleFunc("POST /api/mode", a.handleModeSwitch)
	mux.HandleFunc("GET /api/traffic", a.handleTrafficProxy)
	mux.HandleFunc("POST /api/diagnose", a.handleDiagnose)
	mux.HandleFunc("GET /api/system-status", a.handleSystemStatus)

	// Proxy groups & nodes
	mux.HandleFunc("GET /api/proxies", a.handleProxies)
	mux.HandleFunc("POST /api/group/select", a.handleGroupSelect)
	mux.HandleFunc("POST /api/group/delay", a.handleGroupDelay)
	mux.HandleFunc("POST /api/node/delay", a.handleNodeDelay)
	mux.HandleFunc("POST /api/groups/save", a.handleGroupsSave)
	mux.HandleFunc("POST /api/benchmark", a.handleBenchmark)
	mux.HandleFunc("GET /api/benchmark", a.handleBenchmarkGet)
	mux.HandleFunc("GET /api/exit-info", a.handleExitInfoGet)
	mux.HandleFunc("POST /api/exit-info/probe", a.handleExitInfoProbe)
	mux.HandleFunc("GET /api/groups", a.handleGroupsList)
	mux.HandleFunc("POST /api/groups/upsert", a.handleGroupUpsert)
	mux.HandleFunc("POST /api/groups/delete", a.handleGroupDelete)

	// Unified pool, subscriptions & manual nodes (all protocols)
	mux.HandleFunc("GET /api/providers", a.handleProviders)
	mux.HandleFunc("POST /api/providers/save", a.handleProvidersSave)
	mux.HandleFunc("POST /api/providers/update", a.handleProvidersUpdate)
	mux.HandleFunc("POST /api/providers/healthcheck", a.handleProvidersHealthcheck)
	mux.HandleFunc("GET /api/pool", a.handlePoolList)
	mux.HandleFunc("POST /api/pool/favorites", a.handleFavoritesSave)
	mux.HandleFunc("POST /api/pool/favorites/toggle", a.handleFavoritesToggle)
	mux.HandleFunc("POST /api/pool/delay", a.handlePoolDelayBatch)
	mux.HandleFunc("POST /api/pool/assign", a.handlePoolAssign)
	mux.HandleFunc("POST /api/pool/manual/add", a.handleManualAdd)
	mux.HandleFunc("POST /api/pool/manual/upsert", a.handleManualUpsert)
	mux.HandleFunc("POST /api/pool/manual/remove", a.handleManualRemove)

	// Rules, device policies, scenarios, remote MRS rule-providers & Fake-IP cache
	mux.HandleFunc("GET /api/rules", a.handleRulesGet)
	mux.HandleFunc("POST /api/rules/save", a.handleRulesSave)
	mux.HandleFunc("POST /api/rules/add", a.handleRulesAdd)
	mux.HandleFunc("GET /api/device-policies", a.handleDevicePoliciesGet)
	mux.HandleFunc("POST /api/device-policies/save", a.handleDevicePoliciesSave)
	mux.HandleFunc("POST /api/cache/fakeip/flush", a.handleFakeIPFlush)
	mux.HandleFunc("GET /api/scene-rules", a.handleSceneRulesGet)
	mux.HandleFunc("POST /api/scene-rules/save", a.handleSceneRulesSave)
	mux.HandleFunc("POST /api/scene-rules/setup", a.handleScenePresetSetup)
	mux.HandleFunc("GET /api/rule-providers", a.handleRuleProvidersGet)
	mux.HandleFunc("GET /api/rule-providers/list", a.handleRuleProvidersList)
	mux.HandleFunc("POST /api/rule-providers/save", a.handleRuleProvidersSave)
	mux.HandleFunc("POST /api/rule-providers/preset", a.handleRuleProvidersPreset)
	mux.HandleFunc("POST /api/rule-providers/refresh", a.handleRuleProvidersRefresh)
	mux.HandleFunc("POST /api/rule-providers/reset", a.handleRuleProvidersReset)
	mux.HandleFunc("GET /api/rule-provider/entries", a.handleRuleProviderEntries)
	mux.HandleFunc("POST /api/rule-provider/edit", a.handleRuleProviderEdit)
	mux.HandleFunc("POST /api/rule-provider/update", a.handleRuleProviderUpdate)
	mux.HandleFunc("GET /api/backup/overview", a.handleBackupOverview)
	mux.HandleFunc("POST /api/settings/reset", a.handleSettingsReset)

	// Live connections & core logs
	mux.HandleFunc("GET /api/connections", a.handleConnectionsWithRates)
	mux.HandleFunc("POST /api/connections/close", a.handleConnectionClose)
	mux.HandleFunc("POST /api/group/bandwidth-auto", a.handleGroupBandwidthAuto)
	mux.HandleFunc("GET /api/logs", a.handleLogsGet)
	mux.HandleFunc("POST /api/logs/clear", a.handleLogsClear)
	mux.HandleFunc("GET /api/logs/stream", a.handleLogsStream)

	// Settings, notifications, backup/restore & core version upgrade
	mux.HandleFunc("GET /api/core-version", a.handleCoreVersionGet)
	mux.HandleFunc("POST /api/core-version/check", a.handleCoreVersionCheck)
	mux.HandleFunc("POST /api/core-version/update", a.handleCoreVersionUpdate)
	mux.HandleFunc("POST /api/core-version/upload", a.handleCoreVersionUpload)
	mux.HandleFunc("POST /api/notify/test", a.handleNotifyTest)
	mux.HandleFunc("GET /api/core-settings", a.handleCoreSettings)
	mux.HandleFunc("POST /api/core-settings", a.handleCoreSettingsSave)
	mux.HandleFunc("GET /api/chain-proxies", a.handleChainProxiesGet)
	mux.HandleFunc("POST /api/chain-proxies/upsert", a.handleChainProxiesUpsert)
	mux.HandleFunc("POST /api/chain-proxies/delete", a.handleChainProxiesDelete)
	mux.HandleFunc("GET /api/rules/conflicts", a.handleRulesConflicts)
	mux.HandleFunc("GET /api/pool/health", a.handlePoolHealth)
	mux.HandleFunc("POST /api/pool/health/run", a.handlePoolHealthRun)
	mux.HandleFunc("POST /api/pool/health/clean", a.handlePoolHealthClean)
	mux.HandleFunc("GET /api/config/export", a.handleConfigExport)
	mux.HandleFunc("GET /api/settings/export", a.handleSettingsExport)
	mux.HandleFunc("POST /api/settings/import", a.handleSettingsImport)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" {
			path = "index.html"
		}
		b, err := webAssets.ReadFile("web/" + path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		switch {
		case strings.HasSuffix(path, ".css"):
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case strings.HasSuffix(path, ".js"):
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		case strings.HasSuffix(path, ".svg"):
			w.Header().Set("Content-Type", "image/svg+xml")
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		_, _ = w.Write(b)
	})
	return mux
}

func (a *App) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()

	pingErr := a.client.Ping(ctx)
	mainNow := ""
	effNode := ""
	if pingErr == nil {
		mainNow, _ = a.client.GetGroupNow(ctx, "PROXY")
		effNode = resolveChainNow(ctx, a.client, mainNow, map[string]bool{})
	}

	comp := rules.Compile(s)
	proxyConns, directConns, totalDown := connSummary(ctx, a.client)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              pingErr == nil,
		"core_mode":       s.CoreMode,
		"default_target":  s.DefaultTarget,
		"sniffer_enabled": s.SnifferEnabled,
		"reject_quic":     s.RejectQUIC,
		"main_now":        mainNow,
		"effective_node":  effNode,
		"proxy_conns":     proxyConns,
		"direct_conns":    directConns,
		"total_conns":     proxyConns + directConns,
		"total_down":      totalDown,
		"rule_count":      comp.RuleCount,
		"group_count":     len(s.Groups),
		"provider_count":  len(s.SubProviders),
		"manual_count":    len(s.ManualNodes),
		"lan_ip":          a.lanIP,
		"fakeip_cidr":     "198.18.0.0/15",
		"dns_port":        a.dnsPort,
		"redir_port":      a.redirPort,
		"build_id":        buildID,
		"lan_proxy_on":    s.LANProxyEnabled,
		"lan_proxy_port":  s.LANProxyPort,
	})
}

func (a *App) handleSystemStatus(w http.ResponseWriter, r *http.Request) {
	validUp, upOK := engine.ValidateUpstreamDNS(a.upstream, a.dnsPort, a.hostDNSPort)
	flashFree, _ := dirFreeBytes(a.dataDir)
	curPath := a.getMihomoPath()
	tmpFree, _ := dirFreeBytes(filepath.Dir(curPath))
	runFree, _ := dirFreeBytes(a.runDir)
	bestTmpFree := tmpFree
	if runFree > bestTmpFree {
		bestTmpFree = runFree
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                  true,
		"dns_listen":          fmt.Sprintf("127.0.0.1:%d", a.dnsPort),
		"redir_port":          a.redirPort,
		"web_listen":          fmt.Sprintf("127.0.0.1:%d", a.webPort),
		"fakeip_cidr":         "198.18.0.0/15",
		"lan_bridge":          a.lanBridge,
		"lan_ip":              a.lanIP,
		"upstream_dns_active": upOK,
		"upstream_dns":        validUp,
		"notify_enabled":      a.notify.Enabled(),
		"flash_free_bytes":    flashFree,
		"flash_floor_bytes":   flashFloorBytes,
		"tmp_free_bytes":      bestTmpFree,
		"run_free_bytes":      runFree,
		"companion_alloc_mb":  float64(mem.Alloc) / 1048576.0,
		"mihomo_path":         curPath,
	})
}

func resolveChainNow(ctx context.Context, c *engine.Client, group string, seen map[string]bool) string {
	if group == "" || group == "DIRECT" || group == "REJECT" || seen[group] {
		return group
	}
	seen[group] = true
	next, err := c.GetGroupNow(ctx, group)
	if err != nil || next == "" || next == group {
		return group
	}
	return resolveChainNow(ctx, c, next, seen)
}

func (a *App) handleTrafficProxy(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+a.client.Addr+"/traffic", nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if a.client.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+a.client.Secret)
	}
	tr := &http.Transport{Proxy: nil}
	defer tr.CloseIdleConnections()
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 4096)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if rerr != nil {
			return
		}
	}
}

// handleModeSwitch applies mode change via full applyEngine so Fake-IP filter, GLOBAL group, and iptables
// all stay consistent with rule / global / direct modes.
func (a *App) handleModeSwitch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	switch req.Mode {
	case config.CoreModeRule, config.CoreModeGlobal, config.CoreModeDirect:
	default:
		writeErr(w, http.StatusBadRequest, fmt.Errorf("mode must be rule, global or direct"))
		return
	}
	a.mu.Lock()
	a.settings.CoreMode = req.Mode
	a.mu.Unlock()
	a.saveCurrentSettings()

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	// Mode switch flips Fake-IP semantics (rule / global / direct); flush stale Fake-IP cache immediately.
	fCtx, fCancel := context.WithTimeout(context.Background(), 3*time.Second)
	_ = a.client.FlushFakeIP(fCtx)
	fCancel()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": req.Mode})
}

func (a *App) handleFakeIPFlush(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CloseConnections bool `json:"close_connections"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if err := a.client.FlushFakeIP(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if req.CloseConnections {
		_ = a.client.CloseAllConnections(ctx)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Fake-IP 缓存已清理，新规则将立即生效"})
}

func (a *App) handleDiagnose(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input string `json:"input"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Input) == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("请输入要测试的域名或 IP"))
		return
	}
	input := strings.TrimSpace(req.Input)
	// Strip scheme/path if user pasted a full URL.
	if i := strings.Index(input, "://"); i >= 0 {
		input = input[i+3:]
	}
	if i := strings.IndexAny(input, "/?"); i >= 0 {
		input = input[:i]
	}
	if host, _, err := splitHostPortSafe(input); err == nil && host != "" {
		input = host
	}

	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()

	diag := rules.DiagnoseDetailed(s, input)
	ruleText, target, fakeIP := diag.RuleText, diag.Target, diag.FakeIP

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	var dnsInfo string
	dnsFake := false
	if a.client.Ping(ctx) == nil && !looksLikeIP(input) {
		// Query our own mihomo DNS listener (127.0.0.1:dnsPort) to observe genuine Fake-IP vs Real-IP response,
		// including remote MRS rule-set matches!
		dnsInfo, dnsFake = queryLocalMihomoDNS(ctx, a.dnsPort, input)
		if dnsInfo == "" {
			if raw, err := a.client.QueryDNS(ctx, input); err == nil {
				dnsInfo, dnsFake = summarizeDNS(raw)
			}
		}
	}
	// If local rules didn't match explicitly, cross-check live DNS Fake-IP response to detect remote MRS rule-set hits.
	if !diag.Matched && s.CoreMode == config.CoreModeRule && !looksLikeIP(input) {
		enabledProxyRS := []string{}
		enabledDirectRS := []string{}
		for _, rp := range s.RuleProviders {
			if !rp.Enabled || rp.Behavior != "domain" {
				continue
			}
			if rp.Target == "DIRECT" || rp.Target == "REJECT" {
				enabledDirectRS = append(enabledDirectRS, rp.Name)
			} else {
				enabledProxyRS = append(enabledProxyRS, rp.Name+" → "+rp.Target)
			}
		}
		if dnsFake && (target == "DIRECT" || target == "REJECT") && len(enabledProxyRS) > 0 {
			ruleText = "命中远程规则库（MRS 代理规则集：" + strings.Join(enabledProxyRS, " / ") + "）"
			target = firstEnabledProxyRSTarget(s.RuleProviders)
			fakeIP = true
		} else if !dnsFake && target != "DIRECT" && target != "REJECT" && len(enabledDirectRS) > 0 {
			ruleText = "命中远程规则库（MRS 直连规则集：" + strings.Join(enabledDirectRS, " / ") + "）"
			target = "DIRECT"
			fakeIP = false
		}
	}

	chain := target
	var chainSteps []string
	if target != "DIRECT" && target != "REJECT" && a.client.Ping(ctx) == nil {
		cur := target
		seen := map[string]bool{}
		for cur != "" && cur != "DIRECT" && cur != "REJECT" && !seen[cur] && len(chainSteps) < 6 {
			seen[cur] = true
			chainSteps = append(chainSteps, cur)
			next, err := a.client.GetGroupNow(ctx, cur)
			if err != nil || next == "" {
				break
			}
			cur = next
		}
		if cur != "" {
			chain = cur
		} else if len(chainSteps) > 0 {
			chain = chainSteps[len(chainSteps)-1]
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"input":     input,
		"rule":      ruleText,
		"target":    target,
		"chain":     chainSteps,
		"exit_node": chain,
		"proxied":   target != "DIRECT" && target != "REJECT" && target != "",
		"rejected":  target == "REJECT",
		"fake_ip":   fakeIP || dnsFake,
		"dns_info":  dnsInfo,
	})
}

func queryLocalMihomoDNS(ctx context.Context, dnsPort int, domain string) (string, bool) {
	qCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	addr := fmt.Sprintf("127.0.0.1:%d", dnsPort)
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(dctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(dctx, "udp", addr)
		},
	}
	addrs, err := r.LookupIP(qCtx, "ip4", domain)
	if err != nil || len(addrs) == 0 {
		return "", false
	}
	var ips []string
	isFake := false
	for _, ip := range addrs {
		s := ip.String()
		ips = append(ips, s)
		if strings.HasPrefix(s, "198.18.") || strings.HasPrefix(s, "198.19.") {
			isFake = true
		}
	}
	if len(ips) > 4 {
		ips = ips[:4]
	}
	return strings.Join(ips, ", "), isFake
}

func firstEnabledProxyRSTarget(rps []config.RuleProviderSpec) string {
	for _, rp := range rps {
		if rp.Enabled && rp.Target != "DIRECT" && rp.Target != "REJECT" {
			return rp.Target
		}
	}
	return "PROXY"
}

func splitHostPortSafe(s string) (string, string, error) {
	if strings.Count(s, ":") == 1 && !strings.HasPrefix(s, "[") {
		parts := strings.SplitN(s, ":", 2)
		return parts[0], parts[1], nil
	}
	return s, "", nil
}

func looksLikeIP(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= '0' && c <= '9') || c == '.' || c == ':' {
			continue
		}
		return false
	}
	return len(s) > 0
}

func summarizeDNS(raw json.RawMessage) (string, bool) {
	var m struct {
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.Unmarshal(raw, &m); err != nil || len(m.Answer) == 0 {
		return "", false
	}
	var ips []string
	isFake := false
	for _, a := range m.Answer {
		if a.Type == 1 {
			ips = append(ips, a.Data)
			if strings.HasPrefix(a.Data, "198.18.") || strings.HasPrefix(a.Data, "198.19.") {
				isFake = true
			}
		}
	}
	if len(ips) > 4 {
		ips = ips[:4]
	}
	return strings.Join(ips, ", "), isFake
}

func (a *App) handleProxies(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	raw, err := a.client.ProxiesRaw(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	a.mu.RLock()
	groups := a.settings.Groups
	a.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"raw":         raw,
		"user_groups": groups,
	})
}

func (a *App) handleGroupSelect(w http.ResponseWriter, r *http.Request) {
	var req struct{ Group, Target string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Group == "" || req.Target == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("group and target are required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	if err := a.client.SelectProxy(ctx, req.Group, req.Target); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	a.mu.Lock()
	for i := range a.settings.Groups {
		if a.settings.Groups[i].Name == req.Group && a.settings.Groups[i].Type == config.GroupTypeSelect {
			prox := removeStr(a.settings.Groups[i].Proxies, req.Target)
			a.settings.Groups[i].Proxies = append([]string{req.Target}, prox...)
		}
	}
	a.mu.Unlock()
	a.saveCurrentSettings()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleGroupDelay(w http.ResponseWriter, r *http.Request) {
	var req struct{ Group string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Group == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("group is required"))
		return
	}
	a.mu.RLock()
	testURL := a.settings.DelayTestURL
	for _, g := range a.settings.Groups {
		if g.Name == req.Group && g.URL != "" {
			testURL = g.URL
			break
		}
	}
	a.mu.RUnlock()
	ctx, cancel := context.WithTimeout(r.Context(), delayTimeoutBudget(30, 5000))
	delays, err := a.boundedGroupDelay(ctx, req.Group, testURL, 5000)
	cancel()
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "delays": delays})
}

func (a *App) handleNodeDelay(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("name is required"))
		return
	}
	a.mu.RLock()
	testURL := a.settings.DelayTestURL
	a.mu.RUnlock()
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	d, err := a.client.ProxyDelay(ctx, req.Name, testURL, 5000)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "delay": 0, "timeout": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "delay": d})
}

func (a *App) handleGroupsSave(w http.ResponseWriter, r *http.Request) {
	var req struct{ Groups []config.ProxyGroupSpec }
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.mu.Lock()
	a.settings.Groups = req.Groups
	a.settings.Normalize()
	a.mu.Unlock()
	a.saveCurrentSettings()

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleBenchmarkGet(w http.ResponseWriter, r *http.Request) {
	a.benchJob.mu.RLock()
	defer a.benchJob.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"running": a.benchJob.Running,
		"group":   a.benchJob.Group,
		"message": a.benchJob.LastMsg,
		"results": a.benchJob.Results,
		"details": a.benchJob.Details,
		"best":    a.benchJob.Best,
	})
}

// handleBenchmark measures concrete nodes belonging to the requested group (expanding nested sub-groups).
func (a *App) handleBenchmark(w http.ResponseWriter, r *http.Request) {
	a.benchJob.mu.Lock()
	if a.benchJob.Running {
		a.benchJob.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "测速已在进行中"})
		return
	}
	var req struct {
		Group string   `json:"group"`
		Names []string `json:"names"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	var explicitNames []string
	for _, n := range req.Names {
		n = strings.TrimSpace(n)
		if n != "" {
			explicitNames = append(explicitNames, n)
		}
	}
	a.benchJob.Running = true
	a.benchJob.Group = req.Group
	a.benchJob.LastMsg = "正在筛选节点准备带宽测速…"
	a.benchJob.mu.Unlock()

	go func(groupName string, fixedNames []string) {
		defer func() {
			a.benchJob.mu.Lock()
			a.benchJob.Running = false
			a.benchJob.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()
		var candidates []string
		if len(fixedNames) > 0 {
			candidates = fixedNames
			if len(candidates) > 24 {
				candidates = candidates[:24]
			}
		} else {
			raw, err := a.client.ProxiesRaw(ctx)
			if err == nil {
				candidates = extractConcreteProxyNamesForGroup(raw, groupName)
			}
		}
		if len(candidates) == 0 {
			a.benchJob.mu.Lock()
			a.benchJob.LastMsg = "该分组下没有可测速的具体节点（请先添加订阅或手动节点）"
			a.benchJob.mu.Unlock()
			return
		}
		testURL := "https://dl.google.com/android/repository/platform-tools-latest-windows.zip"
		a.benchSlotMu.Lock()
		best, results, details, berr := a.client.BenchmarkThroughputDetailed(ctx, candidates, testURL)
		a.benchSlotMu.Unlock()
		a.benchJob.mu.Lock()
		// Replace Results/Details with fresh per-run values (merge across tested nodes only, and keep Best consistent with fresh run!)
		if a.benchJob.Results == nil {
			a.benchJob.Results = map[string]float64{}
		}
		if a.benchJob.Details == nil {
			a.benchJob.Details = map[string]string{}
		}
		for k, v := range results {
			a.benchJob.Results[k] = v
		}
		for k, v := range details {
			a.benchJob.Details[k] = v
		}
		a.benchJob.Best = best
		if berr != nil {
			a.benchJob.LastMsg = "带宽测速中断：" + berr.Error()
		} else if best != "" {
			a.benchJob.LastMsg = fmt.Sprintf("带宽测速完成（%s），最快：%s", groupLabelOrAll(groupName), best)
		} else {
			a.benchJob.LastMsg = "带宽测速完成，未获取到有效速率"
		}
		a.benchJob.mu.Unlock()
		a.persistBenchCache()
	}(strings.TrimSpace(req.Group), explicitNames)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已开始逐个实测节点下载带宽（独立测速通道，不影响当前出口）"})
}

func groupLabelOrAll(g string) string {
	if g == "" {
		return "全部节点"
	}
	return g
}

func isGroupOrSpecialType(t string) bool {
	switch strings.ToLower(t) {
	case "selector", "urltest", "url-test", "fallback", "loadbalance", "load-balance", "relay", "compatible", "pass", "pass-rule", "direct", "reject", "rejectdrop":
		return true
	}
	return false
}

func extractConcreteProxyNamesForGroup(raw json.RawMessage, groupName string) []string {
	var doc struct {
		Proxies map[string]struct {
			Type string   `json:"type"`
			All  []string `json:"all"`
		} `json:"proxies"`
	}
	_ = json.Unmarshal(raw, &doc)
	skipNames := map[string]bool{"DIRECT": true, "REJECT": true, "REJECT-DROP": true, "PASS": true, "PASS-RULE": true, "COMPATIBLE": true, "GLOBAL": true, engine.GroupSpeedBench: true}

	seen := map[string]bool{}
	var out []string
	var walk func(name string, depth int)
	walk = func(name string, depth int) {
		if depth > 6 || skipNames[name] || seen[name] {
			return
		}
		p, ok := doc.Proxies[name]
		if !ok {
			return
		}
		if isGroupOrSpecialType(p.Type) {
			seen[name] = true
			for _, child := range p.All {
				walk(child, depth+1)
			}
			return
		}
		seen[name] = true
		out = append(out, name)
	}

	if groupName != "" {
		if _, exists := doc.Proxies[groupName]; exists {
			walk(groupName, 0)
		}
	}
	if len(out) == 0 && groupName == "" {
		for name, p := range doc.Proxies {
			if skipNames[name] || isGroupOrSpecialType(p.Type) || seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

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
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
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
	a.saveCurrentSettings()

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
	_ = json.NewDecoder(r.Body).Decode(&req)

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
		a.settings.DefaultTarget = "DIRECT"
		if req.ClearCustom {
			a.settings.Rules = nil
		}
	case "cn-broad":
		a.settings.RuleProviders = enableSet(map[string]string{
			"rs-oversea": "PROXY", "rs-ai": "PROXY", "rs-cn": "DIRECT", "rs-bank-cn": "DIRECT",
		}, existing)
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
	a.saveCurrentSettings()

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
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.mu.Lock()
	if req.Rules != nil {
		a.settings.Rules = req.Rules
	}
	if req.DefaultTarget != "" {
		a.settings.DefaultTarget = req.DefaultTarget
	}
	a.settings.Normalize()
	a.mu.Unlock()
	a.saveCurrentSettings()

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
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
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
	a.saveCurrentSettings()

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

func (a *App) handleConnections(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	raw, err := a.client.ConnectionsRaw(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(raw)
}

func (a *App) handleConnectionClose(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID string }
	_ = json.NewDecoder(r.Body).Decode(&req)
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var err error
	if strings.TrimSpace(req.ID) == "" {
		err = a.client.CloseAllConnections(ctx)
	} else {
		err = a.client.CloseConnection(ctx, req.ID)
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleProviders(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	a.mu.RLock()
	providers := a.settings.SubProviders
	manuals := a.settings.ManualNodes
	a.mu.RUnlock()

	var coreProviders json.RawMessage
	if raw, err := a.client.ProvidersRaw(ctx); err == nil {
		coreProviders = raw
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":             true,
		"sub_providers":  providers,
		"manual_nodes":   manuals,
		"core_providers": coreProviders,
	})
}

func (a *App) handleProvidersSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Providers []config.SubProvider `json:"providers"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.mu.Lock()
	prev := map[string]config.SubProvider{}
	for _, p := range a.settings.SubProviders {
		prev[p.ID] = p
	}
	for i := range req.Providers {
		p := &req.Providers[i]
		// Preserve NodeCount from prior state unless URL changed, AND detect newly added subscriptions.
		if old, ok := prev[p.ID]; ok && old.URL == strings.TrimSpace(p.URL) {
			p.UpdatedAt = old.UpdatedAt
			p.NodeCount = old.NodeCount
			p.UploadBytes = old.UploadBytes
			p.DownloadBytes = old.DownloadBytes
			p.TotalBytes = old.TotalBytes
			p.ExpireAt = old.ExpireAt
			p.LastError = old.LastError
		}
	}
	a.settings.SubProviders = req.Providers
	a.settings.Normalize()
	subs := append([]config.SubProvider(nil), a.settings.SubProviders...)
	// Only trigger a synchronous reload + full subscription pull when membership/URLs actually changed;
	// simple tag edits or toggles already apply via applyEngine and pull only newly added/changed IDs below.
	var needPullIDs []string
	for _, sp := range subs {
		if !sp.Enabled || strings.TrimSpace(sp.URL) == "" {
			continue
		}
		old, existed := prev[sp.ID]
		if !existed || old.URL != sp.URL {
			needPullIDs = append(needPullIDs, sp.ID)
		}
	}
	a.mu.Unlock()
	a.cleanupDeletedSubCaches(subs)
	a.saveCurrentSettings()

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	err := a.applyEngine(ctx)
	cancel()
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}

	if len(needPullIDs) > 0 {
		go func(ids []string) {
			for _, id := range ids {
				a.refreshSubscriptions(id)
			}
		}(needPullIDs)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "pulling": len(needPullIDs)})
}

func (a *App) handleProvidersUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID string }
	_ = json.NewDecoder(r.Body).Decode(&req)
	id := strings.TrimSpace(req.ID)
	// Non-blocking guard so frontend double-clicks / retry loops never queue parallel refreshes.
	if !a.subRefreshMu.TryLock() {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "already_running": true, "message": "订阅拉取任务正在进行中，请稍候…"})
		return
	}
	a.subRefreshMu.Unlock()
	go func(id string) {
		a.refreshSubscriptions(id)
	}(id)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已开始拉取订阅（直连失败将自动尝试订阅更新通道），完成后自动热生效"})
}

func (a *App) handleProvidersHealthcheck(w http.ResponseWriter, r *http.Request) {
	var req struct{ ID string }
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.ID == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("id required"))
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = a.client.ProviderHealthcheck(ctx, req.ID)
	}()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleCoreSettings(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"sniffer_enabled":    a.settings.SnifferEnabled,
		"reject_quic":        a.settings.RejectQUIC,
		"default_target":     a.settings.DefaultTarget,
		"delay_test_url":     a.settings.DelayTestURL,
		"core_mirror_url":    a.settings.CoreMirrorURL,
		"notify_prefs":       a.settings.Notify,
		"notify_enabled":     a.notify.Enabled(),
		"tcp_concurrent":     a.settings.TCPConcurrent,
		"unified_delay":      a.settings.UnifiedDelay,
		"lan_proxy_enabled":  a.settings.LANProxyEnabled,
		"lan_proxy_port":     a.settings.LANProxyPort,
		"lan_proxy_user":     a.settings.LANProxyUser,
		"lan_proxy_has_pass": a.settings.LANProxyPass != "",
		"lan_ip":             a.lanIP,
		"sub_update_mode":    a.settings.SubUpdateMode,
		"sub_update_group":   a.settings.SubUpdateGroup,
		"build_id":           buildID,
	})
}

func (a *App) handleCoreSettingsSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SnifferEnabled    *bool               `json:"sniffer_enabled"`
		RejectQUIC        *bool               `json:"reject_quic"`
		DefaultTarget     string              `json:"default_target"`
		DelayTestURL      string              `json:"delay_test_url"`
		CoreMirrorURL     *string             `json:"core_mirror_url"`
		NotifyPrefs       *config.NotifyPrefs `json:"notify_prefs"`
		TCPConcurrent     *bool               `json:"tcp_concurrent"`
		UnifiedDelay      *bool               `json:"unified_delay"`
		LANProxyEnabled   *bool               `json:"lan_proxy_enabled"`
		LANProxyPort      *int                `json:"lan_proxy_port"`
		LANProxyUser      *string             `json:"lan_proxy_user"`
		LANProxyPass      *string             `json:"lan_proxy_pass"`
		ClearLANProxyAuth bool                `json:"clear_lan_proxy_auth"`
		SubUpdateMode     string              `json:"sub_update_mode"`
		SubUpdateGroup    string              `json:"sub_update_group"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	needReload := false
	a.mu.Lock()
	if req.SnifferEnabled != nil && a.settings.SnifferEnabled != *req.SnifferEnabled {
		a.settings.SnifferEnabled = *req.SnifferEnabled
		needReload = true
	}
	if req.RejectQUIC != nil && a.settings.RejectQUIC != *req.RejectQUIC {
		a.settings.RejectQUIC = *req.RejectQUIC
		needReload = true
	}
	if req.TCPConcurrent != nil && a.settings.TCPConcurrent != *req.TCPConcurrent {
		a.settings.TCPConcurrent = *req.TCPConcurrent
		needReload = true
	}
	if req.UnifiedDelay != nil && a.settings.UnifiedDelay != *req.UnifiedDelay {
		a.settings.UnifiedDelay = *req.UnifiedDelay
		needReload = true
	}
	if req.LANProxyEnabled != nil && a.settings.LANProxyEnabled != *req.LANProxyEnabled {
		a.settings.LANProxyEnabled = *req.LANProxyEnabled
		needReload = true
	}
	if req.LANProxyPort != nil && a.settings.LANProxyPort != *req.LANProxyPort {
		a.settings.LANProxyPort = *req.LANProxyPort
		needReload = true
	}
	if req.LANProxyUser != nil && a.settings.LANProxyUser != *req.LANProxyUser {
		a.settings.LANProxyUser = *req.LANProxyUser
		needReload = true
	}
	if req.ClearLANProxyAuth {
		a.settings.LANProxyUser = ""
		a.settings.LANProxyPass = ""
		needReload = true
	} else if req.LANProxyPass != nil && strings.TrimSpace(*req.LANProxyPass) != "" && a.settings.LANProxyPass != strings.TrimSpace(*req.LANProxyPass) {
		a.settings.LANProxyPass = strings.TrimSpace(*req.LANProxyPass)
		needReload = true
	}
	if strings.TrimSpace(req.DefaultTarget) != "" && a.settings.DefaultTarget != strings.TrimSpace(req.DefaultTarget) {
		a.settings.DefaultTarget = strings.TrimSpace(req.DefaultTarget)
		needReload = true
	}
	if strings.TrimSpace(req.DelayTestURL) != "" && a.settings.DelayTestURL != strings.TrimSpace(req.DelayTestURL) {
		a.settings.DelayTestURL = strings.TrimSpace(req.DelayTestURL)
		needReload = true
	}
	if req.SubUpdateMode != "" && a.settings.SubUpdateMode != req.SubUpdateMode {
		switch req.SubUpdateMode {
		case config.SubUpdateModeAuto, config.SubUpdateModeDirect, config.SubUpdateModeProxy:
			a.settings.SubUpdateMode = req.SubUpdateMode
		}
		// Only affects companion fetch preference; no core config reload required unless group target changed.
	}
	if strings.TrimSpace(req.SubUpdateGroup) != "" && a.settings.SubUpdateGroup != strings.TrimSpace(req.SubUpdateGroup) {
		a.settings.SubUpdateGroup = strings.TrimSpace(req.SubUpdateGroup)
		needReload = true
	}
	if req.CoreMirrorURL != nil {
		a.settings.CoreMirrorURL = strings.TrimSpace(*req.CoreMirrorURL)
	}
	if req.NotifyPrefs != nil {
		a.settings.Notify = *req.NotifyPrefs
	}
	a.settings.Normalize()
	a.mu.Unlock()
	a.saveCurrentSettings()

	if needReload {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := a.applyEngine(ctx); err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleConfigExport(w http.ResponseWriter, r *http.Request) {
	b, err := os.ReadFile(filepath.Join(a.runDir, "config.yaml"))
	if err != nil {
		if _, _, werr := a.writeConfigFile(); werr == nil {
			b, err = os.ReadFile(filepath.Join(a.runDir, "config.yaml"))
		}
	}
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="mihomo-config.yaml"`)
	_, _ = w.Write(b)
}

func (a *App) handleSettingsExport(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="mihomo-settings-backup.json"`)
	_, _ = w.Write(b)
}

func (a *App) handleSettingsImport(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	var imported config.Settings
	if err := json.Unmarshal(raw, &imported); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("JSON 格式错误：%w", err))
		return
	}
	if len(imported.Groups) == 0 && len(imported.Rules) == 0 && len(imported.DevicePolicies) == 0 && len(imported.SubProviders) == 0 && len(imported.ManualNodes) == 0 && strings.TrimSpace(imported.VlessLinks) == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("备份文件为空或不含有效配置"))
		return
	}
	imported.MigrateLegacy()
	imported.Normalize()

	a.mu.Lock()
	a.settings = imported
	subs := append([]config.SubProvider(nil), a.settings.SubProviders...)
	a.mu.Unlock()
	a.cleanupDeletedSubCaches(subs)
	a.saveCurrentSettings()

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if len(subs) > 0 {
		go a.refreshSubscriptions("")
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "配置备份已导入并热生效"})
}

func removeStr(list []string, s string) []string {
	var out []string
	for _, v := range list {
		if v != s {
			out = append(out, v)
		}
	}
	return out
}
