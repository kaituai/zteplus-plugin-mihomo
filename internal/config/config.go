package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/nodes"
)

// Core runtime modes supported by mihomo natively.
const (
	CoreModeRule   = "rule"
	CoreModeGlobal = "global"
	CoreModeDirect = "direct"
)

// RuleProviderSpec maps a mihomo native `rule-providers` entry to a policy target.
type RuleProviderSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Behavior    string `json:"behavior"` // "domain" | "ipcidr"
	Target      string `json:"target"`   // "DIRECT" | "REJECT" | proxy group name
	Enabled     bool   `json:"enabled"`
	DownloadVia string `json:"download_via"` // "DIRECT" | "PROXY" | group name
	Custom      bool   `json:"custom,omitempty"`
}

// RuleProviderCatalog is the curated ready-to-use rule library exposed to the UI.
func RuleProviderCatalog() []RuleProviderSpec {
	base := "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/"
	return []RuleProviderSpec{
		{ID: "rs-gfw", Name: "海外翻墙名单 (GFW)", Description: "被墙的海外网站合集，最经典的日常代理规则", URL: base + "gfw.mrs", Behavior: "domain", Target: "PROXY", Enabled: false, DownloadVia: "PROXY"},
		{ID: "rs-oversea", Name: "非中国大陆域名 (geolocation-!cn)", Description: "较全的海外网站清单，覆盖面比 GFW 更广", URL: base + "geolocation-!cn.mrs", Behavior: "domain", Target: "PROXY", Enabled: false, DownloadVia: "PROXY"},
		{ID: "rs-ai", Name: "AI 工具合集 (ChatGPT/Claude等)", Description: "海外主流人工智能网站与应用域名", URL: base + "category-ai-!cn.mrs", Behavior: "domain", Target: "PROXY", Enabled: false, DownloadVia: "PROXY"},
		{ID: "rs-google", Name: "Google 全家桶", Description: "Google 搜索、Gmail、Drive 等服务", URL: base + "google.mrs", Behavior: "domain", Target: "PROXY", Enabled: false, DownloadVia: "PROXY"},
		{ID: "rs-youtube", Name: "YouTube 视频", Description: "YouTube 网页、视频与静态资源域名", URL: base + "youtube.mrs", Behavior: "domain", Target: "PROXY", Enabled: false, DownloadVia: "PROXY"},
		{ID: "rs-github", Name: "GitHub 代码托管", Description: "GitHub 主站、CDN 与资源域名", URL: base + "github.mrs", Behavior: "domain", Target: "PROXY", Enabled: false, DownloadVia: "PROXY"},
		{ID: "rs-telegram", Name: "Telegram 电报", Description: "Telegram 消息与媒体域名", URL: base + "telegram.mrs", Behavior: "domain", Target: "PROXY", Enabled: false, DownloadVia: "PROXY"},
		{ID: "rs-netflix", Name: "Netflix 流媒体", Description: "奈飞流媒体与视频分片域名", URL: base + "netflix.mrs", Behavior: "domain", Target: "PROXY", Enabled: false, DownloadVia: "PROXY"},
		{ID: "rs-twitter", Name: "X (Twitter) 推特", Description: "X / Twitter 及图片视频域名", URL: base + "x.mrs", Behavior: "domain", Target: "PROXY", Enabled: false, DownloadVia: "PROXY"},
		{ID: "rs-cn", Name: "中国大陆域名直连 (CN)", Description: "国内常见网站与 .cn 域名直连保护", URL: base + "cn.mrs", Behavior: "domain", Target: "DIRECT", Enabled: false, DownloadVia: "DIRECT"},
		{ID: "rs-bank-cn", Name: "国内银行与支付直连", Description: "国内各大银行、金融支付类网站强制直连", URL: base + "category-bank-cn.mrs", Behavior: "domain", Target: "DIRECT", Enabled: false, DownloadVia: "DIRECT"},
		{ID: "rs-ads", Name: "广告域名拦截 (可选)", Description: "常见广告域名屏蔽（拦截而非代理/直连）", URL: base + "category-ads-all.mrs", Behavior: "domain", Target: "REJECT", Enabled: false, DownloadVia: "DIRECT"},
	}
}

const (
	GroupTypeSelect   = "select"
	GroupTypeURLTest  = "url-test"
	GroupTypeFallback = "fallback"
	GroupTypeLoadBal  = "load-balance"

	DeviceModeDirect  = "direct"  // 整机直连（豁免代理与 QUIC 拦截）
	DeviceModeGlobal  = "global"  // 整机全走指定分组（含国内，SNI 防污染）
	DeviceModeOversea = "oversea" // 海外走指定分组、国内优先直连（SNI 防污染）
)

// NotifyPrefs controls which state-transition alerts are pushed to the ZTEPlus host notification center.
type NotifyPrefs struct {
	CoreCrash    bool `json:"core_crash"`
	SubFailure   bool `json:"sub_failure"`
	CoreUpgrade  bool `json:"core_upgrade"`
	MainNodeDown bool `json:"main_node_down"`
}

// DevicePolicy binds a LAN client IP to an explicit routing policy.
type DevicePolicy struct {
	IP      string `json:"ip"`
	Name    string `json:"name,omitempty"`
	Mode    string `json:"mode"`   // "direct" | "global" | "oversea"
	Target  string `json:"target"` // "DIRECT" or proxy group name
	Enabled bool   `json:"enabled"`
}

// RuleItem is a single prioritized mihomo rule entry in the user's rule list.
// Type: "suffix", "domain", "keyword", "wildcard", "ipc" (destination IP/CIDR), "src-ipc" (LAN source device IP/CIDR).
type RuleItem struct {
	Type    string `json:"type"`
	Value   string `json:"value"`
	Target  string `json:"target"` // "DIRECT", "REJECT", or group name
	Enabled bool   `json:"enabled"`
	Label   string `json:"label,omitempty"`
}

// SceneRuleSpec binds a traffic scenario (e.g. store browsing vs big downloads) to a target policy group.
type SceneRuleSpec struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Desc    string   `json:"description"`
	Enabled bool     `json:"enabled"`
	Target  string   `json:"target"`
	Domains []string `json:"domains"`
	Custom  bool     `json:"custom,omitempty"`
}

// DefaultSceneRules returns ready-to-use scenario presets.
func DefaultSceneRules() []SceneRuleSpec {
	return []SceneRuleSpec{
		{
			ID: "scene-play-store", Name: "Google Play 商店内容（低延迟）",
			Desc:    "商店页面、应用详情、账号与接口请求。建议绑定低延迟自动选择组，让商店秒开。",
			Enabled: false, Target: "AUTO-DELAY",
			Domains: []string{"play.google.com", "play-fe.googleapis.com", "play.googleapis.com", "android.clients.google.com", "android.googleapis.com", "services.googleapis.com"},
		},
		{
			ID: "scene-play-download", Name: "应用 / 大文件下载加速",
			Desc:    "APK 安装包、Play 下载跳转与大文件分发域名。建议绑定专门的「下载加速」分组（可挑下载快、流量足的节点）。",
			Enabled: false, Target: "下载加速",
			Domains: []string{"googlevideo.com", "xn--ngstr-lra8j.com", "gvt1.com", "gvt1-cn.com", "gvt2.com", "dl-ssl.google.com"},
		},
		{
			ID: "scene-ai", Name: "海外 AI 工具专线",
			Desc:    "ChatGPT、Claude、Gemini 等 AI 服务，可绑定固定优质节点避免风控。",
			Enabled: false, Target: "PROXY",
			Domains: []string{"openai.com", "chatgpt.com", "anthropic.com", "claude.ai", "gemini.google.com"},
		},
		{
			ID: "scene-video", Name: "海外视频流媒体",
			Desc:    "YouTube 与流媒体播放域名，可与普通网页分流到不同策略组。",
			Enabled: false, Target: "PROXY",
			Domains: []string{"youtube.com", "youtu.be", "googlevideo.com", "ytimg.com"},
		},
		{
			ID: "scene-game-direct", Name: "游戏平台直连（Steam/Epic/战网/主机）",
			Desc:    "Steam、Epic、战网、Xbox、PlayStation、Switch 等游戏平台域名强制直连，保留原厂 FFE 硬件加速，避免游戏下载绕路。",
			Enabled: false, Target: "DIRECT",
			Domains: []string{
				"steampowered.com", "steamcontent.com", "steamstatic.com", "steamcommunity.com", "steamserver.net",
				"epicgames.com", "epicgamescdn.com", "unrealengine.com", "fortnite.com",
				"battle.net", "blizzard.com", "xboxlive.com", "xboxservices.com", "xbox.com",
				"playstation.net", "playstation.com", "sonyentertainmentnetwork.com",
				"nintendo.net", "nintendo.com", "riotgames.com", "riotcdn.net",
			},
		},
	}
}

// ChainProxySpec creates a chained virtual node: traffic dials Landing THROUGH Front (dialer-proxy).
type ChainProxySpec struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`    // virtual node display name (must not collide with groups)
	Front   string   `json:"front"`   // relay proxy or group name (前置中转)
	Landing string   `json:"landing"` // concrete landing node pool name (落地节点)
	Groups  []string `json:"groups"`  // proxy groups this chained node is attached to
	Enabled bool     `json:"enabled"`
}

// ProxyGroupSpec describes a native mihomo proxy-group managed from the UI.
type ProxyGroupSpec struct {
	Name          string   `json:"name"`
	Type          string   `json:"type"` // select | url-test | fallback | load-balance
	Proxies       []string `json:"proxies,omitempty"`
	Use           []string `json:"use,omitempty"`
	Filter        string   `json:"filter,omitempty"`         // mihomo regex include filter
	ExcludeFilter string   `json:"exclude_filter,omitempty"` // mihomo regex exclude filter
	URL           string   `json:"url,omitempty"`
	Interval      int      `json:"interval,omitempty"`
	Tolerance     int      `json:"tolerance,omitempty"`
	BandwidthAuto bool     `json:"bandwidth_auto,omitempty"` // companion-driven throughput-aware auto-select
}

// ManualNode stores a user-added manual proxy share link without losing protocol parameters.
type ManualNode struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	RawURL string `json:"raw_url"`
}

// SubProvider describes a subscription source managed by companion & exposed to mihomo as a file provider.
type SubProvider struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Tag           string    `json:"tag,omitempty"`
	URL           string    `json:"url"`
	Enabled       bool      `json:"enabled"`
	IntervalSec   int       `json:"interval_sec"`
	UpdatedAt     time.Time `json:"updated_at,omitempty"`
	NodeCount     int       `json:"node_count,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	UploadBytes   int64     `json:"upload_bytes,omitempty"`
	DownloadBytes int64     `json:"download_bytes,omitempty"`
	TotalBytes    int64     `json:"total_bytes,omitempty"`
	ExpireAt      int64     `json:"expire_at,omitempty"`
}

const (
	SubUpdateModeAuto   = "auto"   // try direct first; if reset/timeout/blocked, retry through proxy channel
	SubUpdateModeDirect = "direct" // direct only
	SubUpdateModeProxy  = "proxy"  // always fetch through proxy channel
)

// Settings is persisted into RPKG_DATA_DIR/user_settings.json and merged over the host form file.
type Settings struct {
	CoreMode        string             `json:"core_mode"`
	Groups          []ProxyGroupSpec   `json:"groups"`
	RuleProviders   []RuleProviderSpec `json:"rule_providers"`
	Rules           []RuleItem         `json:"rules"`
	DefaultTarget   string             `json:"default_target"`
	SubProviders    []SubProvider      `json:"sub_providers"`
	SceneRules      []SceneRuleSpec    `json:"scene_rules"`
	DevicePolicies  []DevicePolicy     `json:"device_policies,omitempty"`
	ManualNodes     []ManualNode       `json:"manual_nodes,omitempty"`
	ManualMigrated  bool               `json:"manual_migrated,omitempty"`
	VlessLinks      string             `json:"vless_links,omitempty"`
	DelayTestURL    string             `json:"delay_test_url"`
	CoreMirrorURL   string             `json:"core_mirror_url,omitempty"`
	Notify          NotifyPrefs        `json:"notify_prefs"`
	SnifferEnabled  bool               `json:"sniffer_enabled"`
	RejectQUIC      bool               `json:"reject_quic"`
	TCPConcurrent   bool               `json:"tcp_concurrent"`
	UnifiedDelay    bool               `json:"unified_delay"`
	IPv6Enabled     bool               `json:"ipv6_enabled"`
	FakeIPFilter    []string           `json:"fake_ip_filter,omitempty"`
	LANProxyEnabled bool               `json:"lan_proxy_enabled"`
	LANProxyPort    int                `json:"lan_proxy_port"`
	LANProxyUser    string             `json:"lan_proxy_user,omitempty"`
	LANProxyPass    string             `json:"lan_proxy_pass,omitempty"`
	ChainProxies    []ChainProxySpec   `json:"chain_proxies,omitempty"`
	Favorites       []string           `json:"favorites,omitempty"`
	SubUpdateMode   string             `json:"sub_update_mode,omitempty"`
	SubUpdateGroup  string             `json:"sub_update_group,omitempty"`

	// Legacy fields retained only for transparent one-time migration from v0.1.x.
	LegacyProxyDomains  string `json:"proxy_domains,omitempty"`
	LegacyDirectDomains string `json:"direct_domains,omitempty"`
	LegacyProxyIPs      string `json:"proxy_ips,omitempty"`
	LegacyDirectIPs     string `json:"direct_ips,omitempty"`
	LegacySubscriptions string `json:"subscriptions,omitempty"`
	LegacyMode          string `json:"proxy_mode,omitempty"`
	LegacySelected      string `json:"selected_node,omitempty"`
	MigratedV1          bool   `json:"migrated_v1,omitempty"`
	// DirectOverrides (优先直连·直连例外名单): domain suffixes / =exact entries always kept on DIRECT + real-ip,
	// taking precedence over per-device proxy policies (`oversea`/`global`) and remote proxy rule sets (Issue #11).
	DirectOverrides []string `json:"direct_overrides,omitempty"`
	// WhitelistMode (白名单分流模式「社区代理列表，其他直连」): when true in rule mode, only domains
	// matching explicit proxy rules / enabled proxy rule-providers / builtin community list get Fake-IP and enter
	// the tunnel; all other domains return real IPs for direct kernel forwarding so local proxy apps
	// (subscriptions & node IPs) are never dragged into proxy tunnels.
	WhitelistMode bool `json:"whitelist_mode,omitempty"`
	// RulePolicyMode selects the diversion policy preset: "whitelist" (社区代理列表，其他直连),
	// "outside" (国内域名直连，其他代理), or "custom" (默认规则分流，保留直连例外).
	RulePolicyMode string `json:"rule_policy_mode,omitempty"`
	// RuleProxyTarget is the proxy group used by whitelist-mode matched rules, proxy overrides,
	// and custom mode when DefaultTarget is DIRECT/REJECT.
	RuleProxyTarget string `json:"rule_proxy_target,omitempty"`
	// ProxyOverrides (额外代理域名名单): domain suffixes / =exact entries forced to proxy target in
	// rule mode, taking precedence over device policies and rule providers (Issue #11).
	ProxyOverrides []string `json:"proxy_overrides,omitempty"`
	// DirectGames keeps game platform domains (Steam/Epic/Battle.net/consoles) DIRECT + real-ip
	// before device policies and rule providers (custom overrides/custom rules still win).
	DirectGames bool `json:"direct_games,omitempty"`
	// CommunityBuiltinOff disables the built-in offline community proxy domain list used by
	// whitelist mode ("社区代理列表，其他直连").
	CommunityBuiltinOff bool `json:"community_builtin_off,omitempty"`
	// CommunitySources (社区代理列表源): user-managed remote rule sets used in whitelist mode
	// alongside the built-in offline community list.
	CommunitySources []CommunitySourceSpec `json:"community_sources,omitempty"`
	// TelegramProxyOff disables Telegram domain + official IP CIDR proxy guard (Issue #11).
	// Default is false (enabled) so Telegram mini-apps / pure-IP DC sockets enter proxy in whitelist/outside modes.
	TelegramProxyOff bool `json:"telegram_proxy_off,omitempty"`
	// AppleDirectOff disables App Store / Apple software-update domain direct guard.
	// Default is false (enabled) so App Store downloads stay on DIRECT in outside (黑名单) mode.
	AppleDirectOff bool `json:"apple_direct_off,omitempty"`
}

// CommunitySourceSpec describes one remote rule-list source in the community proxy list.
type CommunitySourceSpec struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Format      string `json:"format,omitempty"`      // "mrs" | "text" | "yaml"
	Behavior    string `json:"behavior,omitempty"`    // "domain" | "classical"
	Enabled     bool   `json:"enabled"`
	DownloadVia string `json:"download_via,omitempty"` // "DIRECT" | "PROXY"
}

// Clone returns a copy whose mutable slices are independent of the source.
func (s Settings) Clone() Settings {
	s.Groups = append([]ProxyGroupSpec(nil), s.Groups...)
	for i := range s.Groups {
		s.Groups[i].Proxies = append([]string(nil), s.Groups[i].Proxies...)
		s.Groups[i].Use = append([]string(nil), s.Groups[i].Use...)
	}
	s.RuleProviders = append([]RuleProviderSpec(nil), s.RuleProviders...)
	s.Rules = append([]RuleItem(nil), s.Rules...)
	s.SubProviders = append([]SubProvider(nil), s.SubProviders...)
	s.SceneRules = append([]SceneRuleSpec(nil), s.SceneRules...)
	for i := range s.SceneRules {
		s.SceneRules[i].Domains = append([]string(nil), s.SceneRules[i].Domains...)
	}
	s.DevicePolicies = append([]DevicePolicy(nil), s.DevicePolicies...)
	s.ManualNodes = append([]ManualNode(nil), s.ManualNodes...)
	s.FakeIPFilter = append([]string(nil), s.FakeIPFilter...)
	s.ChainProxies = append([]ChainProxySpec(nil), s.ChainProxies...)
	for i := range s.ChainProxies {
		s.ChainProxies[i].Groups = append([]string(nil), s.ChainProxies[i].Groups...)
	}
	s.Favorites = append([]string(nil), s.Favorites...)
	s.DirectOverrides = append([]string(nil), s.DirectOverrides...)
	s.ProxyOverrides = append([]string(nil), s.ProxyOverrides...)
	s.CommunitySources = append([]CommunitySourceSpec(nil), s.CommunitySources...)
	return s
}

// Default builds a clean out-of-box configuration.
func Default() Settings {
	return Settings{
		CoreMode:        CoreModeRule,
		RulePolicyMode:  "custom",
		RuleProxyTarget: "PROXY",
		DefaultTarget:   "DIRECT",
		DelayTestURL:   "https://www.gstatic.com/generate_204",
		Notify:         NotifyPrefs{CoreCrash: true, SubFailure: true, CoreUpgrade: true, MainNodeDown: true},
		SnifferEnabled: true,
		TCPConcurrent:  true,
		UnifiedDelay:   true,
		LANProxyPort:   7890,
		SubUpdateMode:  SubUpdateModeAuto,
		SubUpdateGroup: "PROXY",
		Groups: []ProxyGroupSpec{
			{
				Name:     "PROXY",
				Type:     GroupTypeSelect,
				Proxies:  []string{"AUTO-DELAY"},
				Use:      []string{"all-providers"},
				Interval: 300,
			},
			{
				Name:      "AUTO-DELAY",
				Type:      GroupTypeURLTest,
				Use:       nil,
				URL:       "https://www.gstatic.com/generate_204",
				Interval:  300,
				Tolerance: 80,
			},
		},
	}
}

// Load merges defaults, the host form file (RPKG_CONFIG_DIR/settings.json) and user_settings.json.
func Load(configDir, dataDir string) (Settings, error) {
	s := Default()
	p1 := filepath.Join(configDir, "settings.json")
	if err := mergeJSONFile(p1, &s); err != nil {
		return s, err
	}
	p2 := filepath.Join(dataDir, "user_settings.json")
	if err := mergeJSONFile(p2, &s); err != nil {
		return s, err
	}
	s.MigrateLegacy()
	s.Normalize()
	return s, nil
}

func mergeJSONFile(path string, s *Settings) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	for k, v := range raw {
		applyField(s, k, v)
	}
	return nil
}

func applyField(s *Settings, k string, v json.RawMessage) {
	switch k {
	case "core_mode":
		_ = json.Unmarshal(v, &s.CoreMode)
	case "groups":
		var g []ProxyGroupSpec
		if json.Unmarshal(v, &g) == nil && len(g) > 0 {
			s.Groups = g
		}
	case "rule_providers":
		var rp []RuleProviderSpec
		if json.Unmarshal(v, &rp) == nil {
			s.RuleProviders = rp
		}
	case "rules":
		_ = json.Unmarshal(v, &s.Rules)
	case "default_target":
		_ = json.Unmarshal(v, &s.DefaultTarget)
	case "sub_providers":
		_ = json.Unmarshal(v, &s.SubProviders)
	case "scene_rules":
		_ = json.Unmarshal(v, &s.SceneRules)
	case "device_policies":
		_ = json.Unmarshal(v, &s.DevicePolicies)
	case "manual_nodes":
		_ = json.Unmarshal(v, &s.ManualNodes)
	case "manual_migrated":
		_ = json.Unmarshal(v, &s.ManualMigrated)
	case "vless_links":
		_ = json.Unmarshal(v, &s.VlessLinks)
	case "delay_test_url":
		_ = json.Unmarshal(v, &s.DelayTestURL)
	case "core_mirror_url":
		_ = json.Unmarshal(v, &s.CoreMirrorURL)
	case "notify_prefs":
		_ = json.Unmarshal(v, &s.Notify)
	case "sniffer_enabled":
		_ = json.Unmarshal(v, &s.SnifferEnabled)
	case "reject_quic":
		_ = json.Unmarshal(v, &s.RejectQUIC)
	case "tcp_concurrent":
		_ = json.Unmarshal(v, &s.TCPConcurrent)
	case "unified_delay":
		_ = json.Unmarshal(v, &s.UnifiedDelay)
	case "ipv6_enabled":
		_ = json.Unmarshal(v, &s.IPv6Enabled)
	case "fake_ip_filter":
		_ = json.Unmarshal(v, &s.FakeIPFilter)
	case "direct_overrides":
		_ = json.Unmarshal(v, &s.DirectOverrides)
	case "whitelist_mode":
		_ = json.Unmarshal(v, &s.WhitelistMode)
	case "rule_policy_mode":
		_ = json.Unmarshal(v, &s.RulePolicyMode)
	case "rule_proxy_target":
		_ = json.Unmarshal(v, &s.RuleProxyTarget)
	case "proxy_overrides":
		_ = json.Unmarshal(v, &s.ProxyOverrides)
	case "direct_games":
		_ = json.Unmarshal(v, &s.DirectGames)
	case "community_builtin_off":
		_ = json.Unmarshal(v, &s.CommunityBuiltinOff)
	case "community_sources":
		_ = json.Unmarshal(v, &s.CommunitySources)
	case "telegram_proxy_off":
		_ = json.Unmarshal(v, &s.TelegramProxyOff)
	case "apple_direct_off":
		_ = json.Unmarshal(v, &s.AppleDirectOff)
	case "lan_proxy_enabled":
		_ = json.Unmarshal(v, &s.LANProxyEnabled)
	case "lan_proxy_port":
		_ = json.Unmarshal(v, &s.LANProxyPort)
	case "lan_proxy_user":
		_ = json.Unmarshal(v, &s.LANProxyUser)
	case "lan_proxy_pass":
		_ = json.Unmarshal(v, &s.LANProxyPass)
	case "chain_proxies":
		_ = json.Unmarshal(v, &s.ChainProxies)
	case "favorites":
		_ = json.Unmarshal(v, &s.Favorites)
	case "sub_update_mode":
		_ = json.Unmarshal(v, &s.SubUpdateMode)
	case "sub_update_group":
		_ = json.Unmarshal(v, &s.SubUpdateGroup)
	case "migrated_v1":
		_ = json.Unmarshal(v, &s.MigratedV1)
	case "proxy_mode":
		_ = json.Unmarshal(v, &s.LegacyMode)
	case "proxy_domains":
		_ = json.Unmarshal(v, &s.LegacyProxyDomains)
	case "direct_domains":
		_ = json.Unmarshal(v, &s.LegacyDirectDomains)
	case "proxy_ips":
		_ = json.Unmarshal(v, &s.LegacyProxyIPs)
	case "direct_ips":
		_ = json.Unmarshal(v, &s.LegacyDirectIPs)
	case "subscriptions":
		_ = json.Unmarshal(v, &s.LegacySubscriptions)
	case "selected_node":
		_ = json.Unmarshal(v, &s.LegacySelected)
	}
}

// MigrateLegacy converts v0.1.x two-box settings into prioritized RuleItems + SubProviders once.
func (s *Settings) MigrateLegacy() {
	if !s.MigratedV1 {
		hasLegacy := strings.TrimSpace(s.LegacyProxyDomains+s.LegacyDirectDomains+s.LegacyProxyIPs+s.LegacyDirectIPs+s.LegacySubscriptions) != ""
		if hasLegacy {
			var newRules []RuleItem
			for _, line := range strings.Split(s.LegacyDirectDomains+"\n"+s.LegacyDirectIPs, "\n") {
				if t, val, ok := parseSimpleRule(line); ok {
					newRules = append(newRules, RuleItem{Type: t, Value: val, Target: "DIRECT", Enabled: true})
				}
			}
			for _, line := range strings.Split(s.LegacyProxyDomains+"\n"+s.LegacyProxyIPs, "\n") {
				if t, val, ok := parseSimpleRule(line); ok {
					newRules = append(newRules, RuleItem{Type: t, Value: val, Target: "PROXY", Enabled: true})
				}
			}
			if len(s.Rules) == 0 && len(newRules) > 0 {
				s.Rules = newRules
			}
			for _, line := range strings.Split(s.LegacySubscriptions, "\n") {
				u := strings.TrimSpace(line)
				if u != "" && strings.HasPrefix(u, "http") {
					s.SubProviders = append(s.SubProviders, SubProvider{
						ID: nextProviderID(s.SubProviders), Name: "订阅 " + ShortHost(u), URL: u, Enabled: true, IntervalSec: 86400,
					})
				}
			}
			if s.LegacySelected != "" {
				for i := range s.Groups {
					if s.Groups[i].Name == "PROXY" {
						s.Groups[i].Proxies = append([]string{s.LegacySelected}, s.Groups[i].Proxies...)
					}
				}
			}
		}
		s.MigratedV1 = true
	}

	// Migrate legacy vless_links text blob into structured ManualNodes once (lossless).
	if !s.ManualMigrated {
		if len(s.ManualNodes) == 0 && strings.TrimSpace(s.VlessLinks) != "" {
			usedNames := map[string]bool{}
			idx := 1
			for _, field := range strings.Fields(s.VlessLinks) {
				if !strings.Contains(field, "://") {
					continue
				}
				p, err := nodes.ParseShareLink(field)
				if err != nil {
					continue
				}
				name := strings.TrimSpace(fmt.Sprint(p["name"]))
				if name == "" || name == "<nil>" {
					name = fmt.Sprintf("节点-%d", idx)
				}
				base := name
				for n := 2; usedNames[name]; n++ {
					name = fmt.Sprintf("%s-%d", base, n)
				}
				usedNames[name] = true
				s.ManualNodes = append(s.ManualNodes, ManualNode{
					ID:     fmt.Sprintf("mn-%d", idx),
					Name:   name,
					RawURL: field,
				})
				idx++
			}
		}
		s.ManualMigrated = true
	}
}

func parseSimpleRule(line string) (string, string, bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	line = strings.TrimSuffix(line, ".")
	if strings.Contains(line, "/") && strings.Contains(line, ".") {
		return "ipc", line, true
	}
	line = strings.TrimPrefix(line, "*.")
	line = strings.TrimPrefix(line, "+.")
	if strings.Contains(line, "*") {
		return "wildcard", line, true
	}
	return "suffix", strings.ToLower(line), true
}

// Normalize validates enums, ensures default groups exist, clamps values, and auto-assigns IDs.
func (s *Settings) Normalize() {
	switch s.CoreMode {
	case CoreModeRule, CoreModeGlobal, CoreModeDirect:
	default:
		s.CoreMode = CoreModeRule
	}
	if strings.TrimSpace(s.DefaultTarget) == "" {
		s.DefaultTarget = "DIRECT"
	}
	if strings.TrimSpace(s.DelayTestURL) == "" {
		s.DelayTestURL = "https://www.gstatic.com/generate_204"
	}
	s.CoreMirrorURL = strings.TrimSpace(s.CoreMirrorURL)
	if s.CoreMirrorURL != "" && !strings.HasPrefix(s.CoreMirrorURL, "http://") && !strings.HasPrefix(s.CoreMirrorURL, "https://") {
		s.CoreMirrorURL = ""
	}
	if s.LANProxyPort < 1024 || s.LANProxyPort > 65535 || isReservedSelfPort(s.LANProxyPort) {
		s.LANProxyPort = 7890
	}
	cleanCred := func(v string) string {
		v = strings.TrimSpace(v)
		v = strings.ReplaceAll(v, ":", "")
		v = strings.ReplaceAll(v, "\r", "")
		v = strings.ReplaceAll(v, "\n", "")
		if len(v) > 64 {
			v = v[:64]
		}
		return v
	}
	s.LANProxyUser = cleanCred(s.LANProxyUser)
	s.LANProxyPass = cleanCred(s.LANProxyPass)

	switch s.SubUpdateMode {
	case SubUpdateModeAuto, SubUpdateModeDirect, SubUpdateModeProxy:
	default:
		s.SubUpdateMode = SubUpdateModeAuto
	}
	s.SubUpdateGroup = strings.TrimSpace(s.SubUpdateGroup)
	if s.SubUpdateGroup == "" {
		s.SubUpdateGroup = "PROXY"
	}

	// Normalize favorites (deduplicated, non-empty, bounded to 512 entries).
	seenFav := map[string]bool{}
	var favs []string
	for _, f := range s.Favorites {
		f = strings.TrimSpace(f)
		if f != "" && !seenFav[f] {
			seenFav[f] = true
			favs = append(favs, f)
			if len(favs) >= 512 {
				break
			}
		}
	}
	s.Favorites = favs

	// Normalize manual nodes (keep unique IDs and unique display names).
	usedMNID := map[string]bool{}
	usedMNName := map[string]bool{}
	var cleanMN []ManualNode
	for i, mn := range s.ManualNodes {
		mn.RawURL = strings.TrimSpace(mn.RawURL)
		if mn.RawURL == "" {
			continue
		}
		p, err := nodes.ParseShareLink(mn.RawURL)
		if err != nil {
			continue
		}
		mn.Name = strings.TrimSpace(mn.Name)
		if mn.Name == "" {
			mn.Name = strings.TrimSpace(fmt.Sprint(p["name"]))
		}
		if mn.Name == "" || mn.Name == "<nil>" {
			mn.Name = fmt.Sprintf("手动节点-%d", i+1)
		}
		baseName := mn.Name
		for n := 2; usedMNName[mn.Name]; n++ {
			mn.Name = fmt.Sprintf("%s-%d", baseName, n)
		}
		usedMNName[mn.Name] = true
		mn.ID = sanitizeID(mn.ID)
		if mn.ID == "" || usedMNID[mn.ID] {
			for k := 1; k < 10000; k++ {
				cand := "mn-" + itoa(k)
				if !usedMNID[cand] {
					mn.ID = cand
					break
				}
			}
		}
		usedMNID[mn.ID] = true
		cleanMN = append(cleanMN, mn)
	}
	s.ManualNodes = cleanMN
	// Keep VlessLinks synced for backwards compatibility with any external reader.
	var rawLines []string
	for _, mn := range s.ManualNodes {
		rawLines = append(rawLines, mn.RawURL)
	}
	s.VlessLinks = strings.Join(rawLines, "\n")

	// Normalize subscription providers.
	usedID := map[string]bool{}
	for i := range s.SubProviders {
		p := &s.SubProviders[i]
		p.ID = sanitizeID(p.ID)
		if p.ID == "" || usedID[p.ID] {
			p.ID = nextProviderID(s.SubProviders[:i])
		}
		usedID[p.ID] = true
		if p.IntervalSec < 3600 {
			p.IntervalSec = 86400
		}
		p.URL = strings.TrimSpace(p.URL)
		if p.Name == "" {
			p.Name = ShortHost(p.URL)
		}
		p.Tag = strings.TrimSpace(p.Tag)
		if p.Tag == "" {
			p.Tag = p.Name
		}
	}

	// Normalize proxy groups.
	seenG := map[string]bool{}
	var cleanGroups []ProxyGroupSpec
	for i := range s.Groups {
		g := &s.Groups[i]
		g.Name = strings.TrimSpace(g.Name)
		if g.Name == "" || seenG[g.Name] || g.Name == "DIRECT" || g.Name == "REJECT" || g.Name == "GLOBAL" {
			continue
		}
		seenG[g.Name] = true
		switch g.Type {
		case GroupTypeSelect, GroupTypeURLTest, GroupTypeFallback, GroupTypeLoadBal:
		default:
			g.Type = GroupTypeSelect
		}
		g.Interval = max(30, g.Interval)
		if g.URL == "" {
			g.URL = s.DelayTestURL
		}
		if g.Tolerance <= 0 && g.Type == GroupTypeURLTest {
			g.Tolerance = 80
		}
		g.Filter = strings.TrimSpace(g.Filter)
		g.ExcludeFilter = strings.TrimSpace(g.ExcludeFilter)
		cleanGroups = append(cleanGroups, *g)
	}
	s.Groups = cleanGroups
	if len(s.Groups) == 0 {
		s.Groups = Default().Groups
	}

	groupNamesOnly := map[string]bool{}
	for _, g := range s.Groups {
		groupNamesOnly[g.Name] = true
	}
	// Normalize chain proxy specs (unique ID and non-colliding virtual name).
	usedChainID := map[string]bool{}
	usedChainName := map[string]bool{}
	var cleanChains []ChainProxySpec
	for i, cs := range s.ChainProxies {
		cs.Name = strings.TrimSpace(cs.Name)
		cs.Front = strings.TrimSpace(cs.Front)
		cs.Landing = strings.TrimSpace(cs.Landing)
		if cs.Name == "" || cs.Name == "DIRECT" || cs.Name == "REJECT" || cs.Name == "GLOBAL" || groupNamesOnly[cs.Name] || cs.Front == "" || cs.Landing == "" || cs.Front == cs.Name {
			continue
		}
		if usedChainName[cs.Name] {
			cs.Name = fmt.Sprintf("%s-%d", cs.Name, i+1)
		}
		usedChainName[cs.Name] = true
		cs.ID = sanitizeID(cs.ID)
		if cs.ID == "" || usedChainID[cs.ID] {
			cs.ID = "chain-" + itoa(i+1)
		}
		usedChainID[cs.ID] = true
		var cgs []string
		seenCG := map[string]bool{}
		for _, gn := range cs.Groups {
			gn = strings.TrimSpace(gn)
			if groupNamesOnly[gn] && !seenCG[gn] {
				seenCG[gn] = true
				cgs = append(cgs, gn)
			}
		}
		cs.Groups = cgs
		cleanChains = append(cleanChains, cs)
	}
	s.ChainProxies = cleanChains

	groupTargets := map[string]bool{"DIRECT": true, "REJECT": true}
	for _, g := range s.Groups {
		groupTargets[g.Name] = true
	}
	if !groupTargets[s.DefaultTarget] {
		s.DefaultTarget = "DIRECT"
	}

	// Normalize rule policy mode and proxy target (Issue #11).
	s.RulePolicyMode = strings.ToLower(strings.TrimSpace(s.RulePolicyMode))
	if s.WhitelistMode {
		s.RulePolicyMode = "whitelist"
	} else if s.RulePolicyMode == "whitelist" {
		s.RulePolicyMode = ""
	}
	switch s.RulePolicyMode {
	case "whitelist":
		s.WhitelistMode = true
		s.DefaultTarget = "DIRECT"
	case "outside":
		s.WhitelistMode = false
		if s.DefaultTarget == "DIRECT" || s.DefaultTarget == "REJECT" {
			if t := s.ResolveProxyTarget("PROXY"); t != "" {
				s.DefaultTarget = t
			}
		}
	case "custom":
		s.WhitelistMode = false
	default:
		if s.DefaultTarget != "DIRECT" && s.DefaultTarget != "REJECT" {
			s.RulePolicyMode = "outside"
		} else {
			s.RulePolicyMode = "custom"
		}
	}
	if t := s.ResolveProxyTarget(s.RuleProxyTarget); t != "" {
		s.RuleProxyTarget = t
	} else {
		s.RuleProxyTarget = s.DefaultTarget
	}

	// Normalize scene rules: seed defaults on fresh install and append newly introduced built-in presets
	// (e.g. scene-game-direct) to existing installations with Enabled=false so users can opt in with one click.
	if s.SceneRules == nil {
		s.SceneRules = DefaultSceneRules()
	} else {
		haveSCID := map[string]bool{}
		for _, sc := range s.SceneRules {
			haveSCID[sc.ID] = true
		}
		for _, preset := range DefaultSceneRules() {
			if preset.ID == "scene-game-direct" && !haveSCID[preset.ID] {
				s.SceneRules = append(s.SceneRules, preset)
			}
		}
	}
	seenSC := map[string]bool{}
	var cleanSC []SceneRuleSpec
	for i, sc := range s.SceneRules {
		sc.ID = sanitizeID(sc.ID)
		if sc.ID == "" || seenSC[sc.ID] {
			sc.ID = "scene-u" + itoa(i+1)
		}
		seenSC[sc.ID] = true
		sc.Name = strings.TrimSpace(sc.Name)
		if sc.Name == "" {
			continue
		}
		if !groupTargets[sc.Target] {
			sc.Target = "PROXY"
		}
		var doms []string
		seenDom := map[string]bool{}
		for _, d := range sc.Domains {
			d = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(d, ".")))
			if d != "" && !seenDom[d] {
				seenDom[d] = true
				doms = append(doms, d)
			}
		}
		sc.Domains = doms
		cleanSC = append(cleanSC, sc)
	}
	s.SceneRules = cleanSC

	// Seed & normalize rule providers.
	if s.RuleProviders == nil {
		s.RuleProviders = append([]RuleProviderSpec(nil), RuleProviderCatalog()...)
	} else {
		haveID := map[string]bool{}
		for _, rp := range s.RuleProviders {
			haveID[rp.ID] = true
		}
		for _, preset := range RuleProviderCatalog() {
			if !haveID[preset.ID] {
				s.RuleProviders = append(s.RuleProviders, preset)
			}
		}
	}
	seenRP := map[string]bool{}
	var cleanRP []RuleProviderSpec
	for _, rp := range s.RuleProviders {
		rp.ID = sanitizeID(rp.ID)
		rp.URL = strings.TrimSpace(rp.URL)
		if rp.ID == "" || seenRP[rp.ID] || rp.URL == "" {
			continue
		}
		seenRP[rp.ID] = true
		if rp.Name == "" {
			rp.Name = rp.ID
		}
		if rp.Behavior != "ipcidr" {
			rp.Behavior = "domain"
		}
		if !groupTargets[rp.Target] {
			rp.Target = "PROXY"
		}
		if rp.DownloadVia == "" || !groupTargets[rp.DownloadVia] {
			if rp.Target == "DIRECT" {
				rp.DownloadVia = "DIRECT"
			} else {
				rp.DownloadVia = "PROXY"
			}
		}
		cleanRP = append(cleanRP, rp)
	}
	s.RuleProviders = cleanRP

	// Normalize device policies (dedupe by bare IPv4, clamp mode & target).
	seenDev := map[string]bool{}
	var cleanDev []DevicePolicy
	for _, dp := range s.DevicePolicies {
		ip := strings.TrimSpace(strings.TrimSuffix(dp.IP, "/32"))
		if ip == "" || seenDev[ip] || strings.Contains(ip, "/") || strings.Count(ip, ".") != 3 {
			continue
		}
		seenDev[ip] = true
		dp.IP = ip
		dp.Name = strings.TrimSpace(dp.Name)
		switch dp.Mode {
		case DeviceModeDirect, DeviceModeGlobal, DeviceModeOversea:
		default:
			dp.Mode = DeviceModeDirect
		}
		if dp.Mode == DeviceModeDirect {
			dp.Target = "DIRECT"
		} else if !groupTargets[dp.Target] || dp.Target == "DIRECT" || dp.Target == "REJECT" {
			dp.Target = "PROXY"
		}
		cleanDev = append(cleanDev, dp)
	}
	s.DevicePolicies = cleanDev

	// Clean rule values & targets.
	var cleanRules []RuleItem
	for _, r := range s.Rules {
		r.Value = strings.TrimSpace(strings.TrimSuffix(r.Value, "."))
		if r.Value == "" {
			continue
		}
		if !groupTargets[r.Target] {
			r.Target = "DIRECT"
		}
		switch r.Type {
		case "suffix", "domain", "keyword", "wildcard", "ipc", "src-ipc":
		default:
			r.Type = "suffix"
		}
		cleanRules = append(cleanRules, r)
	}
	s.Rules = cleanRules

	// Normalize user-defined fake-ip-filter entries (deduplicated, comment-free, bounded).
	seenFF := map[string]bool{}
	var cleanFF []string
	for _, raw := range s.FakeIPFilter {
		entry := strings.TrimSpace(raw)
		if entry == "" || strings.HasPrefix(entry, "#") {
			continue
		}
		if hi := strings.Index(entry, " #"); hi >= 0 {
			entry = strings.TrimSpace(entry[:hi])
		}
		entry = strings.TrimSpace(strings.TrimPrefix(entry, "- "))
		entry = strings.Trim(entry, `"'`)
		if entry == "" {
			continue
		}
		key := strings.ToLower(entry)
		if seenFF[key] {
			continue
		}
		seenFF[key] = true
		cleanFF = append(cleanFF, entry)
		if len(cleanFF) >= 256 {
			break
		}
	}
	s.FakeIPFilter = cleanFF
	// Normalize DirectOverrides / ProxyOverrides as plain suffix or =exact domains.
	s.DirectOverrides = NormalizeDomainOverrideList(s.DirectOverrides, 512)
	s.ProxyOverrides = NormalizeDomainOverrideList(s.ProxyOverrides, 512)
	if len(s.DirectOverrides) > 0 && len(s.ProxyOverrides) > 0 {
		directSet := map[string]bool{}
		for _, d := range s.DirectOverrides {
			directSet[d] = true
		}
		cleanPO := make([]string, 0, len(s.ProxyOverrides))
		for _, p := range s.ProxyOverrides {
			if !directSet[p] {
				cleanPO = append(cleanPO, p)
			}
		}
		s.ProxyOverrides = cleanPO
	}

	// Normalize community proxy sources (unique cs- IDs, valid http(s) URLs, supported formats, max 32).
	if len(s.CommunitySources) > 32 {
		s.CommunitySources = s.CommunitySources[:32]
	}
	usedCSID := map[string]bool{}
	usedCSURL := map[string]bool{}
	cleanCS := make([]CommunitySourceSpec, 0, len(s.CommunitySources))
	for i, cs := range s.CommunitySources {
		cs.URL = strings.TrimSpace(cs.URL)
		if !strings.HasPrefix(cs.URL, "http://") && !strings.HasPrefix(cs.URL, "https://") {
			continue
		}
		if usedCSURL[cs.URL] {
			continue
		}
		usedCSURL[cs.URL] = true
		id := "cs-" + sanitizeID(strings.TrimPrefix(strings.TrimSpace(cs.ID), "cs-"))
		if id == "cs-" || usedCSID[id] {
			id = "cs-" + itoa(i+1)
			for usedCSID[id] {
				id += "x"
			}
		}
		cs.ID = id
		usedCSID[cs.ID] = true
		cs.Name = strings.TrimSpace(cs.Name)
		if cs.Name == "" {
			cs.Name = ShortHost(cs.URL)
		}
		cs.Format = InferRuleListFormat(cs.URL, cs.Format)
		if cs.Behavior != "classical" {
			cs.Behavior = "domain"
		}
		if cs.DownloadVia != "PROXY" {
			cs.DownloadVia = "DIRECT"
		}
		cleanCS = append(cleanCS, cs)
	}
	s.CommunitySources = cleanCS
}

// InferRuleListFormat resolves rule-list format from explicit value or URL suffix.
func InferRuleListFormat(rawURL, explicit string) string {
	switch strings.ToLower(strings.TrimSpace(explicit)) {
	case "mrs", "text", "yaml":
		return strings.ToLower(strings.TrimSpace(explicit))
	}
	u := strings.ToLower(strings.TrimSpace(rawURL))
	if q := strings.IndexByte(u, '?'); q >= 0 {
		u = u[:q]
	}
	switch {
	case strings.HasSuffix(u, ".mrs"):
		return "mrs"
	case strings.HasSuffix(u, ".yaml"), strings.HasSuffix(u, ".yml"):
		return "yaml"
	default:
		return "text"
	}
}

// ResolveProxyTarget returns prefer when it names a configured proxy group, otherwise "PROXY"
// if configured, otherwise the first configured proxy group. Returns "" when no proxy group exists.
func (s Settings) ResolveProxyTarget(prefer string) string {
	prefer = strings.TrimSpace(prefer)
	isGroup := func(name string) bool {
		if name == "" || name == "DIRECT" || name == "REJECT" || name == "GLOBAL" {
			return false
		}
		for _, g := range s.Groups {
			if g.Name == name {
				return true
			}
		}
		return false
	}
	if isGroup(prefer) {
		return prefer
	}
	if isGroup("PROXY") {
		return "PROXY"
	}
	for _, g := range s.Groups {
		if isGroup(g.Name) {
			return g.Name
		}
	}
	return ""
}

// ValidOverrideDomain reports whether name is a plain domain suffix (no IP, URL, path or port).
func ValidOverrideDomain(name string) bool {
	if len(name) < 3 || len(name) > 253 || !strings.Contains(name, ".") {
		return false
	}
	if strings.ContainsAny(name, " /\\:@,;?=*") {
		return false
	}
	if net.ParseIP(name) != nil {
		return false
	}
	for _, part := range strings.Split(name, ".") {
		if part == "" || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
		for i := 0; i < len(part); i++ {
			c := part[i]
			if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
				return false
			}
		}
	}
	return true
}

// ParseOverrideTokens parses one string of direct/proxy override input into canonical tokens.
// Supports plain suffix domains, +./*./. prefixes, =domain / DOMAIN,domain exact syntax,
// DOMAIN-SUFFIX,domain syntax; commas, spaces, Chinese commas and newlines separate plain entries.
func ParseOverrideTokens(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if hi := strings.Index(line, " #"); hi >= 0 {
			line = strings.TrimSpace(line[:hi])
		}
		// Clash-style rule line: TYPE,payload[,target]
		if comma := strings.Index(line, ","); comma > 0 {
			head := strings.ToUpper(strings.TrimSpace(line[:comma]))
			if head == "DOMAIN" || head == "DOMAIN-SUFFIX" {
				rest := strings.TrimSpace(line[comma+1:])
				if next := strings.Index(rest, ","); next >= 0 {
					rest = strings.TrimSpace(rest[:next])
				}
				if tok, ok := canonicalOverrideToken(head, rest); ok {
					out = append(out, tok)
				}
				continue
			}
		}
		line = strings.NewReplacer(",", " ", "，", " ").Replace(line)
		for _, rawTok := range strings.Fields(line) {
			if tok, ok := canonicalOverrideToken("", rawTok); ok {
				out = append(out, tok)
			}
		}
	}
	return out
}

func canonicalOverrideToken(clashType, raw string) (string, bool) {
	tok := strings.ToLower(strings.TrimSpace(raw))
	if tok == "" || strings.HasPrefix(tok, "#") {
		return "", false
	}
	exact := clashType == "DOMAIN"
	if clashType == "" && strings.HasPrefix(tok, "=") {
		exact = true
		tok = strings.TrimPrefix(tok, "=")
	}
	tok = strings.TrimPrefix(tok, "+.")
	tok = strings.TrimPrefix(tok, "*.")
	tok = strings.TrimPrefix(tok, ".")
	tok = strings.TrimSuffix(tok, ".")
	if !ValidOverrideDomain(tok) {
		return "", false
	}
	if exact {
		return "=" + tok, true
	}
	return tok, true
}

// NormalizeDomainOverrideList parses direct_overrides / proxy_overrides entries.
// Canonical output keeps exact entries prefixed with "=" and suffix entries as plain lowercase domains.
func NormalizeDomainOverrideList(rawList []string, max int) []string {
	if max <= 0 {
		max = 512
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(rawList))
	for _, raw := range rawList {
		for _, key := range ParseOverrideTokens(raw) {
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, key)
			if len(out) >= max {
				return out
			}
		}
	}
	return out
}

func (s *Settings) GroupNames() map[string]bool {
	m := map[string]bool{"DIRECT": true}
	for _, g := range s.Groups {
		m[g.Name] = true
	}
	return m
}

// SaveUser persists settings atomically into RPKG_DATA_DIR/user_settings.json.
func SaveUser(dataDir string, s Settings) error {
	saveUserMu.Lock()
	defer saveUserMu.Unlock()

	s = s.Clone()
	s.Normalize()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	dst := filepath.Join(dataDir, "user_settings.json")
	tmp, err := os.CreateTemp(dataDir, ".user_settings-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return replaceSettingsFile(tmpPath, dst)
}

var saveUserMu sync.Mutex

func isReservedSelfPort(p int) bool {
	switch p {
	case 1058, 7892, 9119, 17890, 19097:
		return true
	}
	return false
}

func sanitizeID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "-")
}

func nextProviderID(existing []SubProvider) string {
	used := map[string]bool{}
	for _, p := range existing {
		used[p.ID] = true
	}
	for i := 1; i < 1000; i++ {
		c := "sub-" + itoa(i)
		if !used[c] {
			return c
		}
	}
	return "sub-x"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func ShortHost(raw string) string {
	s := raw
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.Index(s, "/"); i >= 0 {
		s = s[:i]
	}
	return s
}
