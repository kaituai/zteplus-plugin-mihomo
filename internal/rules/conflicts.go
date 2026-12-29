package rules

import (
	"fmt"
	"net"
	"sort"
	"strings"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

// RuleConflictItem describes an overlap or priority shadowing between effective rules.
type RuleConflictItem struct {
	Level    string `json:"level"`   // "shadowed" (永不生效), "conflict" (走向不一致), "overlap" (同向冗余)
	Kind     string `json:"kind"`    // "custom_vs_custom" | "custom_vs_scene" | "scene_vs_scene"
	Subject  string `json:"subject"` // affected domain or rule text
	Winner   string `json:"winner"`  // winning rule/scene label
	WinnerTo string `json:"winner_to"`
	LoserTo  string `json:"loser_to"`
	Message  string `json:"message"`
}

// RuleConflictReport summarizes rule priority conflicts for the current settings.
type RuleConflictReport struct {
	CoreMode string             `json:"core_mode"`
	ModeNote string             `json:"mode_note,omitempty"`
	Shadowed int                `json:"shadowed"`
	Conflict int                `json:"conflict"`
	Overlap  int                `json:"overlap"`
	Items    []RuleConflictItem `json:"items"`
}

type domainEntry struct {
	kind    string // "domain" | "suffix" | "keyword" | "wildcard"
	value   string
	label   string
	target  string
	isScene bool
	scIdx   int
	scDom   string
}

func normDom(v string) string {
	v = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(v, ".")))
	v = strings.TrimPrefix(v, "*.")
	v = strings.TrimPrefix(v, "+.")
	return v
}

// covers reports whether entry `a` fully covers every domain matched by entry `b`.
func covers(a, b domainEntry) bool {
	switch a.kind {
	case "keyword":
		return b.kind != "keyword" && b.value != "" && strings.Contains(b.value, a.value)
	case "domain":
		return b.kind == "domain" && b.value == a.value
	case "suffix":
		switch b.kind {
		case "domain", "suffix":
			return b.value == a.value || strings.HasSuffix(b.value, "."+a.value)
		}
		return false
	case "wildcard":
		if !strings.ContainsAny(a.value, "*?") {
			return covers(domainEntry{kind: "suffix", value: strings.TrimPrefix(a.value, ".")}, b)
		}
		return b.kind != "keyword" && matchSimpleWildcard(a.value, b.value)
	}
	return false
}

// partiallyOverlaps reports whether a and b can both match at least one common domain.
func partiallyOverlaps(a, b domainEntry) bool {
	if covers(a, b) || covers(b, a) {
		return true
	}
	switch {
	case a.kind == "keyword" && b.kind == "keyword":
		return strings.Contains(a.value, b.value) || strings.Contains(b.value, a.value)
	case a.kind == "keyword" && (b.kind == "domain" || b.kind == "suffix"):
		return strings.Contains(b.value, a.value)
	case b.kind == "keyword" && (a.kind == "domain" || a.kind == "suffix"):
		return strings.Contains(a.value, b.value)
	case (a.kind == "domain" || a.kind == "suffix") && (b.kind == "domain" || b.kind == "suffix"):
		return a.value == b.value || strings.HasSuffix(a.value, "."+b.value) || strings.HasSuffix(b.value, "."+a.value)
	}
	return false
}

func targetLabelCN(t string) string {
	switch t {
	case "DIRECT":
		return "直连 (DIRECT)"
	case "REJECT":
		return "拦截 (REJECT)"
	}
	return "分组「" + t + "」"
}

// AnalyzeConflicts checks priority shadowing and cross-layer overlaps in rule-mode evaluation order.
func AnalyzeConflicts(s config.Settings) RuleConflictReport {
	rep := RuleConflictReport{CoreMode: s.CoreMode, Items: []RuleConflictItem{}}
	if s.CoreMode != config.CoreModeRule {
		rep.ModeNote = "当前不是「规则分流」模式（全局/直连模式下自定义规则与场景规则不生效），切回规则分流后以下体检结论才对应实际转发。"
	}

	var customs []domainEntry
	for i, r := range s.Rules {
		if !r.Enabled {
			continue
		}
		if r.Type == "ipc" || r.Type == "src-ipc" {
			// Keep IP rules separate: check exact duplicate IP/CIDR rules only.
			v := strings.ToLower(strings.TrimSpace(r.Value))
			dupOf := -1
			for j, prev := range s.Rules {
				if j >= i {
					break
				}
				if prev.Enabled && (prev.Type == r.Type) && strings.EqualFold(strings.TrimSpace(prev.Value), strings.TrimPrefix(v, "/32")+"/32") {
					dupOf = j
					break
				}
				if prev.Enabled && prev.Type == r.Type && strings.TrimSpace(prev.Value) == strings.TrimSpace(r.Value) {
					dupOf = j
					break
				}
			}
			if dupOf >= 0 {
				lv := "overlap"
				if s.Rules[dupOf].Target != r.Target {
					lv = "shadowed"
				}
				rep.Items = append(rep.Items, RuleConflictItem{
					Level: lv, Kind: "custom_vs_custom",
					Subject: fmt.Sprintf("%s %s", r.Type, r.Value),
					Winner:  fmt.Sprintf("第 %d 条自定义规则", dupOf+1), WinnerTo: s.Rules[dupOf].Target, LoserTo: r.Target,
					Message: fmt.Sprintf("与第 %d 条自定义规则（%s → %s）重复，实际优先命中第 %d 条 → %s。", dupOf+1, r.Value, targetLabelCN(s.Rules[dupOf].Target), dupOf+1, targetLabelCN(s.Rules[dupOf].Target)),
				})
			}
			continue
		}
		v := normDom(r.Value)
		if v == "" {
			continue
		}
		lbl := fmt.Sprintf("第 %d 条自定义规则", i+1)
		customs = append(customs, domainEntry{kind: r.Type, value: v, label: lbl, target: r.Target})
	}

	// Check private intranet hard locks vs user domain suffixes (.lan etc.)
	for _, ce := range customs {
		if (ce.kind == "suffix" || ce.kind == "domain") && net.ParseIP(ce.value) == nil {
			for _, intr := range []string{"lan", "local", "localhost", "home.arpa", "internal"} {
				if ce.value == intr || strings.HasSuffix(ce.value, "."+intr) {
					if ce.target != "DIRECT" {
						rep.Items = append(rep.Items, RuleConflictItem{
							Level: "shadowed", Kind: "custom_vs_custom",
							Subject: ce.value, Winner: "内网私网直连硬锁（最高优先级）", WinnerTo: "DIRECT", LoserTo: ce.target,
							Message: fmt.Sprintf("域名 %s 属于内网保留后缀，永远被「内网私网直连硬锁」直连，这条自定义规则不会生效。", ce.value),
						})
					}
				}
			}
		}
	}

	// Custom vs earlier custom.
	for i, b := range customs {
		for j := 0; j < i; j++ {
			a := customs[j]
			if !partiallyOverlaps(a, b) {
				continue
			}
			full := covers(a, b)
			switch {
			case full && a.target != b.target:
				rep.Items = append(rep.Items, RuleConflictItem{
					Level: "shadowed", Kind: "custom_vs_custom",
					Subject: b.value, Winner: a.label, WinnerTo: a.target, LoserTo: b.target,
					Message: fmt.Sprintf("%s（%s → %s）被排在前面的%s（%s → %s）完全遮蔽，这条规则永远不会命中。", b.label, b.value, targetLabelCN(b.target), a.label, a.value, targetLabelCN(a.target)),
				})
			case full && a.target == b.target:
				rep.Items = append(rep.Items, RuleConflictItem{
					Level: "overlap", Kind: "custom_vs_custom",
					Subject: b.value, Winner: a.label, WinnerTo: a.target, LoserTo: b.target,
					Message: fmt.Sprintf("%s（%s）与%s（%s）范围重叠且走向相同，可删除靠后的冗余规则以保持列表清爽。", b.label, b.value, a.label, a.value),
				})
			case !full && a.target != b.target:
				rep.Items = append(rep.Items, RuleConflictItem{
					Level: "conflict", Kind: "custom_vs_custom",
					Subject: b.value, Winner: a.label, WinnerTo: a.target, LoserTo: b.target,
					Message: fmt.Sprintf("范围部分重叠：%s（%s → %s）与%s（%s → %s）有交集域名，交集部分优先走 %s。", a.label, a.value, targetLabelCN(a.target), b.label, b.value, targetLabelCN(b.target), targetLabelCN(a.target)),
				})
			}
			break // report against the highest-priority covering/overlapping rule
		}
	}

	// Scene domains vs custom rules & earlier scenes.
	var scenes []domainEntry
	for si, sc := range s.SceneRules {
		if !sc.Enabled {
			continue
		}
		for _, dom := range sc.Domains {
			d := normDom(dom)
			if d == "" {
				continue
			}
			se := domainEntry{kind: "suffix", value: d, label: "场景「" + sc.Name + "」", target: sc.Target, isScene: true, scIdx: si, scDom: d}
			// Check against custom rules (all custom rules precede all scenes).
			matchedCustom := false
			for _, ce := range customs {
				if covers(ce, se) {
					matchedCustom = true
					lv := "overlap"
					msg := fmt.Sprintf("域名 %s 已被上方的%s（%s → %s）覆盖（走向一致，场景内该域名属于冗余配置）。", d, ce.label, ce.value, targetLabelCN(ce.target))
					if ce.target != se.target {
						lv = "shadowed"
						msg = fmt.Sprintf("场景「%s」里的域名 %s 已被上方的%s（%s → %s）截胡！实际会走 %s，而不是场景设定的 %s。", sc.Name, d, ce.label, ce.value, targetLabelCN(ce.target), targetLabelCN(ce.target), targetLabelCN(se.target))
					}
					rep.Items = append(rep.Items, RuleConflictItem{
						Level: lv, Kind: "custom_vs_scene",
						Subject: d, Winner: ce.label, WinnerTo: ce.target, LoserTo: se.target, Message: msg,
					})
					break
				}
			}
			if matchedCustom {
				continue // already reported against highest-priority custom winner
			}
			// Check against earlier scenes (partial overlap like play.google.com under google.com).
			reportedScene := false
			for _, prev := range scenes {
				if covers(prev, se) || partiallyOverlaps(prev, se) {
					full := covers(prev, se)
					lv := "overlap"
					if prev.target != se.target {
						if full {
							lv = "shadowed"
						} else {
							lv = "conflict"
						}
					}
					msg := ""
					if full {
						msg = fmt.Sprintf("域名 %s 同时被%s（→ %s）与%s（→ %s）覆盖，实际优先生效的是%s → %s。",
							d, prev.label, targetLabelCN(prev.target), se.label, targetLabelCN(se.target), prev.label, targetLabelCN(prev.target))
					} else {
						msg = fmt.Sprintf("后缀范围部分重叠：%s 的 %s 与%s的 %s 存在交集，交集域名优先走%s → %s。",
							se.label, d, prev.label, prev.value, prev.label, targetLabelCN(prev.target))
					}
					if prev.target != se.target {
						msg = fmt.Sprintf("%s（注意走向不同！）", strings.TrimSuffix(msg, "。"))
					}
					rep.Items = append(rep.Items, RuleConflictItem{
						Level: lv, Kind: "scene_vs_scene",
						Subject: d, Winner: prev.label, WinnerTo: prev.target, LoserTo: se.target, Message: msg,
					})
					reportedScene = true
					break
				}
			}
			_ = reportedScene
			scenes = append(scenes, se)
		}
	}

	for _, it := range rep.Items {
		switch it.Level {
		case "shadowed":
			rep.Shadowed++
		case "conflict":
			rep.Conflict++
		default:
			rep.Overlap++
		}
	}
	// Put most severe first: shadowed > conflict > overlap, stable by kind.
	rank := map[string]int{"shadowed": 0, "conflict": 1, "overlap": 2}
	sort.SliceStable(rep.Items, func(i, j int) bool {
		return rank[rep.Items[i].Level] < rank[rep.Items[j].Level]
	})
	return rep
}
