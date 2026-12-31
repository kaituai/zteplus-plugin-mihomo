package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

// mihomo does not expose the decoded entries of a remote rule-provider over its
// external controller: GET /providers/rules/{name} has no route, and the JSON
// marshaller omits `payload` for http/file providers. The curated upstream
// MetaCubeX/meta-rules-dat ships a plaintext `.list` sibling for every `.mrs`,
// so entry inspection reads that instead — zero new dependencies, and the count
// still cross-checks against the core's live ruleCount.

const (
	ruleListCacheTTL = 6 * time.Hour
	ruleListMaxBytes = 6 << 20 // 6 MiB per rule-set plaintext
	ruleListMaxLimit = 4000    // never return more entries than this per call
)

var ruleListMu sync.Mutex // serialise upstream fetches so one refresh cannot fan out

// listURLFor derives the plaintext sibling of a rule-set URL.
// Returns "" when the provider points at something we cannot map to plaintext.
func listURLFor(rawURL string) string {
	u := strings.TrimSpace(rawURL)
	lower := strings.ToLower(u)
	switch {
	case strings.HasSuffix(lower, ".mrs"):
		return u[:len(u)-4] + ".list"
	case strings.HasSuffix(lower, ".yaml"), strings.HasSuffix(lower, ".yml"),
		strings.HasSuffix(lower, ".list"), strings.HasSuffix(lower, ".txt"):
		return u
	}
	return ""
}

// ruleListPath is the tmpfs cache path for one provider's plaintext entries.
func (a *App) ruleListPath(id string) string {
	safe := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(id)
	return filepath.Join(a.cacheRuleDir(), "list", safe+".list")
}

// readRuleCache loads cached plaintext; requireFresh enforces the TTL.
func readRuleCache(path string, requireFresh bool) ([]string, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	if requireFresh && time.Since(fi.ModTime()) > ruleListCacheTTL {
		return nil, false
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) < 2 {
		return nil, false
	}
	return splitRuleEntries(b), true
}

// fetchViaLoopback downloads rawURL, optionally through the plugin's own
// loopback mixed listener so proxy-routed rule-sets work on restricted networks.
func (a *App) fetchViaLoopback(ctx context.Context, rawURL string, useProxy bool, max int64) ([]byte, error) {
	tr := &http.Transport{
		Proxy:               nil,
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: 10 * time.Second,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
	}
	if useProxy && a.httpPort > 0 {
		if pu, err := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", a.httpPort)); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	cl := &http.Client{Transport: tr, Timeout: 30 * time.Second}
	defer tr.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "clash.meta/1.19")
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, max))
}

// loadRuleList returns the plaintext entries of one provider, serving the fresh
// tmpfs cache when possible and downloading the `.list` sibling otherwise.
func (a *App) loadRuleList(ctx context.Context, spec config.RuleProviderSpec, force bool) ([]string, string, error) {
	src := listURLFor(spec.URL)
	if src == "" {
		return nil, "", fmt.Errorf("该规则集的数据源不是可解析的文本格式，无法列出条目")
	}
	path := a.ruleListPath(spec.ID)

	if !force {
		if e, ok := readRuleCache(path, true); ok {
			return e, path, nil
		}
	}

	ruleListMu.Lock()
	defer ruleListMu.Unlock()
	if !force {
		// Another request may have refreshed it while we waited on the lock.
		if e, ok := readRuleCache(path, true); ok {
			return e, path, nil
		}
	}

	viaProxy := spec.DownloadVia != "DIRECT"
	candidates := []string{src}
	if strings.Contains(src, "raw.githubusercontent.com") {
		// Try the accelerator first when the download itself cannot use a proxy.
		if viaProxy {
			candidates = []string{src, "https://gh-proxy.com/" + src}
		} else {
			candidates = []string{"https://gh-proxy.com/" + src, src}
		}
	}

	var lastErr error
	for _, candidate := range candidates {
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		body, err := a.fetchViaLoopback(cctx, candidate, viaProxy, ruleListMaxBytes)
		cancel()
		if err == nil && len(body) >= 2 {
			entries := splitRuleEntries(body)
			if len(entries) > 0 {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
					tmp := path + ".tmp"
					if os.WriteFile(tmp, body, 0o600) == nil {
						_ = os.Rename(tmp, path)
					}
				}
				return entries, path, nil
			}
			lastErr = fmt.Errorf("未解析到任何条目")
			continue
		}
		if err == nil {
			err = fmt.Errorf("空响应")
		}
		lastErr = err
	}

	if e, ok := readRuleCache(path, false); ok {
		return e, path, nil // stale cache beats a hard failure
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("规则集条目下载失败")
	}
	return nil, "", lastErr
}

func splitRuleEntries(b []byte) []string {
	out := make([]string, 0, 1024)
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// handleRuleProviderEntries serves GET /api/rule-provider/entries.
//
// Query: id (required), q, offset, limit, refresh=1.
func (a *App) handleRuleProviderEntries(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("缺少规则集 ID"))
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	refresh := r.URL.Query().Get("refresh") == "1"
	offset := queryInt(r, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	limit := queryInt(r, "limit", 200)
	if limit < 1 {
		limit = 1
	}
	if limit > ruleListMaxLimit {
		limit = ruleListMaxLimit
	}

	a.mu.RLock()
	var spec *config.RuleProviderSpec
	for i := range a.settings.RuleProviders {
		if a.settings.RuleProviders[i].ID == id {
			cp := a.settings.RuleProviders[i]
			spec = &cp
			break
		}
	}
	a.mu.RUnlock()
	if spec == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("未找到规则集"))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()

	entries, cachePath, err := a.loadRuleList(ctx, *spec, refresh)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}

	total := len(entries)
	if q != "" {
		filtered := make([]string, 0, 64)
		for _, e := range entries {
			if strings.Contains(strings.ToLower(e), q) {
				filtered = append(filtered, e)
			}
		}
		entries = filtered
		total = len(entries)
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}

	// Cross-check the live core count so a stale plaintext cache stays visible.
	liveCount := 0
	updatedAt := ""
	if raw, cerr := a.client.GetRulesProviders(ctx); cerr == nil {
		var doc struct {
			Providers map[string]struct {
				RuleCount int    `json:"ruleCount"`
				UpdatedAt string `json:"updatedAt"`
			} `json:"providers"`
		}
		if json.Unmarshal(raw, &doc) == nil {
			if p, ok := doc.Providers[id]; ok {
				liveCount = p.RuleCount
				updatedAt = p.UpdatedAt
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"provider": map[string]any{
			"id": spec.ID, "name": spec.Name, "url": spec.URL,
			"behavior": spec.Behavior, "target": spec.Target,
			"enabled": spec.Enabled, "custom": spec.Custom,
			"list_url": listURLFor(spec.URL),
		},
		"total":      total,
		"returned":   end - offset,
		"offset":     offset,
		"limit":      limit,
		"items":      entries[offset:end],
		"has_more":   end < total,
		"live_count": liveCount,
		"updated_at": updatedAt,
		"cache_file": cachePath,
	})
}

// handleRuleProvidersList is GET /api/rule-providers/list: the user's providers
// merged with the curated catalog, so the UI can offer 编辑 / 还原默认 / 重新添加.
func (a *App) handleRuleProvidersList(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	owned := append([]config.RuleProviderSpec(nil), a.settings.RuleProviders...)
	a.mu.RUnlock()

	catalog := config.RuleProviderCatalog()
	byID := map[string]config.RuleProviderSpec{}
	for _, c := range catalog {
		byID[c.ID] = c
	}

	out := make([]map[string]any, 0, len(owned)+len(catalog))
	seen := map[string]bool{}
	for _, rp := range owned {
		def, curated := byID[rp.ID]
		seen[rp.ID] = true
		out = append(out, map[string]any{
			"id": rp.ID, "name": rp.Name, "description": rp.Description,
			"url": rp.URL, "behavior": rp.Behavior, "target": rp.Target,
			"download_via": rp.DownloadVia, "enabled": rp.Enabled, "custom": rp.Custom,
			"curated": curated, "restorable": curated,
			"viewable": listURLFor(rp.URL) != "",
			"default":  def,
		})
	}
	for _, c := range catalog {
		if seen[c.ID] {
			continue
		}
		out = append(out, map[string]any{
			"id": c.ID, "name": c.Name, "description": c.Description,
			"url": c.URL, "behavior": c.Behavior, "target": c.Target,
			"download_via": c.DownloadVia, "enabled": false, "custom": false,
			"curated": true, "restorable": false,
			"viewable": listURLFor(c.URL) != "",
			"default":  c,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		ei, _ := out[i]["enabled"].(bool)
		ej, _ := out[j]["enabled"].(bool)
		return ei && !ej
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "providers": out})
}

// handleRuleProviderEdit implements POST /api/rule-provider/edit: change a
// provider's metadata and source. Upstream .mrs entries stay read-only by
// design; per-domain tweaks belong in custom rules, which outrank rule-sets.
func (a *App) handleRuleProviderEdit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
		// Pointers distinguish "field omitted" (enable toggle / target pill sends
		// only its own key) from "user cleared the field" (edit modal sends "").
		Name        *string `json:"name"`
		Description *string `json:"description"`
		URL         *string `json:"url"`
		Behavior    *string `json:"behavior"`
		Target      *string `json:"target"`
		DownloadVia *string `json:"download_via"`
		Enabled     *bool   `json:"enabled"`
	}
	if err := decodeJSON(r, 1<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("缺少规则集 ID"))
		return
	}
	newURL := ""
	if req.URL != nil {
		newURL = strings.TrimSpace(*req.URL)
		if newURL != "" && !strings.HasPrefix(newURL, "http://") && !strings.HasPrefix(newURL, "https://") {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("规则集链接须以 http:// 或 https:// 开头"))
			return
		}
	}
	behavior := ""
	if req.Behavior != nil {
		behavior = strings.TrimSpace(*req.Behavior)
		if behavior != "" && behavior != "domain" && behavior != "ipcidr" {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("规则类型仅支持 domain 或 ipcidr"))
			return
		}
	}

	a.mu.Lock()
	idx := -1
	for i := range a.settings.RuleProviders {
		if a.settings.RuleProviders[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		a.mu.Unlock()
		writeErr(w, http.StatusNotFound, fmt.Errorf("未找到规则集"))
		return
	}
	rp := a.settings.RuleProviders[idx]
	if req.Name != nil {
		if n := strings.TrimSpace(*req.Name); n != "" {
			rp.Name = n
		}
	}
	if req.Description != nil {
		rp.Description = strings.TrimSpace(*req.Description)
	}
	if req.URL != nil && newURL != "" {
		rp.URL = newURL
	}
	if req.Behavior != nil && behavior != "" {
		rp.Behavior = behavior
	}
	if req.Target != nil {
		if t := strings.TrimSpace(*req.Target); t != "" {
			rp.Target = t
		}
	}
	if req.DownloadVia != nil {
		if dv := strings.TrimSpace(*req.DownloadVia); dv != "" {
			rp.DownloadVia = dv
		}
	}
	if req.Enabled != nil {
		rp.Enabled = *req.Enabled
	}
	a.settings.RuleProviders[idx] = rp
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	// The plaintext cache is keyed by id but its content follows the URL.
	_ = os.Remove(a.ruleListPath(id))

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	if rp.Enabled {
		go func() {
			uCtx, uCancel := context.WithTimeout(context.Background(), 60*time.Second)
			_ = a.client.UpdateRuleProvider(uCtx, id)
			uCancel()
			a.syncRuleProvidersToCache()
		}()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "规则集设置已保存并热生效"})
}

// handleRuleProvidersReset implements POST /api/rule-providers/reset: restore a
// curated provider's source / behavior / description to shipped defaults while
// keeping the user's target group and enable state, so 还原 never reroutes traffic.
func (a *App) handleRuleProvidersReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r, 1<<16, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("缺少规则集 ID"))
		return
	}

	def := config.RuleProviderSpec{}
	found := false
	for _, c := range config.RuleProviderCatalog() {
		if c.ID == id {
			def = c
			found = true
			break
		}
	}
	if !found {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("该规则集为自定义添加，没有内置默认值可还原"))
		return
	}

	a.mu.Lock()
	idx := -1
	for i := range a.settings.RuleProviders {
		if a.settings.RuleProviders[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		a.mu.Unlock()
		writeErr(w, http.StatusNotFound, fmt.Errorf("未找到规则集"))
		return
	}
	cur := a.settings.RuleProviders[idx]
	def.Target = cur.Target
	def.DownloadVia = cur.DownloadVia
	def.Enabled = cur.Enabled
	a.settings.RuleProviders[idx] = def
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	_ = os.Remove(a.ruleListPath(id))

	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	go func() {
		uCtx, uCancel := context.WithTimeout(context.Background(), 60*time.Second)
		_ = a.client.UpdateRuleProvider(uCtx, id)
		uCancel()
		a.syncRuleProvidersToCache()
	}()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": fmt.Sprintf("已还原规则集「%s」的官方数据源与类型设置（走向分组与启用状态保持不变）", def.Name),
	})
}

// handleRuleProviderUpdate implements POST /api/rule-provider/update: refresh one
// provider instead of the whole library, and drop its plaintext cache.
func (a *App) handleRuleProviderUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r, 1<<16, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("缺少规则集 ID"))
		return
	}
	a.mu.RLock()
	enabled := false
	for _, rp := range a.settings.RuleProviders {
		if rp.ID == id {
			enabled = rp.Enabled
			break
		}
	}
	a.mu.RUnlock()
	if !enabled {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("请先启用该规则集再更新"))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 70*time.Second)
	defer cancel()
	if err := a.client.UpdateRuleProvider(ctx, id); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	a.syncRuleProvidersToCache()
	_ = os.Remove(a.ruleListPath(id))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "规则集已重新下载并生效"})
}

func queryInt(r *http.Request, key string, def int) int {
	v := strings.TrimSpace(r.URL.Query().Get(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}
