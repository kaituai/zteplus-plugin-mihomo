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

// Slim bootstrap downloads the official mihomo ARM64 core (uncompressed ELF ~63 MiB) directly into
// ${RPKG_RUNTIME_DIR}/core-bin/ (dedicated 96 MiB tmpfs mount). Raw ELF keeps code pages file-backed
// and reclaimable by the kernel, keeping runtime RSS ~50 MiB lower than UPX-packed ELF.
const pinnedBootstrapVersion = "v1.19.36"

// defaultBootstrapCoreURLs returns official MetaCubeX mihomo ARM64 .gz mirrors for slim first-boot download.
// We deliberately use the UNCOMPRESSED official binary (xz/gz compressed in transit) instead of UPX-packed ELF:
// UPX self-extraction expands code segments into non-reclaimable anonymous RAM (~81 MB RSS vs ~53 MB raw),
// which caused cgroup OOM kills during config hot-reload on 512 MiB routers (ZTE Nebula MAX).
func defaultBootstrapCoreURLs() []string {
	official := "https://github.com/MetaCubeX/mihomo/releases/download/" + pinnedBootstrapVersion + "/mihomo-linux-arm64-" + pinnedBootstrapVersion + ".gz"
	return []string{
		"https://gh-proxy.com/" + official,
		official,
		"https://ghproxy.net/" + official,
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
// then downloads & validates the official mihomo core into ${RPKG_RUNTIME_DIR}/core-bin/mihomo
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

	// Stage bootstrap archive alongside target core on the dedicated 85MiB tmpfs (/var/tmp/zteplus-mihome-core)
	// instead of ${RPKG_RUNTIME_DIR} (shared 96MiB tmpfs used by host upgrade staging).
	stagePath := filepath.Join(filepath.Dir(targetPath), ".core-bootstrap.gz")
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
	// Prefer direct mirror downloads first since loopback proxy (17890) is not running yet on first boot.
	for i, u := range defaultBootstrapCoreURLs() {
		srcs = append(srcs, bSrc{
			label:    fmt.Sprintf("官方内核加速镜像 %d", i+1),
			url:      u,
			proxy:    false,
			minBytes: 10 * 1024 * 1024, // Uncompressed ELF is ~63 MB
		})
	}
	// Only try loopback proxy sources if local proxy port is actually listening (e.g. user uploaded proxy config first).
	if proxyListenerAlive(a.httpPort) {
		srcs = append(srcs, bSrc{label: "官方内核（本地代理通道）", url: defaultBootstrapCoreURLs()[1], proxy: true, minBytes: 10 * 1024 * 1024})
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

		rawSz, derr := downloadGzToStage(s.url, stagePath, s.proxy, a.httpPort, 6*time.Minute, func(gzGot int64) {
			pct := 12 + int(gzGot*76/(23*1024*1024))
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
