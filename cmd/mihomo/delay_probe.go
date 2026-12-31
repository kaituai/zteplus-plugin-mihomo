package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Global delay-probe semaphore: mihomo's native /group/{name}/delay spawns one goroutine per member
// WITHOUT any concurrency cap. All delay probes in companion go through this bounded pool (6 concurrent).
var globalDelaySem = make(chan struct{}, 6)

func isConcreteDelayType(tp string) bool {
	switch tp {
	case "Direct", "Reject", "RejectDrop", "Compatible", "Pass", "PassRule", "Selector", "URLTest", "Fallback", "LoadBalance", "Relay", "":
		return false
	}
	return true
}

func delayTimeoutBudget(n int, perTimeoutMs int) time.Duration {
	if n < 1 {
		n = 1
	}
	batches := (n + 5) / 6
	sec := batches*(perTimeoutMs/1000+3) + 15
	if sec < 30 {
		sec = 30
	}
	if sec > 180 {
		sec = 180
	}
	return time.Duration(sec) * time.Second
}

// handlePoolDelayBatch probes specific pool node names with process-wide concurrency <= 6.
// IMPORTANT: every requested node name is present in the returned delays map (positive delay on success,
// 0 on timeout/failure) so the frontend never leaves nodes stuck on stale "未测速" badges.
func (a *App) handlePoolDelayBatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Names []string `json:"names"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Names) == 0 {
		writeErr(w, http.StatusBadRequest, errString("请提供要测速的节点列表"))
		return
	}
	a.mu.RLock()
	testURL := a.settings.DelayTestURL
	a.mu.RUnlock()
	ctx, cancel := context.WithTimeout(r.Context(), delayTimeoutBudget(len(req.Names), 5000))
	defer cancel()
	// Fast path: probe immediately; for any node that returns 0 (not found in kernel /proxies),
	// ensure the latest pool is materialized via one applyEngine sync and retry once (Issue #7 follow-up:
	// newly imported unassigned nodes were not in kernel /proxies before materialization fix).
	delays := a.probeDelaysBounded(ctx, req.Names, testURL, 5000)
	var missing []string
	for _, n := range req.Names {
		if d, ok := delays[n]; ok && d == 0 {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 && ctx.Err() == nil {
		if raw, err := a.client.ProxiesRaw(ctx); err == nil {
			missingInCore := false
			for _, n := range missing {
				if !strings.Contains(string(raw), `"`+n+`"`) {
					missingInCore = true
					break
				}
			}
			if missingInCore {
				syncCtx, syncCancel := context.WithTimeout(context.Background(), 20*time.Second)
				syncErr := a.applyEngine(syncCtx)
				syncCancel()
				if syncErr == nil && ctx.Err() == nil {
					retry := a.probeDelaysBounded(ctx, missing, testURL, 5000)
					for k, v := range retry {
						if v > 0 {
							delays[k] = v
						}
					}
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "delays": delays, "tested": len(req.Names)})
}

type errString string

func (e errString) Error() string { return string(e) }

func (a *App) probeDelaysBounded(ctx context.Context, names []string, testURL string, timeoutMs int) map[string]int {
	out := make(map[string]int, len(names))
	if len(names) == 0 {
		return out
	}
	if timeoutMs <= 0 {
		timeoutMs = 5000
	}
	seen := map[string]bool{}
	var uniq []string
	for _, n := range names {
		if n == "" || n == "REJECT" || seen[n] {
			continue
		}
		seen[n] = true
		uniq = append(uniq, n)
	}
	for _, n := range uniq {
		out[n] = 0 // default to timeout unless a positive delay is measured
	}

	jobs := make(chan string, len(uniq))
	var wg sync.WaitGroup
	var mu sync.Mutex
	workers := 6
	if len(uniq) < workers {
		workers = len(uniq)
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case name, ok := <-jobs:
					if !ok {
						return
					}
					select {
					case globalDelaySem <- struct{}{}:
					case <-ctx.Done():
						return
					}
					pctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs+2000)*time.Millisecond)
					d, err := a.client.ProxyDelay(pctx, name, testURL, timeoutMs)
					cancel()
					<-globalDelaySem
					mu.Lock()
					if err == nil && d > 0 {
						out[name] = d
					} else {
						out[name] = 0
					}
					mu.Unlock()
				}
			}
		}()
	}
	for _, n := range uniq {
		jobs <- n
	}
	close(jobs)
	wg.Wait()
	return out
}

// boundedGroupDelay resolves a group's concrete leaf members (expanding nested groups up to depth 5)
// and probes them through probeDelaysBounded. Returns a map containing EVERY leaf node (0 for timeouts).
func (a *App) boundedGroupDelay(ctx context.Context, group, testURL string, timeoutMs int) (map[string]int, error) {
	raw, err := a.client.ProxiesRaw(ctx)
	if err != nil {
		return a.client.GroupDelay(ctx, group, testURL, timeoutMs)
	}
	var doc struct {
		Proxies map[string]struct {
			Type string   `json:"type"`
			All  []string `json:"all"`
		} `json:"proxies"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return a.client.GroupDelay(ctx, group, testURL, timeoutMs)
	}
	gp, ok := doc.Proxies[group]
	if !ok {
		return map[string]int{}, nil
	}
	seen := map[string]bool{}
	var leaves []string
	var walk func(name string, depth int)
	walk = func(name string, depth int) {
		if depth > 5 || seen[name] {
			return
		}
		p, ok := doc.Proxies[name]
		if !ok {
			return
		}
		seen[name] = true
		if !isConcreteDelayType(p.Type) {
			for _, m := range p.All {
				walk(m, depth+1)
			}
			return
		}
		leaves = append(leaves, name)
	}
	for _, m := range gp.All {
		walk(m, 0)
	}
	return a.probeDelaysBounded(ctx, leaves, testURL, timeoutMs), nil
}
