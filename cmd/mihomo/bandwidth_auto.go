package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

// bandwidthAutoJob tracks state of companion-driven throughput-aware auto-selection per group.
type bandwidthAutoJob struct {
	mu         sync.Mutex
	Running    bool               `json:"running"`
	Message    string             `json:"message"`
	UpdatedAt  string             `json:"updated_at"`
	Scores     map[string]float64 `json:"scores,omitempty"`
	lastSwitch map[string]time.Time
}

// measureGroupCandidates measures concrete leaf nodes reachable from a group (expanding nested groups)
// via the isolated BENCH-SPEED channel, returning map[leafNode]KB/s and current direct group.now.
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
	curNow := gp.Now
	seen := map[string]bool{}
	var leaves []string

	var collect func(name string, depth int)
	collect = func(name string, depth int) {
		if depth > 5 || seen[name] || len(leaves) >= maxN {
			return
		}
		p, ok := doc.Proxies[name]
		if !ok || name == "DIRECT" || name == "REJECT" {
			return
		}
		seen[name] = true
		if isGroupOrSpecialType(p.Type) {
			for _, c := range p.All {
				collect(c, depth+1)
			}
			return
		}
		leaves = append(leaves, name)
	}
	for _, m := range gp.All {
		collect(m, 0)
	}

	a.benchSlotMu.Lock()
	defer a.benchSlotMu.Unlock()
	for _, n := range leaves {
		if ctx.Err() != nil {
			break
		}
		pCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		kbps, perr := a.client.ProbeSingleThroughput(pCtx, a.httpPort, n)
		cancel()
		if perr != nil || kbps <= 0 {
			out[n] = 0
		} else {
			out[n] = kbps
		}
	}
	return out, curNow
}

func (a *App) runBandwidthAutoLoop(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(120 * time.Second):
	}
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.evaluateBandwidthAutoGroupsForce(ctx, false, "")
		}
	}
}

func (a *App) evaluateBandwidthAutoGroupsForce(ctx context.Context, force bool, onlyGroup string) {
	a.mu.RLock()
	var groups []config.ProxyGroupSpec
	mode := a.settings.CoreMode
	for _, g := range a.settings.Groups {
		if g.Type != config.GroupTypeSelect {
			continue
		}
		if onlyGroup != "" && g.Name == onlyGroup {
			groups = append(groups, g)
		} else if onlyGroup == "" && g.BandwidthAuto {
			groups = append(groups, g)
		}
	}
	a.mu.RUnlock()
	if len(groups) == 0 || mode == config.CoreModeDirect {
		return
	}

	a.bwAutoJob.mu.Lock()
	if a.bwAutoJob.Running {
		a.bwAutoJob.mu.Unlock()
		return
	}
	a.bwAutoJob.Running = true
	a.bwAutoJob.Message = "正在执行带宽感知自动优选…"
	if a.bwAutoJob.lastSwitch == nil {
		a.bwAutoJob.lastSwitch = map[string]time.Time{}
	}
	a.bwAutoJob.mu.Unlock()

	defer func() {
		a.bwAutoJob.mu.Lock()
		a.bwAutoJob.Running = false
		a.bwAutoJob.UpdatedAt = time.Now().Format("15:04:05")
		a.bwAutoJob.mu.Unlock()
	}()

	for _, g := range groups {
		if ctx.Err() != nil {
			return
		}
		scores, cur := a.measureGroupCandidates(ctx, g.Name, 8)
		if cur == "" || len(scores) == 0 {
			continue
		}

		bestNode := ""
		bestScore := 0.0
		for n, sc := range scores {
			if sc > bestScore {
				bestScore = sc
				bestNode = n
			}
		}
		if bestNode == "" || bestScore <= 0 {
			continue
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
		if force {
			if bestNode != cur {
				shouldSwitch = true
				reason = fmt.Sprintf("已锁定实测最快节点 %s (%.0f KB/s，原出口 %s)", bestNode, bestScore, cur)
			} else {
				reason = fmt.Sprintf("当前已是最快节点 %s (%.0f KB/s)", bestNode, bestScore)
				a.bwAutoJob.mu.Lock()
				a.bwAutoJob.Message = reason
				a.bwAutoJob.mu.Unlock()
			}
		} else {
			// Patrol mode: check current effective leaf throughput; only switch on failure or >2x gap with >=5min hold.
			probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			curLeaf, lerr := a.client.GetGroupNow(probeCtx, cur)
			cancel()
			if lerr != nil || curLeaf == "" {
				curLeaf = cur
			}
			curLeafScore, ok := scores[curLeaf]
			if !ok && curLeaf != cur {
				leafCtx, leafCancel := context.WithTimeout(ctx, 10*time.Second)
				a.benchSlotMu.Lock()
				lk, perr := a.client.ProbeSingleThroughput(leafCtx, a.httpPort, curLeaf)
				a.benchSlotMu.Unlock()
				leafCancel()
				if perr == nil {
					curLeafScore = lk
				}
			}
			if curLeafScore <= 0 {
				shouldSwitch = true
				reason = fmt.Sprintf("当前链路 %s 超时不可用，自动切至 %s (%.0f KB/s)", curLeaf, bestNode, bestScore)
			} else if bestNode != curLeaf && bestScore >= 2*curLeafScore && bestScore > 1.5*curLeafScore+100 && holdElapsed >= 5*time.Minute {
				shouldSwitch = true
				reason = fmt.Sprintf("当前链路 %s 带宽 %.0f KB/s 低于最快节点 %s (%.0f KB/s) 一半以上，自动切换", curLeaf, curLeafScore, bestNode, bestScore)
			} else {
				reason = fmt.Sprintf("巡检完成：当前链路 %s (%.0f KB/s) 状态正常", curLeaf, curLeafScore)
			}
		}

		if shouldSwitch {
			a.mu.Lock()
			for i := range a.settings.Groups {
				if a.settings.Groups[i].Name == g.Name {
					rest := removeStr(a.settings.Groups[i].Proxies, bestNode)
					if force {
						var concreteOnly []string
						for _, m := range rest {
							isGrp := false
							for _, og := range a.settings.Groups {
								if og.Name == m {
									isGrp = true
									break
								}
							}
							if !isGrp {
								concreteOnly = append(concreteOnly, m)
							}
						}
						rest = concreteOnly
					}
					a.settings.Groups[i].Proxies = append([]string{bestNode}, rest...)
				}
			}
			a.mu.Unlock()
			a.saveCurrentSettings()

			appCtx, appCancel := context.WithTimeout(ctx, 15*time.Second)
			appErr := a.applyEngine(appCtx)
			appCancel()

			selCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			err := a.client.SelectProxy(selCtx, g.Name, bestNode)
			cancel()
			if err == nil {
				a.mu.Lock()
				for i := range a.settings.Groups {
					if a.settings.Groups[i].Name == g.Name {
						a.settings.Groups[i].Proxies = append([]string{bestNode}, removeStr(a.settings.Groups[i].Proxies, bestNode)...)
					}
				}
				snap := a.settings
				a.mu.Unlock()
				_ = config.SaveUser(a.dataDir, snap)
				_, _, _ = a.writeConfigFile()

				log.Printf("[bw-auto] group %s switched from %s to %s: %s", g.Name, cur, bestNode, reason)
				a.bwAutoJob.mu.Lock()
				a.bwAutoJob.lastSwitch[g.Name] = time.Now()
				a.bwAutoJob.Message = reason
				a.bwAutoJob.mu.Unlock()
			} else {
				msg := "切换失败：" + err.Error()
				if appErr != nil {
					msg = "热重载失败：" + appErr.Error()
				}
				log.Printf("[bw-auto] switch failed for %s -> %s: %s", g.Name, bestNode, msg)
				a.bwAutoJob.mu.Lock()
				a.bwAutoJob.Message = msg
				a.bwAutoJob.mu.Unlock()
			}
		} else if reason != "" {
			a.bwAutoJob.mu.Lock()
			a.bwAutoJob.Message = reason
			a.bwAutoJob.mu.Unlock()
		}
	}
}

func (a *App) writeConfigFileOnly() error {
	_, _, err := a.writeConfigFile()
	return err
}

// handleGroupBandwidthAuto supports:
//   - {"group":"X", "action":"toggle"} -> toggles periodic bandwidth_auto flag & runs once when enabled
//   - {"group":"X", "action":"run"}    -> runs one-off bandwidth test & locks group X to fastest concrete node now
func (a *App) handleGroupBandwidthAuto(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Group  string `json:"group"`
		Action string `json:"action"`
		Run    bool   `json:"run"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	req.Group = strings.TrimSpace(req.Group)

	if req.Group != "" && req.Action == "toggle" {
		enabledNow := false
		a.mu.Lock()
		found := false
		for i := range a.settings.Groups {
			if a.settings.Groups[i].Name == req.Group {
				a.settings.Groups[i].BandwidthAuto = !a.settings.Groups[i].BandwidthAuto
				enabledNow = a.settings.Groups[i].BandwidthAuto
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
		if enabledNow {
			go a.evaluateBandwidthAutoGroupsForce(context.Background(), true, req.Group)
		}
	} else if req.Group != "" {
		go a.evaluateBandwidthAutoGroupsForce(context.Background(), true, req.Group)
	} else {
		go a.evaluateBandwidthAutoGroupsForce(context.Background(), false, "")
	}

	a.bwAutoJob.mu.Lock()
	defer a.bwAutoJob.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"running":    a.bwAutoJob.Running,
		"message":    a.bwAutoJob.Message,
		"updated_at": a.bwAutoJob.UpdatedAt,
		"scores":     a.bwAutoJob.Scores,
	})
}

func (a *App) applyEngineNoError() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = a.applyEngine(ctx)
}
