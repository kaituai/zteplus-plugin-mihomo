package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/rules"
)

// Recommended community proxy list presets (MetaCubeX/meta-rules-dat plaintext lists).
func communitySourcePresets() []map[string]any {
	base := "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/"
	return []map[string]any{
		{"id": "gfw", "name": "GFW 翻墙名单", "desc": "经典被墙域名列表，体量小、命中精准", "url": base + "gfw.list", "format": "text"},
		{"id": "geolocation-!cn", "name": "非中国大陆域名大全", "desc": "覆盖海外常见网站与流媒体的完整清单", "url": base + "geolocation-!cn.list", "format": "text"},
		{"id": "google", "name": "Google 全家桶", "desc": "Google 搜索、Gmail、Drive、Android 等", "url": base + "google.list", "format": "text"},
		{"id": "youtube", "name": "YouTube 视频", "desc": "YouTube 主站、CDN 与 API 域名", "url": base + "youtube.list", "format": "text"},
		{"id": "ai", "name": "海外 AI 工具合集", "desc": "ChatGPT、Claude、Gemini、Perplexity 等", "url": base + "category-ai-!cn.list", "format": "text"},
		{"id": "github", "name": "GitHub 开发服务", "desc": "GitHub 代码托管与开发资源域名", "url": base + "github.list", "format": "text"},
		{"id": "telegram", "name": "Telegram 电报", "desc": "Telegram 消息、推送与媒体域名", "url": base + "telegram.list", "format": "text"},
		{"id": "netflix", "name": "Netflix 流媒体", "desc": "Netflix 主站、CDN 与静态资源", "url": base + "netflix.list", "format": "text"},
	}
}

// GET /api/community-sources
func (a *App) handleCommunitySourcesGet(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	sources := append([]config.CommunitySourceSpec(nil), a.settings.CommunitySources...)
	builtinOff := a.settings.CommunityBuiltinOff
	a.mu.RUnlock()

	state := map[string]any{}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if raw, err := a.client.GetRulesProviders(ctx); err == nil {
		var doc struct {
			Providers map[string]struct {
				RuleCount int    `json:"ruleCount"`
				UpdatedAt string `json:"updatedAt"`
			} `json:"providers"`
		}
		if json.Unmarshal(raw, &doc) == nil {
			for _, s := range sources {
				if v, ok := doc.Providers[s.ID]; ok {
					state[s.ID] = map[string]any{"count": v.RuleCount, "updated_at": v.UpdatedAt}
				}
			}
			if v, ok := doc.Providers["cs-builtin"]; ok {
				state["cs-builtin"] = map[string]any{"count": v.RuleCount}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "sources": sources, "state": state,
		"builtin_off": builtinOff, "builtin_count": len(rules.BuiltinCommunityProxyDomains()),
	})
}

// GET /api/community-sources/presets
func (a *App) handleCommunitySourcesPresets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "presets": communitySourcePresets()})
}

// POST /api/community-sources/save — replace entire list (toggles, add/edit, delete, preset additions).
func (a *App) handleCommunitySourcesSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Sources []config.CommunitySourceSpec `json:"sources"`
	}
	if err := decodeJSON(r, 1<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	a.mu.Lock()
	a.settings.CommunitySources = req.Sources
	a.settings.Normalize()
	normalized := append([]config.CommunitySourceSpec(nil), a.settings.CommunitySources...)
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
	go func() {
		time.Sleep(600 * time.Millisecond)
		for _, s := range normalized {
			if !s.Enabled {
				continue
			}
			uCtx, uCancel := context.WithTimeout(context.Background(), 40*time.Second)
			_ = a.client.UpdateRuleProvider(uCtx, s.ID)
			uCancel()
		}
	}()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sources": normalized})
}

// POST /api/community-sources/batch-update — update all enabled sources (or subset of ids) concurrently.
func (a *App) handleCommunitySourcesBatchUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	_ = decodeJSON(r, 64<<10, &req)
	only := map[string]bool{}
	for _, id := range req.IDs {
		only[strings.TrimSpace(id)] = true
	}

	a.mu.RLock()
	var targets []config.CommunitySourceSpec
	for _, s := range a.settings.CommunitySources {
		if len(only) > 0 {
			if only[s.ID] {
				targets = append(targets, s)
			}
		} else if s.Enabled {
			targets = append(targets, s)
		}
	}
	a.mu.RUnlock()

	if len(targets) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "updated": 0, "total": 0, "message": "没有需要更新的已启用规则源"})
		return
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	errMu := sync.Mutex{}
	var errs []string
	updated := 0

	for _, s := range targets {
		wg.Add(1)
		go func(cs config.CommunitySourceSpec) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			uCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			err := a.client.UpdateRuleProvider(uCtx, cs.ID)
			if err != nil {
				// Fallback: download via loopback/mirror, write into core-data/rule-providers and re-trigger provider load.
				useProxy := cs.DownloadVia != "DIRECT"
				body, fErr := a.fetchViaLoopback(uCtx, cs.URL, useProxy, 8<<20)
				if fErr != nil && strings.Contains(cs.URL, "raw.githubusercontent.com") {
					body, fErr = a.fetchViaLoopback(uCtx, "https://gh-proxy.com/"+cs.URL, false, 8<<20)
				}
				if fErr == nil && len(body) >= 16 {
					err = a.injectCommunitySourceFile(uCtx, cs, body)
				} else if fErr != nil {
					err = fmt.Errorf("%v（回退拉取也失败：%v）", err, fErr)
				}
			}
			errMu.Lock()
			if err != nil {
				errs = append(errs, cs.Name+": "+err.Error())
			} else {
				updated++
			}
			errMu.Unlock()
		}(s)
	}
	wg.Wait()
	a.syncRuleProvidersToCache()

	msg := fmt.Sprintf("批量更新完成：成功 %d / %d 个规则源", updated, len(targets))
	if len(errs) > 0 {
		msg += "（部分失败，可稍后重试）"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": len(errs) == 0, "updated": updated, "total": len(targets), "errors": errs, "message": msg})
}

func (a *App) injectCommunitySourceFile(ctx context.Context, cs config.CommunitySourceSpec, body []byte) error {
	ext := ".txt"
	switch config.InferRuleListFormat(cs.URL, cs.Format) {
	case "yaml":
		ext = ".yaml"
	case "mrs":
		ext = ".mrs"
	}
	dir := filepath.Join(a.runDir, "core-data", "rule-providers")
	path := filepath.Join(dir, cs.ID+ext)
	tmp := path + ".cstmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	_ = a.client.UpdateRuleProvider(ctx, cs.ID)
	return nil
}

// POST /api/community-sources/test-fetch — verify URL reachability and count rules before adding.
func (a *App) handleCommunitySourcesTestFetch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL         string `json:"url"`
		DownloadVia string `json:"download_via"`
	}
	if err := decodeJSON(r, 64<<10, &req); err != nil || strings.TrimSpace(req.URL) == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("请提供规则源 URL"))
		return
	}
	u := strings.TrimSpace(req.URL)
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	body, err := a.fetchViaLoopback(ctx, u, req.DownloadVia == "PROXY", 8<<20)
	if err != nil && strings.Contains(u, "raw.githubusercontent.com") {
		body, err = a.fetchViaLoopback(ctx, "https://gh-proxy.com/"+u, false, 8<<20)
	}
	if err != nil {
		reason := err.Error()
		if strings.Contains(reason, "timeout") || strings.Contains(reason, "deadline exceeded") || strings.Contains(reason, "canceled") {
			reason = "连接超时，目标服务器响应过慢或当前网络无法直连该地址"
		} else if strings.Contains(reason, "no such host") {
			reason = "域名解析失败，请检查网址是否拼写正确"
		} else if strings.Contains(reason, "connection refused") {
			reason = "连接被拒绝，目标服务器未开放对应端口"
		} else if strings.HasPrefix(reason, "HTTP 404") {
			reason = "链接地址不存在（文件或路径找不到），请核对文件链接是否完整（如是否包含正确的仓库分支名）"
		} else if strings.HasPrefix(reason, "HTTP ") {
			code := strings.TrimPrefix(reason, "HTTP ")
			reason = "远程服务器返回错误状态（" + code + "），链接可能已失效、被限制访问或需要权限"
		}
		writeErr(w, http.StatusBadGateway, fmt.Errorf("拉取失败：%s", reason))
		return
	}
	format := config.InferRuleListFormat(u, "")
	if format == "mrs" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "format": "mrs", "bytes": len(body), "message": fmt.Sprintf("MRS 规则集下载成功（%.1f KB）", float64(len(body))/1024)})
		return
	}
	lines := strings.Split(string(body), "\n")
	count := 0
	htmlLike := false
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "payload:") {
			continue
		}
		if strings.HasPrefix(l, "<") {
			htmlLike = true
		}
		count++
	}
	if htmlLike || count == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("链接返回的内容不像规则列表（可能返回了网页而非纯文本规则），请确认粘贴的是规则文件的原始链接"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "format": format, "count": count, "bytes": len(body), "message": fmt.Sprintf("拉取成功，解析到 %d 条规则（%.1f KB）", count, float64(len(body))/1024)})
}
