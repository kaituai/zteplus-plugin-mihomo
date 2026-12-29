package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	default: // auto: direct first, then proxy channel automatically when direct is reset/blocked/404? (404 is link error, don't waste proxy)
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
			TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
		}
		if att.proxyURL != nil {
			tr.Proxy = http.ProxyURL(att.proxyURL)
		}
		cl := &http.Client{Transport: tr, Timeout: clTimeout}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, sub.URL, nil)
		req.Header.Set("User-Agent", "clash.meta/1.19")
		resp, err := cl.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("%s失败：%v", att.label, err)
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		ct := resp.Header.Get("Content-Type")
		uiHdr := resp.Header.Get("Subscription-Userinfo")
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			lastErr = fmt.Errorf("%s返回 HTTP %d", att.label, resp.StatusCode)
			// HTTP 404/401/403 from BOTH direct and proxy means subscription URL itself is invalid/expired;
			// still try proxy once in auto mode for IP-geo restrictions, but break immediately after first proxy 404.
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
		log.Printf("[sub] provider %s fetched via %s (%d nodes)", sub.ID, att.label, res.NodeCount)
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

// =====================================================================
// mihomo core version check, custom-mirror online update & local file hot-upgrade
// =====================================================================

type coreUpgradeState struct {
	mu        sync.Mutex
	Running   bool   `json:"running"`
	Op        string `json:"op,omitempty"`
	Stage     string `json:"stage"`
	Message   string `json:"message"`
	Progress  int    `json:"progress"`
	Latest    string `json:"latest,omitempty"`
	AssetURL  string `json:"asset_url,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

var upgState = &coreUpgradeState{Stage: "idle"}

func (a *App) getCurrentCoreVersion(ctx context.Context) string {
	v, err := a.client.CoreVersion(ctx)
	if err != nil || v == "" {
		return "unknown"
	}
	return v
}

func normalizeVer(s string) string {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	s = strings.TrimSuffix(s, "-lean")
	return s
}

func (a *App) handleCoreVersionGet(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	cur := a.getCurrentCoreVersion(ctx)
	a.mu.RLock()
	bundled := a.bundledCoreVer
	mirror := a.settings.CoreMirrorURL
	a.mu.RUnlock()
	upgState.mu.Lock()
	defer upgState.mu.Unlock()
	hasUpd := upgState.Latest != "" && normalizeVer(upgState.Latest) != normalizeVer(cur) && cur != "unknown"
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"current":         cur,
		"bundled":         bundled,
		"latest":          upgState.Latest,
		"has_update":      hasUpd,
		"hot_upgraded":    bundled != "" && cur != "unknown" && normalizeVer(cur) != normalizeVer(bundled),
		"core_mirror_url": mirror,
		"running":         upgState.Running,
		"stage":           upgState.Stage,
		"message":         upgState.Message,
		"progress":        upgState.Progress,
		"updated_at":      upgState.UpdatedAt,
	})
}

func (a *App) queryLatestRelease(ctx context.Context) (tag, assetURL string, err error) {
	transports := []*http.Transport{
		{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", a.httpPort)}), DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		{Proxy: nil, DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}
	var b []byte
	var statusCode int
	for _, tr := range transports {
		cl := &http.Client{Transport: tr, Timeout: 15 * time.Second}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/MetaCubeX/mihomo/releases/latest", nil)
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "mihomo-plugin-updater")
		resp, derr := cl.Do(req)
		if derr != nil {
			err = derr
			continue
		}
		b, _ = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		statusCode = resp.StatusCode
		resp.Body.Close()
		if statusCode == 200 {
			err = nil
			break
		}
		err = fmt.Errorf("HTTP %d", statusCode)
	}
	var rel struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err != nil || json.Unmarshal(b, &rel) != nil || rel.TagName == "" {
		if err != nil {
			return "", "", fmt.Errorf("查询失败：%w", err)
		}
		return "", "", fmt.Errorf("GitHub 返回异常（HTTP %d）", statusCode)
	}
	for _, as := range rel.Assets {
		if strings.HasPrefix(as.Name, "mihomo-linux-arm64-") && strings.HasSuffix(as.Name, ".gz") {
			assetURL = as.URL
			break
		}
	}
	if assetURL == "" {
		assetURL = fmt.Sprintf("https://github.com/MetaCubeX/mihomo/releases/download/%s/mihomo-linux-arm64-%s.gz", rel.TagName, rel.TagName)
	}
	return rel.TagName, assetURL, nil
}

func (a *App) handleCoreVersionCheck(w http.ResponseWriter, r *http.Request) {
	upgState.mu.Lock()
	if upgState.Running {
		upgState.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已有版本任务正在进行中"})
		return
	}
	upgState.Running = true
	upgState.Op = "check"
	upgState.Stage = "checking"
	upgState.Message = "正在查询 GitHub 最新 mihomo 内核版本…"
	upgState.Progress = 20
	upgState.mu.Unlock()

	go func() {
		tag, assetURL, err := a.queryLatestRelease(context.Background())
		upgState.mu.Lock()
		defer upgState.mu.Unlock()
		upgState.Running = false
		upgState.Op = ""
		if err != nil {
			upgState.Stage = "error"
			upgState.Progress = 0
			upgState.Message = err.Error()
			return
		}
		upgState.Latest = tag
		upgState.AssetURL = assetURL
		upgState.Stage = "idle"
		upgState.Progress = 100
		upgState.Message = "已获取最新版本 " + tag
		upgState.UpdatedAt = time.Now().Format("2006-01-02 15:04")
	}()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已开始检查 mihomo 最新内核版本"})
}

type coreDownloadSrc struct {
	label string
	url   string
	proxy bool
}

func buildCoreDownloadSources(assetURL, customMirror string) []coreDownloadSrc {
	var out []coreDownloadSrc
	seen := map[string]bool{}
	add := func(label, u string, proxy bool) {
		key := u + "|" + fmt.Sprint(proxy)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, coreDownloadSrc{label: label, url: u, proxy: proxy})
	}
	m := strings.TrimSpace(customMirror)
	if m != "" {
		if !strings.HasSuffix(m, "/") {
			m += "/"
		}
		add("自定义镜像（代理通道）", m+assetURL, true)
		add("自定义镜像（直连）", m+assetURL, false)
	}
	add("gh-proxy 加速源（代理通道）", "https://gh-proxy.com/"+assetURL, true)
	add("GitHub 官方源（代理通道）", assetURL, true)
	add("gh-proxy 加速源（直连）", "https://gh-proxy.com/"+assetURL, false)
	return out
}

const minStagingBytes = 16 * 1024 * 1024

func (a *App) coreStagingPath() (string, error) {
	cands := []string{
		"/var/tmp/zteplus-mihomo-core/.stage",
		filepath.Join(a.runDir, "cache", ".stage"),
		"/tmp/mihomo-stage",
	}
	if envDir := strings.TrimSpace(os.Getenv("MIHOMO_STAGE_DIR")); envDir != "" {
		cands = append([]string{envDir}, cands...)
	}
	bestDir := ""
	var bestFree uint64
	for _, dir := range cands {
		_ = os.MkdirAll(dir, 0o755)
		avail, err := dirFreeBytes(dir)
		if err != nil {
			continue
		}
		if avail > bestFree {
			bestFree = avail
			bestDir = dir
		}
	}
	if bestDir == "" || bestFree < minStagingBytes {
		return "", fmt.Errorf("临时暂存空间不足（最大可用 %.1f MiB，存放压缩内核包至少需要 %.1f MiB）", float64(bestFree)/1048576.0, float64(minStagingBytes)/1048576.0)
	}
	return filepath.Join(bestDir, "mihomo.staging.gz"), nil
}

// stageAndValidateCoreGz saves an uploaded or downloaded .gz (or raw ARM64 ELF compressed on the fly)
// into a compact ~15-22 MiB staging .gz file, then streams-verifies full gzip integrity & ARM64 ELF header
// BEFORE touching the currently running mihomo process.
func stageAndValidateCoreGz(src io.Reader, stageGzPath string, onBytes func(int64)) (int64, error) {
	var magic [4]byte
	if _, err := io.ReadFull(src, magic[:]); err != nil {
		return 0, fmt.Errorf("内核文件为空或读取失败：%w", err)
	}
	combined := io.MultiReader(bytes.NewReader(magic[:]), src)

	tmpStage := stageGzPath + ".tmp"
	_ = os.Remove(tmpStage)
	out, err := os.OpenFile(tmpStage, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}

	var stagedBytes int64
	buf := make([]byte, 32*1024)
	lastReport := time.Now()

	switch {
	case magic[0] == 0x1f && magic[1] == 0x8b:
		// Already gzip: copy compressed stream directly to staging (~15-22 MiB).
		lim := io.LimitReader(combined, 45<<20)
		for {
			n, rerr := lim.Read(buf)
			if n > 0 {
				if _, werr := out.Write(buf[:n]); werr != nil {
					out.Close()
					_ = os.Remove(tmpStage)
					return 0, werr
				}
				stagedBytes += int64(n)
				if onBytes != nil && time.Since(lastReport) >= 350*time.Millisecond {
					lastReport = time.Now()
					onBytes(stagedBytes)
				}
			}
			if rerr != nil {
				if rerr != io.EOF {
					out.Close()
					_ = os.Remove(tmpStage)
					return 0, rerr
				}
				break
			}
		}
	case magic == [4]byte{0x7f, 'E', 'L', 'F'}:
		// Raw ELF uploaded: fast-gzip into staging file so tmpfs stays compact.
		gw, _ := gzip.NewWriterLevel(out, gzip.BestSpeed)
		lim := io.LimitReader(combined, 96<<20)
		for {
			n, rerr := lim.Read(buf)
			if n > 0 {
				if _, werr := gw.Write(buf[:n]); werr != nil {
					_ = gw.Close()
					out.Close()
					_ = os.Remove(tmpStage)
					return 0, werr
				}
				stagedBytes += int64(n)
				if onBytes != nil && time.Since(lastReport) >= 350*time.Millisecond {
					lastReport = time.Now()
					onBytes(stagedBytes / 3)
				}
			}
			if rerr != nil {
				if rerr != io.EOF {
					_ = gw.Close()
					out.Close()
					_ = os.Remove(tmpStage)
					return 0, rerr
				}
				break
			}
		}
		if cerr := gw.Close(); cerr != nil {
			out.Close()
			_ = os.Remove(tmpStage)
			return 0, cerr
		}
	default:
		out.Close()
		_ = os.Remove(tmpStage)
		return 0, fmt.Errorf("文件格式不支持：请上传官方 mihomo-linux-arm64-*.gz 或 ARM64 ELF 二进制")
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpStage)
		return 0, err
	}

	// Pre-verify full gzip stream + ARM64 ELF header without allocating extra tmpfs space.
	rawSize, verr := verifyGzippedARM64ELF(tmpStage)
	if verr != nil {
		_ = os.Remove(tmpStage)
		return 0, verr
	}
	if err := os.Rename(tmpStage, stageGzPath); err != nil {
		_ = os.Remove(tmpStage)
		return 0, err
	}
	return rawSize, nil
}

func verifyGzippedARM64ELF(gzPath string) (int64, error) {
	f, err := os.Open(gzPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, fmt.Errorf("gzip 校验失败：%w", err)
	}
	defer gz.Close()

	var hdr [20]byte
	if _, err := io.ReadFull(gz, hdr[:]); err != nil {
		return 0, fmt.Errorf("内核文件过短或已损坏：%w", err)
	}
	if hdr[0] != 0x7f || hdr[1] != 'E' || hdr[2] != 'L' || hdr[3] != 'F' || hdr[4] != 2 || (uint16(hdr[18])|uint16(hdr[19])<<8) != 183 {
		return 0, fmt.Errorf("校验失败：文件内容非合法 Linux ARM64 ELF 可执行文件")
	}
	rest, err := io.Copy(io.Discard, io.LimitReader(gz, 96<<20))
	if err != nil {
		return 0, fmt.Errorf("gzip 数据流不完整或损坏：%w", err)
	}
	return int64(len(hdr)) + rest, nil
}

func verifyELFAtPath(p string) (int64, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return 0, err
	}
	fh, err := os.Open(p)
	if err != nil {
		return 0, err
	}
	defer fh.Close()
	var hdr [20]byte
	if _, err := io.ReadFull(fh, hdr[:]); err != nil {
		return 0, err
	}
	if hdr[0] != 0x7f || hdr[1] != 'E' || hdr[2] != 'L' || hdr[3] != 'F' || hdr[4] != 2 || (uint16(hdr[18])|uint16(hdr[19])<<8) != 183 {
		return 0, fmt.Errorf("not ARM64 ELF")
	}
	return fi.Size(), nil
}

func unpackGzToExecutable(gzPath, dstPath string) error {
	// Unpack via child helper that writes tmpfs pages in root memory cgroup so plugin cgroup usage stays low.
	_, err := extractFileUnpackHelper(gzPath, dstPath, "gz")
	return err
}

func (a *App) restoreBundledCore(dstPath string) error {
	if err := a.extractBundledCoreFromPkg(dstPath); err == nil {
		return nil
	}
	// Fallback to curl from running local mixed port is not needed; try pure Go file reader again after removing stale part.
	_ = os.Remove(dstPath + ".part")
	return a.extractBundledCoreFromPkg(dstPath)
}

// activateStagedCoreGz stops mihomo, deletes old ELF to free full tmpfs headroom, unpacks staged .gz,
// boots & verifies /version, and automatically rolls back to the bundled package core if boot fails.
func (a *App) activateStagedCoreGz(stageGzPath, expectedTag string) (string, error) {
	defer os.Remove(stageGzPath)

	// Pre-check raw ELF size inside staged .gz BEFORE touching the running mihomo process.
	rawELFSize, verr := verifyGzippedARM64ELF(stageGzPath)
	if verr != nil {
		return "", fmt.Errorf("内核压缩包预校验失败：%w", verr)
	}

	curPath := a.getMihomoPath()
	// If target directory cannot fit rawELFSize, migrate to a tmpfs directory that can.
	targetPath := curPath
	if err := ensureDirCapacityForBytes(filepath.Dir(curPath), uint64(rawELFSize)); err != nil {
		altDir := a.pickLargestTmpfsDir(uint64(rawELFSize))
		if altDir == "" {
			return "", fmt.Errorf("内存盘剩余空间不足以容纳该内核（解压后约 %.1f MiB），已保留当前正常运行的内核。建议使用本插件内置/精简原生低内存内核（约 35 MiB）。", float64(rawELFSize)/1048576.0)
		}
		targetPath = filepath.Join(altDir, "mihomo")
	}
	_ = os.MkdirAll(filepath.Dir(targetPath), 0o755)

	a.coreSwapMu.Lock()
	a.stopCoreAndWait()
	_ = os.Remove(curPath)
	_ = os.Remove(curPath + ".stamp")
	_ = os.Remove(curPath + ".bak")
	_ = os.Remove(curPath + ".part")
	if targetPath != curPath {
		_ = os.Remove(targetPath)
		_ = os.Remove(targetPath + ".part")
	}

	if err := unpackGzToExecutable(stageGzPath, targetPath); err != nil {
		_ = a.restoreBundledCore(curPath)
		a.setMihomoPath(curPath)
		a.coreSwapMu.Unlock()
		return "", fmt.Errorf("解压替换新内核失败（已恢复插件内置内核）：%w", err)
	}
	a.setMihomoPath(targetPath)
	a.coreSwapMu.Unlock()

	a.startSupervisor()
	a.requestFastCoreRestart()

	upgState.mu.Lock()
	upgState.Stage = "restarting"
	upgState.Message = "正在启动新内核并验证版本号…"
	upgState.Progress = 93
	upgState.mu.Unlock()

	verifiedVer := ""
	for i := 0; i < 24; i++ {
		time.Sleep(1 * time.Second)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		ver := a.getCurrentCoreVersion(ctx)
		cancel()
		if ver != "unknown" && ver != "" {
			if expectedTag == "" || normalizeVer(ver) == normalizeVer(expectedTag) || strings.HasPrefix(normalizeVer(ver), normalizeVer(expectedTag)+"-") {
				verifiedVer = ver
				break
			}
		}
	}
	if verifiedVer == "" {
		a.coreSwapMu.Lock()
		a.stopCoreAndWait()
		_ = a.restoreBundledCore(curPath)
		a.setMihomoPath(curPath)
		a.coreSwapMu.Unlock()
		a.notifyIf("core_upgrade", "mihomo-core-rollback", "mihomo 内核升级已自动回滚",
			fmt.Sprintf("新内核 %s 启动验证未通过，已自动恢复插件内置版本。", expectedTag), "warn", 0)
		return "", fmt.Errorf("新版本内核启动异常，已自动恢复插件内置版本")
	}
	return verifiedVer, nil
}

func ensureDirCapacityForBytes(dir string, needBytes uint64) error {
	avail, err := dirFreeBytes(dir)
	if err != nil {
		return err
	}
	if avail < needBytes+(8<<20) {
		return fmt.Errorf("insufficient tmpfs space (avail=%.1f MiB, need=%.1f MiB)", float64(avail)/1048576.0, float64(needBytes+(8<<20))/1048576.0)
	}
	return nil
}

func (a *App) pickLargestTmpfsDir(needBytes uint64) string {
	cands := []string{
		"/var/tmp/zteplus-mihomo-core",
		filepath.Join(a.runDir, "core-bin"),
		"/tmp/mihomo-core",
	}
	best := ""
	var bestAvail uint64
	for _, d := range cands {
		_ = os.MkdirAll(d, 0o755)
		av, err := dirFreeBytes(d)
		if err == nil && av > bestAvail {
			bestAvail = av
			best = d
		}
	}
	if best != "" && bestAvail >= needBytes+(8<<20) {
		return best
	}
	return ""
}

func (a *App) handleCoreVersionUpdate(w http.ResponseWriter, r *http.Request) {
	upgState.mu.Lock()
	if upgState.Running {
		upgState.mu.Unlock()
		writeErr(w, http.StatusBadRequest, fmt.Errorf("已有内核升级任务正在执行"))
		return
	}
	upgState.Running = true
	upgState.Op = "update"
	upgState.Stage = "checking"
	upgState.Message = "正在确认最新版本…"
	upgState.Progress = 5
	upgState.mu.Unlock()

	a.mu.RLock()
	customMirror := a.settings.CoreMirrorURL
	a.mu.RUnlock()

	go func() {
		fail := func(msg string) {
			upgState.mu.Lock()
			upgState.Running = false
			upgState.Op = ""
			upgState.Stage = "error"
			upgState.Message = msg
			upgState.mu.Unlock()
		}

		tag, assetURL, err := a.queryLatestRelease(context.Background())
		if err != nil {
			fail("获取最新版本信息失败：" + err.Error())
			return
		}
		upgState.mu.Lock()
		upgState.Latest = tag
		upgState.AssetURL = assetURL
		upgState.mu.Unlock()

		stagePath, serr := a.coreStagingPath()
		if serr != nil {
			fail(serr.Error())
			return
		}
		_ = os.Remove(stagePath)

		srcs := buildCoreDownloadSources(assetURL, customMirror)
		var lastErr error
		downloaded := false
		for idx, s := range srcs {
			upgState.mu.Lock()
			upgState.Stage = "downloading"
			upgState.Message = fmt.Sprintf("正在从 %s 下载 %s（源 %d/%d）…", s.label, tag, idx+1, len(srcs))
			upgState.Progress = 12
			upgState.mu.Unlock()

			rawSz, derr := downloadGzToStage(s.url, stagePath, s.proxy, a.httpPort, 25*time.Minute, func(gzGot int64) {
				pct := 12 + int(gzGot*70/(22*1024*1024))
				if pct > 82 {
					pct = 82
				}
				upgState.mu.Lock()
				if upgState.Running {
					upgState.Progress = pct
					upgState.Message = fmt.Sprintf("正在下载压缩包（%s）：已接收 %.1f MB", s.label, float64(gzGot)/1048576.0)
				}
				upgState.mu.Unlock()
			})
			if derr == nil && rawSz > 10*1024*1024 {
				downloaded = true
				break
			}
			lastErr = derr
			_ = os.Remove(stagePath)
		}
		if !downloaded {
			fail("所有下载源均失败，最后错误：" + fmt.Sprint(lastErr))
			return
		}

		upgState.mu.Lock()
		upgState.Stage = "installing"
		upgState.Message = "ARM64 ELF 校验通过，正在原子替换并重启…"
		upgState.Progress = 86
		upgState.mu.Unlock()

		verifiedVer, ierr := a.activateStagedCoreGz(stagePath, tag)
		if ierr != nil {
			fail(ierr.Error())
			return
		}

		upgState.mu.Lock()
		upgState.Running = false
		upgState.Op = ""
		upgState.Stage = "done"
		upgState.Progress = 100
		upgState.UpdatedAt = time.Now().Format("2006-01-02 15:04")
		upgState.Message = "内核已在线热升级到 " + verifiedVer + "（重启路由器后将恢复插件内置版）"
		upgState.mu.Unlock()

		a.notifyIf("core_upgrade", "mihomo-core-upgrade", "mihomo 内核已热升级",
			fmt.Sprintf("mihomo 内核已在线升级至 %s 并验证通过。", verifiedVer), "info", 0)
	}()

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "内核在线升级已在后台开始"})
}

// handleCoreVersionUpload stages an uploaded mihomo-linux-arm64-*.gz (or raw ARM64 ELF),
// validates integrity BEFORE stopping the running core, then performs zero-double-ELF swap & rollback guard.
func (a *App) handleCoreVersionUpload(w http.ResponseWriter, r *http.Request) {
	upgState.mu.Lock()
	if upgState.Running {
		upgState.mu.Unlock()
		writeErr(w, http.StatusBadRequest, fmt.Errorf("已有内核升级任务正在执行"))
		return
	}
	upgState.Running = true
	upgState.Op = "upload"
	upgState.Stage = "downloading"
	upgState.Message = "正在接收并校验本地上传的内核文件…"
	upgState.Progress = 25
	upgState.mu.Unlock()

	fail := func(code int, msg string) {
		upgState.mu.Lock()
		upgState.Running = false
		upgState.Op = ""
		upgState.Stage = "error"
		upgState.Progress = 0
		upgState.Message = msg
		upgState.mu.Unlock()
		writeErr(w, code, fmt.Errorf("%s", msg))
	}

	stagePath, serr := a.coreStagingPath()
	if serr != nil {
		fail(http.StatusInsufficientStorage, serr.Error())
		return
	}
	_ = os.Remove(stagePath)

	mr, err := r.MultipartReader()
	if err != nil {
		fail(http.StatusBadRequest, "请使用 multipart/form-data 上传 .gz 或 ARM64 二进制内核文件")
		return
	}
	var filePart io.Reader
	for {
		part, perr := mr.NextPart()
		if perr == io.EOF {
			break
		}
		if perr != nil {
			fail(http.StatusBadRequest, "读取上传数据失败："+perr.Error())
			return
		}
		if part.FormName() == "file" || part.FileName() != "" {
			filePart = io.LimitReader(part, 72<<20)
			break
		}
		_ = part.Close()
	}
	if filePart == nil {
		fail(http.StatusBadRequest, "未找到上传文件字段 file")
		return
	}

	rawSize, werr := stageAndValidateCoreGz(filePart, stagePath, func(got int64) {
		pct := 25 + int(got*55/(22*1024*1024))
		if pct > 80 {
			pct = 80
		}
		upgState.mu.Lock()
		upgState.Progress = pct
		upgState.Message = fmt.Sprintf("正在暂存并校验本地内核：%.1f MB", float64(got)/1048576.0)
		upgState.mu.Unlock()
	})
	if werr != nil || rawSize < 10*1024*1024 {
		_ = os.Remove(stagePath)
		if werr == nil {
			werr = fmt.Errorf("内核文件解压后体积过小（%.1f MB），非完整 mihomo 二进制", float64(rawSize)/1048576.0)
		}
		fail(http.StatusBadRequest, werr.Error())
		return
	}

	upgState.mu.Lock()
	upgState.Stage = "installing"
	upgState.Message = "本地内核 ARM64 ELF 校验通过，正在原子替换并重启…"
	upgState.Progress = 86
	upgState.mu.Unlock()

	verifiedVer, ierr := a.activateStagedCoreGz(stagePath, "")
	if ierr != nil {
		fail(http.StatusBadGateway, ierr.Error())
		return
	}

	upgState.mu.Lock()
	upgState.Running = false
	upgState.Op = ""
	upgState.Stage = "done"
	upgState.Progress = 100
	upgState.UpdatedAt = time.Now().Format("2006-01-02 15:04")
	upgState.Message = "本地内核热替换成功，当前运行版本：" + verifiedVer + "（重启路由器后恢复内置版）"
	upgState.mu.Unlock()

	a.notifyIf("core_upgrade", "mihomo-core-upgrade", "mihomo 本地内核已热替换",
		fmt.Sprintf("已通过本地上传替换 mihomo 内核为 %s 并验证启动正常。", verifiedVer), "info", 0)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": verifiedVer,
		"message": "本地内核热替换成功，当前版本：" + verifiedVer,
	})
}

func downloadGzToStage(rawURL, stagePath string, useProxy bool, httpPort int, timeout time.Duration, onBytes func(int64)) (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	tr := &http.Transport{
		Proxy:               nil,
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: 15 * time.Second,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
	}
	if useProxy {
		tr.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", httpPort)})
	}
	cl := &http.Client{Transport: tr}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	req.Header.Set("User-Agent", "mihomo-plugin-updater")
	resp, err := cl.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return stageAndValidateCoreGz(io.LimitReader(resp.Body, 45<<20), stagePath, onBytes)
}
