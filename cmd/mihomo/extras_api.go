package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/engine"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/rules"
)

const buildID = "1.4.8-r84"

// ---- Chain Proxies (dialer-proxy virtual nodes) ----

func (a *App) handleChainProxiesGet(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	chains := append([]config.ChainProxySpec(nil), a.settings.ChainProxies...)
	groups := make([]string, 0, len(a.settings.Groups))
	for _, g := range a.settings.Groups {
		groups = append(groups, g.Name)
	}
	a.mu.RUnlock()
	entries, _ := a.computePoolEntries()
	poolNames := make([]string, 0, len(entries))
	for _, e := range entries {
		poolNames = append(poolNames, e.Name)
	}
	sort.Strings(poolNames)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"chains":     chains,
		"pool_nodes": poolNames,
		"groups":     groups,
	})
}

func (a *App) handleChainProxiesUpsert(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID      string   `json:"id"`
		Name    string   `json:"name"`
		Front   string   `json:"front"`
		Landing string   `json:"landing"`
		Groups  []string `json:"groups"`
		Enabled *bool    `json:"enabled"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Front = strings.TrimSpace(req.Front)
	req.Landing = strings.TrimSpace(req.Landing)
	if req.Name == "" || req.Front == "" || req.Landing == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("请填写链式名称，并指定前置中转与落地节点"))
		return
	}
	if req.Front == req.Name || req.Front == req.Landing {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("前置中转不能与链式名称或落地节点完全相同（避免自循环）"))
		return
	}

	entries, _ := a.computePoolEntries()
	poolSet := map[string]bool{}
	for _, e := range entries {
		poolSet[e.Name] = true
	}
	if !poolSet[req.Landing] {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("落地节点「%s」不在当前代理池中，请先从「统一代理池」确认该节点存在", req.Landing))
		return
	}

	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	item := config.ChainProxySpec{
		ID: strings.TrimSpace(req.ID), Name: req.Name, Front: req.Front,
		Landing: req.Landing, Groups: appendStrOnce(nil, req.Groups...), Enabled: enabled,
	}

	// Validate against snapshot under read lock only (never nest RLock inside Lock).
	a.mu.RLock()
	grpSet := map[string]bool{}
	for _, g := range a.settings.Groups {
		grpSet[g.Name] = true
	}
	edges := map[string][]string{}
	for _, ex := range a.settings.ChainProxies {
		if (item.ID != "" && ex.ID == item.ID) || ex.Name == req.Name {
			continue
		}
		edges[ex.Name] = append(edges[ex.Name], ex.Front)
	}
	a.mu.RUnlock()

	if grpSet[item.Name] || item.Name == "DIRECT" || item.Name == "REJECT" || item.Name == "GLOBAL" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("链式名称「%s」与现有分组或保留关键字重名", item.Name))
		return
	}
	if !grpSet[item.Front] && !poolSet[item.Front] {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("前置中转「%s」既不是有效分组也不是代理池中的节点", item.Front))
		return
	}
	edges[item.Name] = append(edges[item.Name], item.Front)
	for _, gname := range item.Groups {
		if gname == item.Front {
			writeErr(w, http.StatusBadRequest, fmt.Errorf("前置中转不能选择已挂载该链式节点的分组「%s」（会形成循环拨号）", gname))
			return
		}
	}
	var hasCycle func(cur string, seen map[string]bool) bool
	hasCycle = func(cur string, seen map[string]bool) bool {
		if seen[cur] {
			return true
		}
		seen[cur] = true
		for _, nxt := range edges[cur] {
			if hasCycle(nxt, seen) {
				return true
			}
		}
		delete(seen, cur)
		return false
	}
	if hasCycle(item.Name, map[string]bool{}) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("检测到前置中转形成链式循环引用（例如 A→B→A），请更换前置中转"))
		return
	}
	if item.ID == "" {
		item.ID = fmt.Sprintf("chain-%d", time.Now().UnixNano()%100000000)
	}

	// Mutate strictly inside write lock with no early returns and no nested RLock.
	a.mu.Lock()
	updated := false
	for i := range a.settings.ChainProxies {
		ex := &a.settings.ChainProxies[i]
		if ex.ID == item.ID || ex.Name == item.Name {
			if ex.Name != item.Name {
				for gi := range a.settings.Groups {
					a.settings.Groups[gi].Proxies = removeStr(a.settings.Groups[gi].Proxies, ex.Name)
				}
			}
			item.ID = ex.ID
			a.settings.ChainProxies[i] = item
			updated = true
			break
		}
	}
	if !updated {
		a.settings.ChainProxies = append(a.settings.ChainProxies, item)
	}
	a.settings.Normalize()
	a.mu.Unlock()

	a.saveCurrentSettings()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Errorf("链式节点已保存，但内核热重载未通过（请检查前置/落地配置）：%v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "item": item})
}

func (a *App) handleChainProxiesDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	req.ID = strings.TrimSpace(req.ID)
	req.Name = strings.TrimSpace(req.Name)
	if req.ID == "" && req.Name == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("请指定要删除的链式节点"))
		return
	}
	a.mu.Lock()
	var keep []config.ChainProxySpec
	rmNames := map[string]bool{}
	for _, cs := range a.settings.ChainProxies {
		if (req.ID != "" && cs.ID == req.ID) || (req.Name != "" && cs.Name == req.Name) {
			rmNames[cs.Name] = true
			continue
		}
		keep = append(keep, cs)
	}
	a.settings.ChainProxies = keep
	for gi := range a.settings.Groups {
		var next []string
		for _, m := range a.settings.Groups[gi].Proxies {
			if !rmNames[m] {
				next = append(next, m)
			}
		}
		a.settings.Groups[gi].Proxies = next
	}
	a.settings.Normalize()
	a.mu.Unlock()
	a.saveCurrentSettings()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- Rule Conflicts ----

func (a *App) handleRulesConflicts(w http.ResponseWriter, r *http.Request) {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	rep := rules.AnalyzeConflicts(s)
	writeJSON(w, http.StatusOK, rep)
}

// ---- Pool Health Check (duplicate fingerprint + timeout probe) ----

type poolHealthEntry struct {
	Name       string   `json:"name"`
	Type       string   `json:"type"`
	Server     string   `json:"server"`
	Port       string   `json:"port"`
	SourceType string   `json:"source_type"`
	SourceName string   `json:"source_name"`
	Groups     []string `json:"groups"`
	Fp         string   `json:"fp"`
	Delay      int      `json:"delay"`
	Tested     bool     `json:"tested"`
}

type poolHealthJob struct {
	mu        sync.Mutex        `json:"-"`
	Running   bool              `json:"running"`
	Message   string            `json:"message"`
	TestedAll bool              `json:"tested_all"`
	Entries   []poolHealthEntry `json:"entries"`
	At        string            `json:"at"`
	AtMs      int64             `json:"at_ms"`
}

func nodeIdentityFingerprint(p map[string]any) string {
	typ := strings.ToLower(strings.TrimSpace(fmt.Sprint(p["type"])))
	server := strings.ToLower(strings.TrimSpace(fmt.Sprint(p["server"])))
	port := strings.TrimSpace(fmt.Sprint(p["port"]))
	id := ""
	for _, k := range []string{"uuid", "password", "passwd", "username"} {
		if v, ok := p[k]; ok && v != nil && strings.TrimSpace(fmt.Sprint(v)) != "" {
			id += k + "=" + strings.TrimSpace(fmt.Sprint(v)) + ";"
		}
	}
	return typ + "|" + server + ":" + port + "|" + id
}

func (a *App) handlePoolHealth(w http.ResponseWriter, r *http.Request) {
	a.poolHealth.mu.Lock()
	defer a.poolHealth.mu.Unlock()
	entries := a.poolHealth.Entries
	if entries == nil {
		entries = []poolHealthEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": a.poolHealth.Running == false, "running": a.poolHealth.Running,
		"message": a.poolHealth.Message, "tested_all": a.poolHealth.TestedAll,
		"entries": entries, "at": a.poolHealth.At, "at_ms": a.poolHealth.AtMs,
	})
}

func (a *App) computePoolHealthEntries(testDelays bool) []poolHealthEntry {
	entries, _ := a.computePoolEntries()
	out := make([]poolHealthEntry, 0, len(entries))
	var testNames []string
	for _, e := range entries {
		he := poolHealthEntry{
			Name: e.Name, Type: e.Type, Server: e.Server, Port: e.Port,
			SourceType: e.SourceType, SourceName: e.SourceName,
			Groups: append([]string(nil), e.Groups...),
			Fp:     nodeIdentityFingerprint(e.Proxy),
		}
		out = append(out, he)
		testNames = append(testNames, e.Name)
	}
	if testDelays && len(testNames) > 0 {
		a.mu.RLock()
		testURL := a.settings.DelayTestURL
		a.mu.RUnlock()
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		// Direct bounded probes only — do NOT also fire mihomo's unbounded /group/BENCH-SPEED/delay call
		// (that endpoint spawns unthrottled goroutines for every node in the pool).
		res := map[string]int{}
		_ = engine.GroupSpeedBench
		// Also directly probe listed names (covers pool nodes even if BENCH-SPEED omitted any).
		const workers = 6
		jobs := make(chan string)
		var wg sync.WaitGroup
		wg.Add(workers)
		var resMu sync.Mutex
		for w := 0; w < workers; w++ {
			go func() {
				defer wg.Done()
				for name := range jobs {
					select {
					case globalDelaySem <- struct{}{}:
					case <-ctx.Done():
						continue
					}
					pctx, pcancel := context.WithTimeout(ctx, 8*time.Second)
					d, err := a.client.ProxyDelay(pctx, name, testURL, 5000)
					pcancel()
					<-globalDelaySem
					resMu.Lock()
					if err != nil {
						res[name] = 0
					} else {
						res[name] = d
					}
					resMu.Unlock()
				}
			}()
		}
		for _, n := range testNames {
			jobs <- n
		}
		close(jobs)
		wg.Wait()

		for i := range out {
			out[i].Tested = true
			out[i].Delay = res[out[i].Name]
		}
	}
	return out
}

func (a *App) handlePoolHealthRun(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TestDelays bool `json:"test_delays"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	a.poolHealth.mu.Lock()
	if a.poolHealth.Running {
		a.poolHealth.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "running": true, "message": "节点体检正在进行中"})
		return
	}
	a.poolHealth.Running = true
	a.poolHealth.Message = "正在整理代理池指纹并探测节点延迟…"
	a.poolHealth.mu.Unlock()

	go func(testD bool) {
		list := a.computePoolHealthEntries(testD)
		dupNodes := 0
		fpCount := map[string]int{}
		for _, it := range list {
			fpCount[it.Fp]++
		}
		for _, c := range fpCount {
			if c > 1 {
				dupNodes += c
			}
		}
		deadN := 0
		if testD {
			for _, it := range list {
				if it.Tested && it.Delay <= 0 {
					deadN++
				}
			}
		}
		a.poolHealth.mu.Lock()
		a.poolHealth.Running = false
		a.poolHealth.TestedAll = testD
		a.poolHealth.Entries = list
		a.poolHealth.At = time.Now().Format("15:04:05")
		a.poolHealth.AtMs = time.Now().UnixMilli()
		a.poolHealth.Message = fmt.Sprintf("体检完成：共 %d 条线路，重复冗余 %d 条，超时节点 %d 个", len(list), dupNodes, deadN)
		a.poolHealth.mu.Unlock()
	}(req.TestDelays)

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "running": true, "message": "已开始体检"})
}

// handlePoolHealthClean removes selected pool entries:
// - manual duplicates/dead manual nodes: deleted from ManualNodes (only if not referenced by kept groups? User explicitly confirms!)
// - subscription duplicates/dead sub nodes: removed from explicit group memberships (`Groups[].Proxies`).
func (a *App) handlePoolHealthClean(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Names            []string `json:"names"`
		DeleteManual     bool     `json:"delete_manual"`      // if true, also delete manual nodes from pool; otherwise only detach from groups
		DisableSubOrigin bool     `json:"disable_sub_origin"` // unused reserved flag
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Names) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("未选择要清理的节点"))
		return
	}
	entries, _ := a.computePoolEntries()
	rmSet := map[string]bool{}
	manualRm := map[string]bool{}
	for _, n := range req.Names {
		rmSet[strings.TrimSpace(n)] = true
	}
	for _, e := range entries {
		if rmSet[e.Name] && e.SourceType == "manual" && req.DeleteManual {
			manualRm[e.Name] = true
		}
	}

	a.mu.Lock()
	if len(manualRm) > 0 {
		var keepMN []config.ManualNode
		for _, mn := range a.settings.ManualNodes {
			if manualRm[mn.Name] {
				continue
			}
			keepMN = append(keepMN, mn)
		}
		a.settings.ManualNodes = keepMN
	}
	// Remove matching pool display keys from explicit group Proxies lists (and chain references).
	removedRefs := 0
	for gi := range a.settings.Groups {
		var next []string
		for _, m := range a.settings.Groups[gi].Proxies {
			if rmSet[m] || manualRm[m] {
				removedRefs++
				continue
			}
			next = append(next, m)
		}
		a.settings.Groups[gi].Proxies = next
	}
	// Drop chain specs whose landing node was deleted.
	var keepChains []config.ChainProxySpec
	for _, cs := range a.settings.ChainProxies {
		if manualRm[cs.Landing] || manualRm[cs.Name] {
			removedRefs++
			continue
		}
		keepChains = append(keepChains, cs)
	}
	a.settings.ChainProxies = keepChains
	a.settings.Normalize()
	a.mu.Unlock()
	a.saveCurrentSettings()

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	// Refresh cached health list immediately from settings without re-probing delays.
	fresh := a.computePoolHealthEntries(false)
	a.poolHealth.mu.Lock()
	a.poolHealth.Entries = fresh
	a.poolHealth.TestedAll = false
	a.poolHealth.mu.Unlock()
	a.poolHealth.mu.Unlock()

	log.Printf("pool health clean: removed %d group memberships, %d manual nodes deleted", removedRefs, len(manualRm))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "removed_refs": removedRefs, "deleted_manual": len(manualRm),
		"message": fmt.Sprintf("清理完成：已从各分组移出 %d 处引用，并删除 %d 个手动节点（订阅源本身保留，下次订阅刷新会自动更新线路）", removedRefs, len(manualRm)),
	})
}

// Ensure net.ParseIP reference stays used if helper extensions change.
var _ = net.ParseIP
