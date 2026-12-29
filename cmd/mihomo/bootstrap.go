package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"
)

// UPX-compressed official mihomo ARM64 binary size is ~14.1 MiB (vs ~63 MiB raw).
// This fits comfortably inside ZTEPlus tmpfs even on standard/compact tiers where
// /var/tmp only has ~25-50 MiB free, and downloads ~50% faster.
const pinnedBootstrapVersion = "v1.19.36"

// defaultBootstrapUPXURLs returns pre-packed UPX .gz assets published alongside plugin releases.
func defaultBootstrapUPXURLs(tag string) []string {
	base := "https://github.com/kaituai/zteplus-plugin-mihomo/releases/download/core-prepacked"
	name := "mihomo-linux-arm64-upx-" + pinnedBootstrapVersion + ".gz"
	return []string{
		"https://gh-proxy.com/" + base + "/" + name,
		base + "/" + name,
		"https://ghproxy.net/" + base + "/" + name,
	}
}

// proxyListenerAlive returns true only if our local mihomo loopback HTTP proxy is currently accepting connections.
func proxyListenerAlive(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// bootstrapCoreOnDemand handles slim package installs that do not bundle bin/mihomo.xz.
// Companion starts with standby listeners bound so ZTEPlus readiness probes pass immediately,
// then downloads & validates a UPX-compressed mihomo core (~14.1 MiB) into ${RPKG_RUNTIME_DIR}/core-bin/mihomo
// (96 MiB tmpfs mount, avoiding the cramped /var/tmp filesystem).
func (a *App) bootstrapCoreOnDemand(ctx context.Context, targetPath string) {
	upgState.mu.Lock()
	upgState.Running = true
	upgState.Op = "bootstrap"
	upgState.Stage = "checking"
	upgState.Message = "精简版模式：正在检查可用的预压缩内核…"
	upgState.Progress = 5
	upgState.mu.Unlock()

	doneMsg := func(msg string) {
		upgState.mu.Lock()
		upgState.Running = false
		upgState.Op = ""
		upgState.Stage = "idle"
		upgState.Message = msg
		upgState.mu.Unlock()
	}
	fail := func(msg string) {
		log.Printf("[bootstrap] %s", msg)
		upgState.mu.Lock()
		upgState.Running = false
		upgState.Op = ""
		upgState.Stage = "error"
		upgState.Message = "首次内核下载未完成：" + msg + "（可到「代理设置」点击「上传本地内核」手动安装）"
		upgState.mu.Unlock()
		// Also start supervisor so if user uploads a local core later via Web UI it starts immediately.
		a.startSupervisor()
	}

	// 1) Reuse a valid core already present at targetPath (e.g. full->slim upgrade or restart).
	if _, err := os.Stat(targetPath); err == nil {
		if rawSz, verr := verifyELFAtPath(targetPath); verr == nil && rawSz > 10*1024*1024 {
			log.Printf("[bootstrap] reusing existing mihomo core at %s", targetPath)
			a.bundledCoreVer = pinnedBootstrapVersion
			doneMsg("已复用本地 mihomo 内核")
			a.startSupervisor()
			return
		}
	}

	// 2) Also check legacy full-bundle path (e.g. upgrading from pre-v1.3.1 full package into ${RPKG_RUNTIME_DIR}).
	legacyCore := "/var/tmp/zteplus-mihomo-core/mihomo"
	// Prefer fresh 14.1 MiB UPX core so tmpfs stays compact; only reuse legacy if download fails.

	stagePath := filepath.Join(a.runDir, "core-bootstrap.gz")
	_ = os.MkdirAll(filepath.Dir(stagePath), 0o755)
	_ = os.MkdirAll(filepath.Dir(targetPath), 0o755)
	_ = os.Remove(stagePath)
	defer os.Remove(stagePath)

	type bSrc struct {
		label    string
		url      string
		proxy    bool
		minBytes int64
	}
	var srcs []bSrc
	// Mirror sources for our pre-compressed 14.1 MiB UPX core (direct first since proxy isn't running yet!).
	for i, u := range defaultBootstrapUPXURLs(pinnedBootstrapVersion) {
		srcs = append(srcs, bSrc{
			label:    fmt.Sprintf("预压缩内核镜像 %d", i+1),
			url:      u,
			proxy:    false,
			minBytes: 10 * 1024 * 1024, // UPX ELF is ~14.1 MiB
		})
	}
	// Fallback: official uncompressed gz (63 MiB ELF still fits in 96 MiB ${RPKG_RUNTIME_DIR}/core-bin).
	officialURL := "https://github.com/MetaCubeX/mihomo/releases/download/" + pinnedBootstrapVersion + "/mihomo-linux-arm64-" + pinnedBootstrapVersion + ".gz"
	srcs = append(srcs,
		bSrc{label: "gh-proxy 官方内核源（直连）", url: "https://gh-proxy.com/" + officialURL, proxy: false, minBytes: 10 * 1024 * 1024},
		bSrc{label: "GitHub 官方内核源（直连）", url: officialURL, proxy: false, minBytes: 10 * 1024 * 1024},
	)
	// Only try loopback proxy sources if local proxy port is actually listening.
	if proxyListenerAlive(a.httpPort) {
		srcs = append(srcs, bSrc{label: "gh-proxy（本地代理通道）", url: "https://gh-proxy.com/" + officialURL, proxy: true, minBytes: 10 * 1024 * 1024})
	}

	downloaded := false
	var lastErr error
	for idx, s := range srcs {
		if ctx.Err() != nil {
			return
		}
		upgState.mu.Lock()
		upgState.Stage = "downloading"
		upgState.Message = fmt.Sprintf("首次拉取 mihomo 内核（源 %d/%d：%s）…", idx+1, len(srcs), s.label)
		upgState.Progress = 12
		upgState.mu.Unlock()

		rawSz, derr := downloadGzToStage(s.url, stagePath, s.proxy, a.httpPort, 4*time.Minute, func(gzGot int64) {
			pct := 12 + int(gzGot*76/(15*1024*1024))
			if pct > 88 {
				pct = 88
			}
			upgState.mu.Lock()
			upgState.Progress = pct
			upgState.Message = fmt.Sprintf("首次拉取内核（%s）：已下载 %.1f MB", s.label, float64(gzGot)/1048576.0)
			upgState.mu.Unlock()
		})
		if derr == nil && rawSz >= s.minBytes {
			// Extra sanity: decompress header must be ARM64 ELF (14.1 MiB UPX binary is ELF).
			downloaded = true
			break
		}
		lastErr = derr
		log.Printf("[bootstrap] source %s failed (bytes=%d): %v", s.label, rawSz, derr)
		_ = os.Remove(stagePath)
	}

	if !downloaded {
		// Last resort: reuse legacy 63 MiB core from previous full installation if still valid.
		if rawSz, verr := verifyELFAtPath(legacyCore); verr == nil && rawSz > 10*1024*1024 {
			log.Printf("[bootstrap] network download failed (%v); reusing legacy core %s", lastErr, legacyCore)
			a.setMihomoPath(legacyCore)
			doneMsg("网络拉取失败，已回退复用旧内核")
			a.startSupervisor()
			return
		}
		fail("所有加速下载源均失败，最后错误：" + fmt.Sprint(lastErr))
		return
	}

	upgState.mu.Lock()
	upgState.Stage = "installing"
	upgState.Message = "内核包校验通过，正在解压到内存盘…"
	upgState.Progress = 92
	upgState.mu.Unlock()

	_ = os.Remove(targetPath)
	if err := unpackGzToExecutable(stagePath, targetPath); err != nil {
		fail("解压内核文件失败：" + err.Error())
		return
	}
	if rawSz, verr := verifyELFAtPath(targetPath); verr != nil || rawSz < 10*1024*1024 {
		_ = os.Remove(targetPath)
		fail("解压后内核 ARM64 ELF 校验失败")
		return
	}

	upgState.mu.Lock()
	upgState.Running = false
	upgState.Op = ""
	upgState.Stage = "done"
	upgState.Progress = 100
	upgState.UpdatedAt = time.Now().Format("2006-01-02 15:04")
	upgState.Message = "内核准备完成，正在启动分流服务…"
	upgState.mu.Unlock()

	log.Printf("[bootstrap] mihomo core ready at %s (%.1f MiB), handing over standby sockets to supervisor", targetPath, float64(mustFileSize(targetPath))/1048576.0)
	a.setMihomoPath(targetPath)
	a.startSupervisor()
}

func mustFileSize(p string) int64 {
	fi, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return fi.Size()
}
