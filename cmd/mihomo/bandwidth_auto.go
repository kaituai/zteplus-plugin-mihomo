package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

// bandwidthAutoJob tracks state of companion-driven throughput-aware auto-selection per group.
type bandwidthAutoJob struct {
	mu        sync.Mutex
	Running   bool               `json:"running"`
	Message   string             `json:"message"`
	UpdatedAt string             `json:"updated_at"`
	Scores    map[string]float64 `json:"scores,omitempty"`
	lastSwitch map[string]time.Time
}

// measureGroupCandidates measures up to maxN concrete nodes belonging to a group (or all matching filter)
// and returns per-node KB/s throughput plus live group now-selection.
func (a *App) measureGroupCandidates(ctx context.Context, groupName string, maxN int) (map[string]float64, string) {
	out := map[string]float64{}
	raw, err := a.client.ProxiesRaw(ctx)
	if err != nil {
		return out, ""
	}
	var doc struct {
		Proxies map[string]struct {
			Type string   `json:"type"`
			All  []string `json:"all"`
			Now  string   `json:"now"`
		} `json:"proxies"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return out, ""
	}
	gp, ok := doc.Proxies[groupName]
	if !ok {
		return out, ""
	}
	nowTarget := gp.Now
	seen := map[string]bool{}
	var list []string

	var collect func(name string, depth int)
	collect = func(name string, depth int) {
		if depth > 5 || seen[name] || len(list) >= maxN {
			return
		}
		p, ok := doc.Proxies[name]
		if !ok {
			return
		}
		if isGroupOrSpecialType(p.Type) {
			seen[name] = true
			for _, c := range p.All {
				collect(c, depth+1)
			}
			return
		}
		if name == "DIRECT" || name == "REJECT" {
			return
		}
		seen[name] = true
		list = append(list, name)
	}
	for _, m := range gp.All {
		collect(m, 0)
	}

	// Always measure current target first so comparison is fresh.
	ordered := []string{}
	if nowTarget != "" {
		if p, ok := doc.Proxies[nowTarget]; ok && !isGroupOrSpecialType(p.Type) {
			ordered = append(ordered, nowTarget)
		}
	}
	for _, n := range list {
		if n != nowTarget {
			ordered = append(ordered, n)
		}
	}

	a.benchSlotMu.Lock()
	defer a.benchSlotMu.Unlock()
	for _, n := range ordered {
		if ctx.Err() != nil {
			break
		}
		pCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		kbps, perr := a.client.ProbeSingleThroughput(pCtx, a.httpPort, n)
		cancel()
		if perr != nil || kbps <= 0 {
			out[n] = 0
		} else {
			out[n] = kbps
		}
	}
	return out, nowTarget
}

// runBandwidthAutoLoop periodically re-evaluates groups that have `bandwidth_auto: true` on a select group.
// Strategy ("宁稳勿跳、慢才换"):
//   - Minimum 5 minutes hold time between switches for the same group;
//   - Only switch when current selected node is dead (timeout / 0 KB/s), OR current throughput dropped below
//     60% of the best candidate AND best candidate is at least 2x faster than current.
func (a *App) runBandwidthAutoLoop(ctx context.Context) {
	// Wait for mihomo to settle.
	select {
	case <-ctx.Done():
		return
	case <-time.After(120 * time.Second):
	}
	a.bwAutoJob.mu.Lock()
	a.bwAutoJob.lastSwitch = map[string]time.Time{}
	a.bwAutoJob.mu.Unlock()

	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.evaluateBandwidthAutoGroups(ctx)
		}
	}
}

func (a *App) evaluateBandwidthAutoGroups(ctx context.Context) {
	a.evaluateBandwidthAutoGroupsForce(ctx, false)
}

func (a *App) evaluateBandwidthAutoGroupsForce(ctx context.Context, force bool) {
	a.mu.RLock()
	var enabledGroups []config.ProxyGroupSpec
	mode := a.settings.CoreMode
	for _, g := range a.settings.Groups {
		if g.BandwidthAuto && g.Type == config.GroupTypeSelect {
			enabledGroups = append(enabledGroups, g)
		}
	}
	a.mu.RUnlock()
	if len(enabledGroups) == 0 || mode == config.CoreModeDirect {
		return
	}

	a.bwAutoJob.mu.Lock()
	if a.bwAutoJob.Running {
		a.bwAutoJob.mu.Unlock()
		return
	}
	a.bwAutoJob.Running = true
	a.bwAutoJob.Message = "正在执行带宽感知自动优选…"
	a.bwAutoJob.mu.Unlock()

	defer func() {
		a.bwAutoJob.mu.Lock()
		a.bwAutoJob.Running = false
		a.bwAutoJob.UpdatedAt = time.Now().Format("15:04:05")
		a.bwAutoJob.mu.Unlock()
	}()

	for _, g := range enabledGroups {
		if ctx.Err() != nil {
			return
		}
		scores, cur := a.measureGroupCandidates(ctx, g.Name, 8)
		if cur == "" {
			continue
		}

		// If `cur` is another group name (nested selector), resolve effective node for delay/throughput sanity.
		curScore := scores[cur]
		bestNode := ""
		bestScore := 0.0
		for n, sc := range scores {
			if sc > bestScore {
				bestScore = sc
				bestNode = n
			}
		}

		a.bwAutoJob.mu.Lock()
		if a.bwAutoJob.Scores == nil {
			a.bwAutoJob.Scores = map[string]float64{}
		}
		a.bwAutoJob.Scores[g.Name+" → "+bestNode] = bestScore
		lastSw := a.bwAutoJob.lastSwitch[g.Name]
		holdElapsed := time.Since(lastSw)
		a.bwAutoJob.mu.Unlock()

		shouldSwitch := false
		reason := ""
		if force && bestScore > 0 && bestNode != "" {
			// Manual trigger: always lock group to the concrete fastest measured node right now.
			if bestNode != cur {
				shouldSwitch = true
				reason = fmt.Sprintf("手动带宽优选：已锁定实测最快节点 %s (%.0f KB/s，原出口 %s)", bestNode, bestScore, cur)
			} else {
				a.bwAutoJob.mu.Lock()
				a.bwAutoJob.Message = fmt.Sprintf("当前已是最快节点 %s (%.0f KB/s)", bestNode, bestScore)
				a.bwAutoJob.mu.Unlock()
			}
		} else if !force {
			// Background 10-min patrol: only switch on failure or >2x advantage with 5-min hold.
			// Expand nested group leaf score for fair comparison.
			curLeafScore := curScore
			curLeafName := cur
			if curLeafScore <= 0 {
				probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				leaf, leafErr := a.client.GetGroupNow(probeCtx, cur)
				cancel()
				if leafErr == nil && leaf != "" {
					curLeafName = leaf
					if ls, ok := scores[leaf]; ok {
						curLeafScore = ls
					} else {
						leafCtx, leafCancel := context.WithTimeout(ctx, 12*time.Second)
						a.benchSlotMu.Lock()
						lk, lerr := a.client.ProbeSingleThroughput(leafCtx, a.httpPort, leaf)
						a.benchSlotMu.Unlock()
						leafCancel()
						if lerr == nil {
							curLeafScore = lk
						}
					}
				}
			}
			if bestScore > 0 && bestNode != "" && bestNode != curLeafName {
				if curLeafScore <= 0 {
					shouldSwitch = true
					reason = fmt.Sprintf("当前节点 %s 不可用，自动切至高速节点 %s (%.0f KB/s)", curLeafName, bestNode, bestScore)
				} else if bestScore >= 2*curLeafScore && bestScore > 1.5*curLeafScore+100 && holdElapsed >= 5*time.Minute {
					shouldSwitch = true
					reason = fmt.Sprintf("当前节点 %s 带宽 %.0f KB/s 明显低于最快节点 %s (%.0f KB/s)，自动切换", curLeafName, curLeafScore, bestNode, bestScore)
				}
			}
		}

		if shouldSwitch {
			selCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			err := a.client.SelectProxy(selCtx, g.Name, bestNode)
			cancel()
			if err == nil {
				log.Printf("[bw-auto] group %s switched from %s to %s: %s", g.Name, cur, bestNode, reason)
				a.bwAutoJob.mu.Lock()
				if a.bwAutoJob.lastSwitch != nil {
					a.bwAutoJob.lastSwitch[g.Name] = time.Now()
				}
				a.bwAutoJob.Message = reason
				a.bwAutoJob.mu.Unlock()
				// Move bestNode to front of group.Proxies in settings too so config reloads preserve choice.
				a.mu.Lock()
				for i := range a.settings.Groups {
					if a.settings.Groups[i].Name == g.Name {
						a.settings.Groups[i].Proxies = append([]string{bestNode}, removeStr(a.settings.Groups[i].Proxies, bestNode)...)
					}
				}
				snap := a.settings
				a.mu.Unlock()
				_ = saveSettingsOnly(snap)
			}
		}
	}
}


// handleGroupBandwidthAuto toggles or triggers an immediate bandwidth-aware selection run for a group.
func (a *App) handleGroupBandwidthAuto(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Group string `json:"group"`
		Run   bool   `json:"run"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	req.Group = strings.TrimSpace(req.Group)

	if req.Group != "" && !req.Run {
		a.mu.Lock()
		found := false
		for i := range a.settings.Groups {
			if a.settings.Groups[i].Name == req.Group {
				a.settings.Groups[i].BandwidthAuto = !a.settings.Groups[i].BandwidthAuto
				req.Run = a.settings.Groups[i].BandwidthAuto
				found = true
			}
		}
		a.mu.Unlock()
		if !found {
			writeErr(w, http.StatusNotFound, fmt.Errorf("分组不存在"))
			return
		}
		a.saveCurrentSettings()
		a.applyEngineNoError()
	}

	go a.evaluateBandwidthAutoGroupsForce(context.Background(), true)

	a.bwAutoJob.mu.Lock()
	defer a.bwAutoJob.mu.Unlock()
	res := map[string]any{
		"ok":        true,
		"running":   a.bwAutoJob.Running,
		"message":   a.bwAutoJob.Message,
		"updated_at": a.bwAutoJob.UpdatedAt,
		"scores":    a.bwAutoJob.Scores,
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *App) applyEngineNoError() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = a.applyEngine(ctx)
}

// getGroupBandwidthAutoState returns map[groupName]bool of enabled bandwidth_auto flags.
func (a *App) getGroupBandwidthAutoState() map[string]bool {
	out := map[string]bool{}
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, g := range a.settings.Groups {
		if g.BandwidthAuto {
			out[g.Name] = true
		}
	}
	return out
}

var _ = sort.Strings
