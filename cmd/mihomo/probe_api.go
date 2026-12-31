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

	"github.com/kaituai/zteplus-plugin-mihomo/internal/engine"
)

type exitJob struct {
	mu      sync.RWMutex
	Running bool                       `json:"running"`
	Group   string                     `json:"group,omitempty"`
	Message string                     `json:"message"`
	Results map[string]engine.ExitInfo `json:"results"`
}

// loadProbeCaches restores cached bandwidth & exit-IP results from tmpfs (${RPKG_RUNTIME_DIR}/cache/),
// so results survive both browser reloads and plugin hot-restarts without touching flash.
func (a *App) loadProbeCaches() {
	cacheDir := filepath.Join(a.runDir, "cache")
	if b, err := os.ReadFile(filepath.Join(cacheDir, "bench_cache.json")); err == nil {
		var saved struct {
			Results map[string]float64 `json:"results"`
			Details map[string]string  `json:"details"`
			Best    string             `json:"best"`
			Message string             `json:"message"`
		}
		if json.Unmarshal(b, &saved) == nil {
			a.benchJob.mu.Lock()
			if saved.Results != nil {
				a.benchJob.Results = saved.Results
			}
			if saved.Details != nil {
				a.benchJob.Details = saved.Details
			}
			a.benchJob.Best = saved.Best
			a.benchJob.LastMsg = saved.Message
			a.benchJob.mu.Unlock()
		}
	}
	if b, err := os.ReadFile(filepath.Join(cacheDir, "exit_cache.json")); err == nil {
		var saved map[string]engine.ExitInfo
		if json.Unmarshal(b, &saved) == nil && len(saved) > 0 {
			a.exitJob.mu.Lock()
			a.exitJob.Results = saved
			a.exitJob.mu.Unlock()
		}
	}
}

func (a *App) persistBenchCache() {
	a.benchJob.mu.RLock()
	payload, err := json.Marshal(map[string]any{
		"results": a.benchJob.Results,
		"details": a.benchJob.Details,
		"best":    a.benchJob.Best,
		"message": a.benchJob.LastMsg,
	})
	a.benchJob.mu.RUnlock()
	if err != nil {
		return
	}
	dst := filepath.Join(a.runDir, "cache", "bench_cache.json")
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	if os.WriteFile(dst+".tmp", payload, 0o600) == nil {
		_ = os.Rename(dst+".tmp", dst)
	}
}

func (a *App) persistExitCache() {
	a.exitJob.mu.RLock()
	payload, err := json.Marshal(a.exitJob.Results)
	a.exitJob.mu.RUnlock()
	if err != nil {
		return
	}
	dst := filepath.Join(a.runDir, "cache", "exit_cache.json")
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	if os.WriteFile(dst+".tmp", payload, 0o600) == nil {
		_ = os.Rename(dst+".tmp", dst)
	}
}

func (a *App) handleExitInfoGet(w http.ResponseWriter, r *http.Request) {
	a.exitJob.mu.RLock()
	defer a.exitJob.mu.RUnlock()
	res := a.exitJob.Results
	if res == nil {
		res = map[string]engine.ExitInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"running": a.exitJob.Running,
		"group":   a.exitJob.Group,
		"message": a.exitJob.Message,
		"results": res,
	})
}

func (a *App) handleExitInfoProbe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Group string   `json:"group"`
		Node  string   `json:"node"`
		Names []string `json:"names"`
	}
	if err := decodeJSON(r, 1<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	req.Node = strings.TrimSpace(req.Node)
	req.Group = strings.TrimSpace(req.Group)

	// Synchronous single-node exit IP probe (fast, ~1-3s).
	if req.Node != "" {
		a.benchSlotMu.Lock()
		ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
		info := a.client.ProbeNodeExitInfo(ctx, a.httpPort, req.Node)
		cancel()
		a.benchSlotMu.Unlock()

		a.exitJob.mu.Lock()
		if a.exitJob.Results == nil {
			a.exitJob.Results = map[string]engine.ExitInfo{}
		}
		a.exitJob.Results[req.Node] = info
		a.exitJob.mu.Unlock()
		a.persistExitCache()

		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": info})
		return
	}

	// Group / batch exit IP probe (background job so UI polls incrementally).
	a.exitJob.mu.Lock()
	if a.exitJob.Running {
		a.exitJob.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "落地 IP 探测正在进行中"})
		return
	}
	a.exitJob.Running = true
	a.exitJob.Group = req.Group
	a.exitJob.Message = "正在准备探测节点落地出口 IP…"
	if a.exitJob.Results == nil {
		a.exitJob.Results = map[string]engine.ExitInfo{}
	}
	a.exitJob.mu.Unlock()

	go func(groupName string, fixedNames []string) {
		defer func() {
			a.exitJob.mu.Lock()
			a.exitJob.Running = false
			a.exitJob.mu.Unlock()
			a.persistExitCache()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()
		var candidates []string
		if len(fixedNames) > 0 {
			candidates = fixedNames
			if len(candidates) > 32 {
				candidates = candidates[:32]
			}
		} else {
			raw, err := a.client.ProxiesRaw(ctx)
			if err == nil {
				candidates = extractConcreteProxyNamesForGroup(raw, groupName)
			}
		}
		if len(candidates) == 0 {
			a.exitJob.mu.Lock()
			a.exitJob.Message = "该分组下没有可探测的具体节点"
			a.exitJob.mu.Unlock()
			return
		}
		if len(candidates) > 16 && len(fixedNames) == 0 {
			candidates = candidates[:16]
		}
		okCount := 0
		for idx, name := range candidates {
			if ctx.Err() != nil {
				break
			}
			a.exitJob.mu.Lock()
			a.exitJob.Message = fmt.Sprintf("正在探测落地 IP（%d/%d）：%s", idx+1, len(candidates), name)
			a.exitJob.mu.Unlock()

			a.benchSlotMu.Lock()
			pCtx, pCancel := context.WithTimeout(ctx, 14*time.Second)
			info := a.client.ProbeNodeExitInfo(pCtx, a.httpPort, name)
			pCancel()
			a.benchSlotMu.Unlock()

			if info.Error == "" {
				okCount++
			}
			a.exitJob.mu.Lock()
			a.exitJob.Results[name] = info
			a.exitJob.mu.Unlock()
		}
		a.exitJob.mu.Lock()
		a.exitJob.Message = fmt.Sprintf("落地探测完成（%s）：成功 %d / %d 个节点", groupLabelOrAll(groupName), okCount, len(candidates))
		a.exitJob.mu.Unlock()
	}(req.Group, req.Names)

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已开始探测本组节点真实落地 IP 与地区（独立通道，不影响当前出口）"})
}
