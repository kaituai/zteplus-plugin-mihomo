package main

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/nodes"
)

type poolSnapshot struct {
	Entries       []poolEntry
	Materialized  map[string]nodes.Proxy
	CollisionKeys map[string]bool // subscription keys renamed on collision (disp != raw)
	SourceByKey   map[string]string
	GroupMembers  map[string][]string
}

// buildPoolSnapshot reads manual nodes and subscription YAML files ONCE and builds both UI entries
// and materialized proxy maps with identical canonical keys.
func (a *App) buildPoolSnapshot() poolSnapshot {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()

	manualMap, _, manualMeta := parseManualNodes(s.ManualNodes)
	provByName, provNames := a.loadProviderNodesFrom(s.SubProviders)

	rawNameCount := map[string]int{}
	for _, list := range provNames {
		for _, k := range list {
			rawNameCount[strings.SplitN(k, "::", 2)[1]]++
		}
	}
	for n := range manualMap {
		rawNameCount[n]++
	}

	entries := make([]poolEntry, 0, len(manualMap)+len(provByName))
	mat := make(map[string]nodes.Proxy, len(manualMap)+len(provByName))
	collisions := map[string]bool{}
	sourceByKey := map[string]string{}
	usedLabel := map[string]bool{}

	mNames := make([]string, 0, len(manualMap))
	for n := range manualMap {
		mNames = append(mNames, n)
	}
	sort.Strings(mNames)
	for _, n := range mNames {
		uniq := uniqueLabelFor(n, usedLabel)
		p := cloneNodeMap(manualMap[n])
		p["name"] = uniq
		mat[uniq] = p
		sourceByKey[uniq] = "manual"
		mm := manualMeta[n]
		entries = append(entries, poolEntry{
			ID: mm.ID, Key: uniq, Name: uniq, Display: uniq,
			Type: strings.ToUpper(fmt.Sprint(p["type"])), Server: fmt.Sprint(p["server"]), Port: fmt.Sprint(p["port"]),
			SourceType: "manual", SourceName: "手动节点", SourceID: "manual", Tag: "手动节点",
			RawURL: mm.RawURL, Proxy: p,
		})
	}

	for _, sp := range s.SubProviders {
		if !sp.Enabled {
			continue
		}
		sn := sp.Name
		if sn == "" {
			sn = sp.ID
		}
		keys := append([]string(nil), provNames[sp.ID]...)
		sort.Strings(keys)
		for _, k := range keys {
			p, ok := provByName[k]
			if !ok {
				continue
			}
			raw := strings.SplitN(k, "::", 2)[1]
			disp := raw
			if rawNameCount[raw] > 1 {
				disp = raw + " · " + sn
			}
			disp = uniqueLabelFor(disp, usedLabel)
			cp := cloneNodeMap(p)
			cp["name"] = disp
			mat[disp] = cp
			sourceByKey[disp] = sp.ID
			if disp != raw {
				collisions[disp] = true
			}
			entries = append(entries, poolEntry{
				Key: disp, Name: disp, Display: disp,
				Type: strings.ToUpper(fmt.Sprint(cp["type"])), Server: fmt.Sprint(cp["server"]), Port: fmt.Sprint(cp["port"]),
				SourceType: "sub", SourceName: sn, SourceID: sp.ID, Tag: sp.Tag, Proxy: cp,
			})
		}
	}

	gMembers := map[string][]string{}
	for _, g := range s.Groups {
		gMembers[g.Name] = append([]string(nil), g.Proxies...)
	}
	for i := range entries {
		e := &entries[i]
		for gname, list := range gMembers {
			for _, m := range list {
				if m == e.Key {
					e.Groups = append(e.Groups, gname)
					break
				}
			}
		}
	}
	return poolSnapshot{
		Entries:       entries,
		Materialized:  mat,
		CollisionKeys: collisions,
		SourceByKey:   sourceByKey,
		GroupMembers:  gMembers,
	}
}

// computePoolEntries delegates to buildPoolSnapshot so UI keys and config names are 100% identical
// without reading subscription files twice.
func (a *App) computePoolEntries() ([]poolEntry, map[string][]string) {
	snap := a.buildPoolSnapshot()
	return snap.Entries, snap.GroupMembers
}

// materializePoolProxies returns map[poolEntryKey]nodes.Proxy to materialize into top-level mihomo `proxies`.
func (a *App) materializePoolProxies() map[string]nodes.Proxy {
	return a.buildPoolSnapshot().Materialized
}

func uniqueLabelFor(base string, used map[string]bool) string {
	cand := base
	for i := 2; used[cand]; i++ {
		cand = fmt.Sprintf("%s #%d", base, i)
	}
	used[cand] = true
	return cand
}

func cloneNodeMap(in nodes.Proxy) nodes.Proxy {
	out := make(nodes.Proxy, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	sanitizeVMessProxyMap(out)
	return out
}

func sanitizeVMessProxyMap(p nodes.Proxy) {
	if strings.ToLower(strings.TrimSpace(fmt.Sprint(p["type"]))) != "vmess" {
		return
	}
	if (p["cipher"] == nil || strings.TrimSpace(fmt.Sprint(p["cipher"])) == "") && p["method"] != nil {
		p["cipher"] = p["method"]
	}
	delete(p, "method")
	if p["cipher"] != nil {
		c := strings.ToLower(strings.TrimSpace(fmt.Sprint(p["cipher"])))
		switch c {
		case "chacha20-ietf-poly1305", "chacha20", "chacha20poly1305":
			p["cipher"] = "chacha20-poly1305"
		case "aes128gcm", "aes-128":
			p["cipher"] = "aes-128-gcm"
		}
	}
	if v, ok := p["skip-cert-verify"]; ok {
		s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
		p["skip-cert-verify"] = (s == "true" || s == "1")
	}
}

func (a *App) handlePoolList(w http.ResponseWriter, r *http.Request) {
	entries, _ := a.computePoolEntries()
	a.mu.RLock()
	gnames := make([]string, 0, len(a.settings.Groups))
	for _, g := range a.settings.Groups {
		gnames = append(gnames, g.Name)
	}
	favs := append([]string(nil), a.settings.Favorites...)
	a.mu.RUnlock()
	if favs == nil {
		favs = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": entries, "groups": gnames, "favorites": favs})
}

// handleFavoritesSave replaces the favorite node list (names or pool keys; unmatched ones are pruned).
func (a *App) handleFavoritesSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Names []string `json:"names"`
	}
	if err := decodeJSON(r, 1<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	entries, _ := a.computePoolEntries()
	// Map both pool Key and raw display name -> canonical Key for stable matching across rename dedup.
	byName := map[string]bool{}
	for _, e := range entries {
		byName[e.Key] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, n := range req.Names {
		n = strings.TrimSpace(n)
		if n != "" && byName[n] && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if len(out) > 512 {
		out = out[:512]
	}
	a.mu.Lock()
	a.settings.Favorites = out
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "favorites": out, "count": len(out)})
}

func (a *App) handleFavoritesToggle(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}
	if err := decodeJSON(r, 1<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("节点名称不能为空"))
		return
	}
	a.mu.Lock()
	seen := map[string]bool{}
	var next []string
	wasPresent := false
	for _, f := range a.settings.Favorites {
		if f == name {
			wasPresent = true
			continue
		}
		if !seen[f] {
			seen[f] = true
			next = append(next, f)
		}
	}
	if !wasPresent {
		next = append(next, name)
	}
	a.settings.Favorites = next
	out := append([]string(nil), next...)
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "favorites": out, "favorited": !wasPresent})
}

// handlePoolAssign adds or removes explicit node memberships in a group WITHOUT clobbering group.Use subscriptions.
func (a *App) handlePoolAssign(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Names  []string `json:"names"`
		Name   string   `json:"name"`
		Group  string   `json:"group"`
		Action string   `json:"action"` // "add" | "remove"
	}
	if err := decodeJSON(r, 2<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	req.Group = sanitizeGroupName(req.Group)
	if req.Group == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("请指定策略组名称"))
		return
	}
	names := appendStrOnce(nil, req.Names...)
	if req.Name != "" {
		names = appendStrOnce(names, req.Name)
	}
	if len(names) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("请勾选至少一条线路"))
		return
	}
	if req.Action == "" {
		req.Action = "add"
	}

	a.mu.Lock()
	foundG := false
	for i := range a.settings.Groups {
		if a.settings.Groups[i].Name != req.Group {
			continue
		}
		foundG = true
		cur := a.settings.Groups[i].Proxies
		if req.Action == "add" {
			// Keep g.Use intact so explicit members and subscription providers coexist cleanly.
			cur = removeStr(cur, "DIRECT")
			cur = appendStrOnce(cur, names...)
			a.settings.Groups[i].Proxies = cur
		} else {
			rm := map[string]bool{}
			for _, n := range names {
				rm[n] = true
			}
			var next []string
			for _, x := range cur {
				if !rm[x] {
					next = append(next, x)
				}
			}
			a.settings.Groups[i].Proxies = next
			if len(next) == 0 && len(a.settings.Groups[i].Use) == 0 {
				a.settings.Groups[i].Proxies = []string{"DIRECT"}
			}
		}
	}
	if !foundG {
		if req.Action == "add" {
			a.settings.Groups = append(a.settings.Groups, config.ProxyGroupSpec{
				Name: req.Group, Type: config.GroupTypeSelect, Proxies: names,
			})
		} else {
			a.mu.Unlock()
			writeErr(w, http.StatusBadRequest, fmt.Errorf("策略组 %s 不存在", req.Group))
			return
		}
	}
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	msg := fmt.Sprintf("已将 %d 条线路加入 %s", len(names), req.Group)
	if req.Action != "add" {
		msg = fmt.Sprintf("已从 %s 移出 %d 条线路", req.Group, len(names))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg})
}

// handleManualAdd parses any supported share links (vless/vmess/ss/trojan/hy2/tuic/socks5/http),
// stores raw links losslessly in Settings.ManualNodes, and attaches to chosen groups without clobbering g.Use.
func (a *App) handleManualAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Links      string   `json:"links"`
		VlessLinks string   `json:"vless_links"`
		Groups     []string `json:"groups"`
		NewGroup   string   `json:"new_group"`
	}
	if err := decodeJSON(r, 2<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	rawInput := strings.TrimSpace(req.Links)
	if rawInput == "" {
		rawInput = strings.TrimSpace(req.VlessLinks)
	}
	var addedNodes []config.ManualNode
	var errs []string
	seenRaw := map[string]bool{}
	for _, field := range strings.Fields(rawInput) {
		if !strings.Contains(field, "://") || seenRaw[field] {
			continue
		}
		p, err := nodes.ParseShareLink(field)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		seenRaw[field] = true
		addedNodes = append(addedNodes, config.ManualNode{
			Name:   strings.TrimSpace(fmt.Sprint(p["name"])),
			RawURL: field,
		})
	}
	if len(addedNodes) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("未解析到有效的节点分享链接（支持 vless / vmess / ss / ssr / trojan / hysteria / hysteria2 / tuic / anytls / mieru / snell / ssh / wireguard / shadowquic / trusttunnel / socks5 / http）"))
		return
	}

	a.mu.Lock()
	existingRaw := map[string]bool{}
	existingName := map[string]bool{}
	for _, mn := range a.settings.ManualNodes {
		existingRaw[mn.RawURL] = true
		existingName[mn.Name] = true
	}
	var uniqNames []string
	for _, mn := range addedNodes {
		if existingRaw[mn.RawURL] {
			continue
		}
		base := mn.Name
		name := base
		for k := 2; existingName[name]; k++ {
			name = fmt.Sprintf("%s-%d", base, k)
		}
		mn.Name = name
		existingName[name] = true
		existingRaw[mn.RawURL] = true
		a.settings.ManualNodes = append(a.settings.ManualNodes, mn)
		uniqNames = append(uniqNames, name)
	}

	targets := appendStrOnce(nil, req.Groups...)
	if ng := sanitizeGroupName(req.NewGroup); ng != "" {
		targets = appendStrOnce(targets, ng)
	}
	if len(uniqNames) > 0 {
		for _, tg := range targets {
			tg = sanitizeGroupName(tg)
			if tg == "" {
				continue
			}
			found := false
			for i := range a.settings.Groups {
				if a.settings.Groups[i].Name == tg {
					a.settings.Groups[i].Proxies = appendStrOnce(removeStr(a.settings.Groups[i].Proxies, "DIRECT"), uniqNames...)
					found = true
				}
			}
			if !found {
				a.settings.Groups = append(a.settings.Groups, config.ProxyGroupSpec{
					Name: tg, Type: config.GroupTypeSelect, Proxies: append([]string(nil), uniqNames...),
				})
			}
		}
	}
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	msg := fmt.Sprintf("已添加 %d 个手动节点", len(uniqNames))
	if len(targets) > 0 {
		msg += "并加入策略组 " + strings.Join(targets, ", ")
	}
	if len(errs) > 0 {
		msg += fmt.Sprintf("（%d 条格式错误已跳过）", len(errs))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": msg, "names": uniqNames})
}

func (a *App) handleManualRemove(w http.ResponseWriter, r *http.Request) {
	var req struct{ Names []string }
	if err := decodeJSON(r, 1<<20, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Names) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("未指定要移除的节点"))
		return
	}
	rmSet := map[string]bool{}
	for _, n := range req.Names {
		rmSet[n] = true
	}
	a.mu.Lock()
	var keep []config.ManualNode
	for _, mn := range a.settings.ManualNodes {
		if rmSet[mn.Name] {
			continue
		}
		keep = append(keep, mn)
	}
	a.settings.ManualNodes = keep
	for i := range a.settings.Groups {
		var next []string
		for _, m := range a.settings.Groups[i].Proxies {
			if !rmSet[m] {
				next = append(next, m)
			}
		}
		if len(next) == 0 && len(a.settings.Groups[i].Use) == 0 {
			next = []string{"DIRECT"}
		}
		a.settings.Groups[i].Proxies = next
	}
	a.settings.Normalize()
	a.mu.Unlock()
	if err := a.saveCurrentSettings(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.applyEngine(ctx); err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func appendStrOnce(list []string, vals ...string) []string {
	seen := map[string]bool{}
	for _, x := range list {
		seen[x] = true
	}
	for _, v := range vals {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			list = append(list, v)
		}
	}
	return list
}
