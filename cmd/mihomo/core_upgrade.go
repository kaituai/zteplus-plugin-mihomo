package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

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

func (a *App) queryLatestRelease(ctx context.Context) (tag, assetURL, assetSHA256 string, assetSize int64, err error) {
	transportFactories := []func() *http.Transport{
		func() *http.Transport {
			return &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", a.httpPort)}), DisableKeepAlives: true}
		},
		func() *http.Transport {
			return &http.Transport{Proxy: nil, DisableKeepAlives: true}
		},
	}
	var b []byte
	var statusCode int
	for _, makeTransport := range transportFactories {
		tr := makeTransport()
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
			tr.CloseIdleConnections()
			err = nil
			break
		}
		tr.CloseIdleConnections()
		err = fmt.Errorf("HTTP %d", statusCode)
	}
	var rel struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name   string `json:"name"`
			URL    string `json:"browser_download_url"`
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
		} `json:"assets"`
	}
	if err != nil || json.Unmarshal(b, &rel) != nil || rel.TagName == "" {
		if err != nil {
			return "", "", "", 0, fmt.Errorf("查询失败：%w", err)
		}
		return "", "", "", 0, fmt.Errorf("GitHub 返回异常（HTTP %d）", statusCode)
	}
	for _, as := range rel.Assets {
		if as.Name == "mihomo-linux-arm64-"+rel.TagName+".gz" {
			assetURL = as.URL
			assetSHA256 = strings.TrimPrefix(as.Digest, "sha256:")
			assetSize = as.Size
			break
		}
	}
	if !isTrustedGitHubAssetURL(assetURL) || !isSHA256Hex(assetSHA256) || assetSize <= 0 || assetSize > 45<<20 {
		return "", "", "", 0, fmt.Errorf("GitHub 发行版缺少可信的 ARM64 内核下载地址、SHA-256 或文件大小")
	}
	return rel.TagName, assetURL, assetSHA256, assetSize, nil
}

func isTrustedGitHubAssetURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Hostname(), "github.com") || u.User != nil {
		return false
	}
	return strings.HasPrefix(u.Path, "/MetaCubeX/mihomo/releases/download/")
}

func isSecureDownloadURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

func isSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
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
		tag, assetURL, _, _, err := a.queryLatestRelease(context.Background())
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
	if !isTrustedGitHubAssetURL(assetURL) {
		return nil
	}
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
		if mirrorURL, err := url.Parse(m); err == nil && mirrorURL.Scheme == "https" && mirrorURL.Host != "" && mirrorURL.User == nil {
			add("自定义镜像（代理通道）", m+assetURL, true)
			add("自定义镜像（直连）", m+assetURL, false)
		}
	}
	add("gh-proxy 加速源（代理通道）", "https://gh-proxy.com/"+assetURL, true)
	add("GitHub 官方源（代理通道）", assetURL, true)
	add("gh-proxy 加速源（直连）", "https://gh-proxy.com/"+assetURL, false)
	add("ghproxy.net 加速源（直连）", strings.Replace(assetURL, "https://github.com/", "https://ghproxy.net/https://github.com/", 1), false)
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
	curELFSize, currentErr := verifyELFAtPath(curPath)
	if currentErr != nil {
		return "", fmt.Errorf("无法校验当前内核以建立安全回滚点：%w", currentErr)
	}
	// If replacement and its rollback copy cannot coexist in the current directory, stage the
	// replacement in another tmpfs directory while preserving the running ELF.
	targetPath := curPath
	needBytes := uint64(rawELFSize + int64(8<<20))
	if dir, err := dirFreeBytes(filepath.Dir(curPath)); err != nil || dir < needBytes+uint64(curELFSize) {
		altDir := a.pickLargestTmpfsDir(uint64(rawELFSize))
		if altDir == "" {
			return "", fmt.Errorf("内存盘剩余空间不足以容纳该内核（解压后约 %.1f MiB），已保留当前正常运行的内核。建议使用本插件内置/精简原生低内存内核（约 35 MiB）。", float64(rawELFSize)/1048576.0)
		}
		if filepath.Clean(altDir) == filepath.Clean(filepath.Dir(curPath)) {
			return "", fmt.Errorf("当前内存盘无法同时保留运行内核和升级回滚副本，已保留当前内核")
		}
		targetPath = filepath.Join(altDir, "mihomo")
	}
	_ = os.MkdirAll(filepath.Dir(targetPath), 0o755)

	a.coreSwapMu.Lock()
	if !a.stopCoreAndWait() {
		a.coreSwapMu.Unlock()
		return "", fmt.Errorf("等待 mihomo 退出超时，未替换当前内核")
	}
	backupPath := curPath + ".rollback"
	if _, err := os.Stat(backupPath); err == nil {
		if removeErr := os.Remove(backupPath); removeErr != nil {
			a.coreSwapMu.Unlock()
			return "", fmt.Errorf("清理上次升级回滚文件失败：%w", removeErr)
		}
	}
	if err := os.Rename(curPath, backupPath); err != nil {
		a.coreSwapMu.Unlock()
		return "", fmt.Errorf("无法安全保留当前内核用于回滚：%w", err)
	}
	_ = os.Remove(curPath + ".stamp")
	_ = os.Remove(curPath + ".bak")
	_ = os.Remove(curPath + ".part")
	if targetPath != curPath {
		_ = os.Remove(targetPath)
		_ = os.Remove(targetPath + ".part")
	}

	if err := unpackGzToExecutable(stageGzPath, targetPath); err != nil {
		restoreErr := os.Rename(backupPath, curPath)
		if restoreErr != nil {
			restoreErr = a.restoreBundledCore(curPath)
		}
		a.setMihomoPath(curPath)
		a.coreSwapMu.Unlock()
		if restoreErr != nil {
			a.startSupervisorSafely()
			return "", fmt.Errorf("解压新内核失败，恢复旧内核也失败：新内核错误（%v），恢复错误（%v）", err, restoreErr)
		}
		a.startSupervisorSafely()
		return "", fmt.Errorf("解压替换新内核失败，已恢复此前运行内核：%w", err)
	}
	a.setMihomoPath(targetPath)
	a.coreSwapMu.Unlock()

	a.startSupervisor()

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
		restoreErr := error(nil)
		if !a.stopCoreAndWait() {
			restoreErr = fmt.Errorf("等待失败版本内核退出超时")
		} else {
			_ = os.Remove(targetPath)
			_ = os.Remove(targetPath + ".part")
			if targetPath != curPath {
				restoreErr = os.Rename(backupPath, curPath)
				if restoreErr == nil {
					_ = os.Remove(targetPath + ".stamp")
				}
			} else {
				restoreErr = os.Rename(backupPath, curPath)
			}
			if restoreErr != nil {
				restoreErr = a.restoreBundledCore(curPath)
			}
		}
		a.setMihomoPath(curPath)
		a.coreSwapMu.Unlock()
		if restoreErr != nil {
			return "", fmt.Errorf("新版本内核启动验证未通过，旧内核恢复失败：%w", restoreErr)
		}
		a.startSupervisorSafely()
		verifiedRollback := false
		for i := 0; i < 24; i++ {
			time.Sleep(time.Second)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			ver := a.getCurrentCoreVersion(ctx)
			cancel()
			if ver != "unknown" && ver != "" && (expectedTag == "" || normalizeVer(ver) != normalizeVer(expectedTag)) {
				verifiedRollback = true
				break
			}
		}
		if !verifiedRollback {
			return "", fmt.Errorf("新内核启动验证失败且旧内核控制器尚未恢复监听")
		}
		a.notifyIf("core_upgrade", "mihomo-core-rollback", "mihomo 内核升级已自动回滚",
			fmt.Sprintf("新内核 %s 启动验证未通过，已恢复并确认旧内核控制器就绪。", expectedTag), "warn", 0)
		return "", fmt.Errorf("新版本内核启动异常，已恢复并验证旧内核")
	}
	_ = os.Remove(backupPath)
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

		tag, assetURL, assetSHA256, assetSize, err := a.queryLatestRelease(context.Background())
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

			rawSz, derr := downloadGzToStage(s.url, stagePath, s.proxy, a.httpPort, 25*time.Minute, assetSHA256, assetSize, func(gzGot int64) {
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
			if derr == nil && rawSz >= minCoreELFSizeBytes {
				downloaded = true
				break
			}
			if derr == nil {
				derr = fmt.Errorf("内核解压后体积过小（%.1f MB）", float64(rawSz)/1048576.0)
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
	if werr != nil || rawSize < minCoreELFSizeBytes {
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

func downloadGzToStage(rawURL, stagePath string, useProxy bool, httpPort int, timeout time.Duration, expectedSHA256 string, expectedSize int64, onBytes func(int64)) (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	parsedURL, parseErr := url.Parse(rawURL)
	if parseErr != nil || parsedURL.Scheme != "https" || parsedURL.Host == "" || parsedURL.User != nil {
		return 0, fmt.Errorf("内核下载地址必须使用有效的 HTTPS URL")
	}

	tr := &http.Transport{
		Proxy:               nil,
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: 15 * time.Second,
	}
	if useProxy {
		tr.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", httpPort)})
	}
	cl := &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" || req.URL.User != nil {
				return fmt.Errorf("拒绝将内核下载重定向到不安全地址")
			}
			return nil
		},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	req.Header.Set("User-Agent", "mihomo-plugin-updater")
	resp, err := cl.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.Request == nil || !isSecureDownloadURL(resp.Request.URL.String()) {
		return 0, fmt.Errorf("内核下载重定向到无效或不安全地址")
	}
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if expectedSize <= 0 || expectedSize > 45<<20 || (resp.ContentLength >= 0 && resp.ContentLength != expectedSize) {
		return 0, fmt.Errorf("内核压缩包长度不匹配（声明 %d，响应 %d）", expectedSize, resp.ContentLength)
	}
	rawSize, err := stageAndVerifyCoreGz(resp.Body, stagePath, expectedSHA256, expectedSize, onBytes)
	if err != nil {
		return 0, err
	}
	return rawSize, nil
}

func stageAndVerifyCoreGz(src io.Reader, stagePath, expectedSHA256 string, expectedSize int64, onBytes func(int64)) (int64, error) {
	if expectedSize <= 0 || expectedSize > 45<<20 || !isSHA256Hex(expectedSHA256) {
		return 0, fmt.Errorf("GitHub 发布资产的摘要或压缩包长度无效")
	}
	hash := sha256.New()
	counter := &countingReader{r: io.LimitReader(src, expectedSize+1), sha: hash}
	rawSize, err := stageAndValidateCoreGz(counter, stagePath, onBytes)
	if err != nil {
		return 0, err
	}
	if counter.n != expectedSize {
		_ = os.Remove(stagePath)
		return 0, fmt.Errorf("内核压缩包实际长度 %d 与 GitHub 声明 %d 不匹配", counter.n, expectedSize)
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), expectedSHA256) {
		_ = os.Remove(stagePath)
		return 0, fmt.Errorf("内核压缩包 SHA-256 与 GitHub 发行版摘要不匹配，已拒绝运行")
	}
	return rawSize, nil
}
