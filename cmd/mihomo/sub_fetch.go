package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/engine"
	"github.com/kaituai/zteplus-plugin-mihomo/internal/nodes"
	"gopkg.in/yaml.v3"
)

// =====================================================================
// Universal subscription fetcher (Clash YAML / v2ray Base64 / share links)
// Extracts Subscription-Userinfo headers and writes converted YAML for mihomo `type: file`.
// =====================================================================

type subFetchResult struct {
	NodeCount int
	Userinfo  nodes.SubUserinfo
	HasInfo   bool
}

const maxSubscriptionResponseBytes = 8 << 20

func readSubscriptionResponse(r io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxSubscriptionResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxSubscriptionResponseBytes {
		return nil, fmt.Errorf("订阅响应超过 8 MiB 限制")
	}
	return body, nil
}

func subscriptionRequestError(label string, err error) error {
	var requestErr *url.Error
	if errors.As(err, &requestErr) && requestErr.Err != nil {
		return fmt.Errorf("%s失败：%v", label, requestErr.Err)
	}
	return fmt.Errorf("%s失败：%v", label, err)
}

func (a *App) subFetchProxyURL() *url.URL {
	port := a.subFetchPort
	if port <= 0 {
		port = engine.DefaultSubFetchPort
	}
	return &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
}

// selectSubUpdateOutbound points the SUB-UPDATE group at target ("DIRECT" or a proxy group name).
// Best-effort: when the core is starting or in global mode, caller still benefits from listener routing.
func (a *App) selectSubUpdateOutbound(ctx context.Context, target string) {
	target = strings.TrimSpace(target)
	if target == "" {
		return
	}
	_ = a.client.SelectProxy(ctx, "SUB-UPDATE", target)
}

func (a *App) fetchUniversalSubscription(sub config.SubProvider) (subFetchResult, error) {
	a.mu.RLock()
	mode := a.settings.SubUpdateMode
	subGroup := a.settings.SubUpdateGroup
	a.mu.RUnlock()
	if mode == "" {
		mode = config.SubUpdateModeAuto
	}
	if subGroup == "" {
		subGroup = "PROXY"
	}

	// Determine attempt order. The dedicated sub-fetch listener (subFetchProxyURL) routes 100% through
	// SUB-UPDATE group via mihomo's `proxy:` listener binding — it NEVER touches LAN devices or GLOBAL mode!
	type attempt struct {
		label    string
		proxyURL *url.URL // nil = direct from router
		target   string   // group for SUB-UPDATE when proxyURL != nil
	}
	var attempts []attempt
	switch mode {
	case config.SubUpdateModeDirect:
		attempts = []attempt{{label: "直连", proxyURL: nil}}
	case config.SubUpdateModeProxy:
		attempts = []attempt{
			{label: "代理分组 " + subGroup, proxyURL: a.subFetchProxyURL(), target: subGroup},
			{label: "代理分组 PROXY", proxyURL: a.subFetchProxyURL(), target: "PROXY"},
		}
	default: // auto: direct first, then proxy channel automatically when direct is reset/blocked
		attempts = []attempt{
			{label: "直连", proxyURL: nil},
			{label: "代理分组 " + subGroup, proxyURL: a.subFetchProxyURL(), target: subGroup},
			{label: "代理分组 PROXY", proxyURL: a.subFetchProxyURL(), target: "PROXY"},
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	var body []byte
	var res subFetchResult
	var lastErr error
	for _, att := range attempts {
		if att.proxyURL != nil {
			// Ensure core is listening & switch SUB-UPDATE to desired target (best-effort, short timeout).
			pctx, pcancel := context.WithTimeout(ctx, 3*time.Second)
			_ = a.client.Ping(pctx)
			a.selectSubUpdateOutbound(pctx, att.target)
			pcancel()
		}
		clTimeout := 22 * time.Second
		tlsTimeout := 10 * time.Second
		if att.proxyURL == nil {
			// Direct attempt: fail fast (8s) so auto mode switches promptly to proxy channel if blocked/reset.
			clTimeout = 8 * time.Second
			tlsTimeout = 6 * time.Second
		}
		tr := &http.Transport{
			Proxy:               nil,
			DisableKeepAlives:   true,
			TLSHandshakeTimeout: tlsTimeout,
		}
		if att.proxyURL != nil {
			tr.Proxy = http.ProxyURL(att.proxyURL)
		}
		cl := &http.Client{Transport: tr, Timeout: clTimeout}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, sub.URL, nil)
		req.Header.Set("User-Agent", "mihomo/v1.19.36 clash.meta/1.19")
		resp, err := cl.Do(req)
		if err != nil {
			lastErr = subscriptionRequestError(att.label, err)
			continue
		}
		b, readErr := readSubscriptionResponse(resp.Body)
		ct := resp.Header.Get("Content-Type")
		uiHdr := resp.Header.Get("Subscription-Userinfo")
		closeErr := resp.Body.Close()
		if readErr == nil {
			readErr = closeErr
		}
		if readErr != nil {
			lastErr = fmt.Errorf("%s读取失败：%w", att.label, readErr)
			continue
		}
		if resp.StatusCode != 200 {
			lastErr = fmt.Errorf("%s返回 HTTP %d", att.label, resp.StatusCode)
			continue
		}
		parsed, perr := nodes.ParseSubscription(b, ct)
		if perr != nil || len(parsed) == 0 {
			lastErr = fmt.Errorf("%s未解析到支持的节点（链接可能已失效或格式不对）", att.label)
			continue
		}
		raw, merr := yaml.Marshal(map[string]any{"proxies": parsed})
		if merr != nil {
			lastErr = merr
			continue
		}
		body = raw
		res.NodeCount = len(parsed)
		if ui, ok := nodes.ParseSubscriptionUserinfo(uiHdr); ok {
			res.Userinfo = ui
			res.HasInfo = true
		}
		log.Printf("[sub] provider %s fetched via %s (%d nodes; by type: %s)", sub.ID, att.label, res.NodeCount, protocolSummary(parsed))
		break
	}
	if len(body) == 0 {
		if lastErr == nil {
			lastErr = fmt.Errorf("订阅拉取失败")
		}
		return res, lastErr
	}

	a.writeSubProviderFiles(sub.ID, body)
	return res, nil
}

// protocolSummary returns a compact per-protocol node count summary for subscription fetch logs
// so operators can see at a glance when an airport returns only a subset of protocols (e.g. 0 HY2).
func protocolSummary(proxies []nodes.Proxy) string {
	counts := map[string]int{}
	for _, p := range proxies {
		t := strings.ToUpper(strings.TrimSpace(fmt.Sprint(p["type"])))
		counts[t]++
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, counts[k]))
	}
	return strings.Join(parts, ", ")
}

func (a *App) refreshSubscriptions(targetID string) (succeeded int, failed int) {
	// Serialize subscription refreshes so repeated clicks / scheduler overlap never pile up
	// parallel HTTP fetches and concurrent PUT /configs?force=true reload storms.
	a.subRefreshMu.Lock()
	defer a.subRefreshMu.Unlock()
	a.mu.RLock()
	var targets []config.SubProvider
	for _, p := range a.settings.SubProviders {
		if !p.Enabled || strings.TrimSpace(p.URL) == "" {
			continue
		}
		if targetID == "" || p.ID == targetID {
			targets = append(targets, p)
		}
	}
	a.mu.RUnlock()
	if len(targets) == 0 {
		return 0, 0
	}

	type outcome struct {
		id  string
		res subFetchResult
		err error
	}
	results := make([]outcome, 0, len(targets))
	for _, sub := range targets {
		res, err := a.fetchUniversalSubscription(sub)
		if err != nil {
			log.Printf("universal fetch provider %s (%s) failed: %v", sub.ID, sub.Name, err)
			failed++
		} else {
			succeeded++
		}
		results = append(results, outcome{id: sub.ID, res: res, err: err})
	}

	now := time.Now()
	a.mu.Lock()
	for _, oc := range results {
		for i := range a.settings.SubProviders {
			if a.settings.SubProviders[i].ID != oc.id {
				continue
			}
			sp := &a.settings.SubProviders[i]
			if oc.err != nil {
				sp.LastError = oc.err.Error()
			} else {
				sp.LastError = ""
				sp.UpdatedAt = now
				sp.NodeCount = oc.res.NodeCount
				if oc.res.HasInfo {
					sp.UploadBytes = oc.res.Userinfo.Upload
					sp.DownloadBytes = oc.res.Userinfo.Download
					sp.TotalBytes = oc.res.Userinfo.Total
					sp.ExpireAt = oc.res.Userinfo.Expire
				}
			}
		}
	}
	a.mu.Unlock()
	a.saveCurrentSettings()

	if succeeded > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := a.applyEngine(ctx); err != nil {
			log.Printf("reload after subscription refresh: %v", err)
		}
		cancel()
	} else if failed > 0 {
		a.notifyIf("sub_failure", "mihomo-sub-fail", "mihomo 订阅更新失败",
			fmt.Sprintf("共 %d 个订阅源拉取失败，当前继续使用本地缓存节点。", failed), "warn", 6*time.Hour)
	}
	return succeeded, failed
}

func (a *App) runSubscriptionScheduler(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now()
			a.mu.RLock()
			var due []string
			for _, p := range a.settings.SubProviders {
				if !p.Enabled || p.URL == "" {
					continue
				}
				interval := time.Duration(max(3600, p.IntervalSec)) * time.Second
				if p.UpdatedAt.IsZero() || now.Sub(p.UpdatedAt) >= interval {
					due = append(due, p.ID)
				}
			}
			a.mu.RUnlock()
			for _, id := range due {
				if ctx.Err() != nil {
					return
				}
				a.refreshSubscriptions(id)
			}
		}
	}
}
