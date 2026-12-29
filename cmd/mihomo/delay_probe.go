package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/engine"
)

// handlePoolDelayBatch probes specific pool node names with process-wide concurrency <= 6.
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
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	delays := a.probeDelaysBounded(ctx, req.Names, testURL, 5000)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "delays": delays, "tested": len(req.Names)})
}

type errString string

func (e errString) Error() string { return string(e) }

// Global delay-probe semaphore: mihomo's native /group/{name}/delay spawns one goroutine per member
// WITHOUT any concurrency cap, and companion previously fired requests for all groups simultaneously.
// With 2 subscriptions (~155 nodes) referenced by multiple groups, that meant 500+ simultaneous TLS/uTLS
// handshakes -> immediate cgroup OOM kill. All delay probes in companion now go through this 6-slot semaphore.
var globalDelaySem = make(chan struct{}, 6)

func isConcreteDelayType(tp string) bool {
	switch tp {
	case "Direct", "Reject", "Compatible", "Pass", "Selector", "URLTest", "Fallback", "LoadBalance", "Relay", "":
		return false
	}
	return true
}

// probeDelaysBounded probes a list of concrete node names with at most 6 in-flight requests process-wide.
// Returns map[name]delayMs (only positive successful measurements, matching mihomo's GroupDelay shape).
func (a *App) probeDelaysBounded(ctx context.Context, names []string, testURL string, timeoutMs int) map[string]int {
	out := map[string]int{}
	if len(names) == 0 {
		return out
	}
	if timeoutMs <= 0 {
		timeoutMs = 5000
	}
	// De-duplicate names.
	seen := map[string]bool{}
	var uniq []string
	for _, n := range names {
		if n == "" || n == "DIRECT" || n == "REJECT" || seen[n] {
			continue
		}
		seen[n] = true
		uniq = append(uniq, n)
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
			for name := range jobs {
				select {
				case globalDelaySem <- struct{}{}:
				case <-ctx.Done():
					continue
				}
				pctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMs+1500)*time.Millisecond)
				d, err := a.client.ProxyDelay(pctx, name, testURL, timeoutMs)
				cancel()
				<-globalDelaySem
				if err == nil && d > 0 {
					mu.Lock()
					out[name] = d
					mu.Unlock()
				}
			}
		}()
	}
	for _, n := range uniq {
		select {
		case jobs <- n:
		case <-ctx.Done():
			break
		}
	}
	close(jobs)
	wg.Wait()
	return out
}

// boundedGroupDelay resolves a group's concrete leaf members (expanding nested groups up to depth 5)
// and probes them through probeDelaysBounded instead of calling mihomo's unbounded /group/delay endpoint.
func (a *App) boundedGroupDelay(ctx context.Context, group, testURL string, timeoutMs int) (map[string]int, error) {
	raw, err := a.client.ProxiesRaw(ctx)
	if err != nil {
		// Fallback to native GroupDelay only if ProxiesRaw unavailable (unlikely once Ping succeeded).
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
		// `group` itself might be a single concrete node name.
		if _, single := doc.Proxies[group]; single && isConcreteDelayType(doc.Proxies[group].Type) {
			return a.probeDelaysBounded(ctx, []string{group}, testURL, timeoutMs), nil
		}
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
	if group == engine.GroupSpeedBench || gp.Type != "" {
		for _, m := range gp.All {
			walk(m, 0)
		}
	}
	return a.probeDelaysBounded(ctx, leaves, testURL, timeoutMs), nil
}
