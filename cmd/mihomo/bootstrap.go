package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

// bootstrapCoreOnDemand handles `-slim` package installs that do not bundle bin/mihomo.xz.
// run.sh sets MIHOMO_BOOTSTRAP_CORE to the target tmpfs ELF path; companion starts its HTTP server
// immediately so ZTEPlus readiness probes pass within 1s, then downloads & validates mihomo core
// from preferred mirrors in background and starts the supervisor once ready.
func (a *App) bootstrapCoreOnDemand(ctx context.Context, targetPath string) {
	upgState.mu.Lock()
	upgState.Running = true
	upgState.Op = "bootstrap"
	upgState.Stage = "checking"
	upgState.Message = "精简版模式：正在查询最新 mihomo 内核版本…"
	upgState.Progress = 5
	upgState.mu.Unlock()

	fail := func(msg string) {
		log.Printf("[bootstrap] %s", msg)
		upgState.mu.Lock()
		upgState.Running = false
		upgState.Op = ""
		upgState.Stage = "error"
		upgState.Message = "首次内核下载未完成：" + msg + "（可到「代理设置」点击「上传本地内核」手动安装）"
		upgState.mu.Unlock()
	}

	a.mu.RLock()
	customMirror := a.settings.CoreMirrorURL
	a.mu.RUnlock()

	// First reuse any valid core already present in tmpfs (e.g. after plugin upgrade from full to slim).
	if _, err := os.Stat(targetPath); err == nil {
		if rawSz, verr := verifyELFAtPath(targetPath); verr == nil && rawSz > 10*1024*1024 {
			log.Printf("[bootstrap] reusing existing mihomo core at %s", targetPath)
			a.bundledCoreVer = ""
			upgState.mu.Lock()
			upgState.Running = false
			upgState.Op = ""
			upgState.Stage = "idle"
			upgState.Message = "已复用本地 mihomo 内核"
			upgState.mu.Unlock()
			go a.superviseMihomo(ctx)
			return
		}
	}

	tag, assetURL, err := a.queryLatestRelease(ctx)
	if err != nil || tag == "" {
		tag = "v1.19.36"
		assetURL = "https://github.com/MetaCubeX/mihomo/releases/download/" + tag + "/mihomo-linux-arm64-" + tag + ".gz"
		log.Printf("[bootstrap] GitHub latest lookup failed (%v), fallback to pinned %s", err, tag)
	}

	upgState.mu.Lock()
	upgState.Latest = tag
	upgState.AssetURL = assetURL
	upgState.Stage = "downloading"
	upgState.Message = fmt.Sprintf("精简版首次启动：正在下载 mihomo %s 内核…", tag)
	upgState.Progress = 12
	upgState.mu.Unlock()

	stagePath := filepath.Join(a.runDir, "core-bootstrap.gz")
	_ = os.MkdirAll(filepath.Dir(stagePath), 0o755)
	_ = os.Remove(stagePath)
	defer os.Remove(stagePath)

	srcs := buildCoreDownloadSources(assetURL, customMirror)
	var lastErr error
	downloaded := false
	for idx, s := range srcs {
		if ctx.Err() != nil {
			return
		}
		upgState.mu.Lock()
		upgState.Message = fmt.Sprintf("首次拉取 mihomo %s（源 %d/%d：%s）…", tag, idx+1, len(srcs), s.label)
		upgState.Progress = 12
		upgState.mu.Unlock()

		rawSz, derr := downloadGzToStage(s.url, stagePath, s.proxy, a.httpPort, 25*time.Minute, func(gzGot int64) {
			pct := 12 + int(gzGot*76/(22*1024*1024))
			if pct > 88 {
				pct = 88
			}
			upgState.mu.Lock()
			upgState.Progress = pct
			upgState.Message = fmt.Sprintf("精简版首次拉取内核（%s）：已下载 %.1f MB", s.label, float64(gzGot)/1048576.0)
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
		fail("所有加速下载源均失败，最后错误：" + fmt.Sprint(lastErr))
		return
	}

	upgState.mu.Lock()
	upgState.Stage = "installing"
	upgState.Message = "内核包校验通过，正在解压到内存盘…"
	upgState.Progress = 92
	upgState.mu.Unlock()

	_ = os.MkdirAll(filepath.Dir(targetPath), 0o755)
	_ = os.Remove(targetPath)
	if err := unpackGzToExecutable(stagePath, targetPath); err != nil {
		fail("解压内核文件失败：" + err.Error())
		return
	}

	upgState.mu.Lock()
	upgState.Running = false
	upgState.Op = ""
	upgState.Stage = "done"
	upgState.Progress = 100
	upgState.UpdatedAt = time.Now().Format("2006-01-02 15:04")
	upgState.Message = "首次内核拉取完成，正在启动分流服务…"
	upgState.mu.Unlock()

	log.Printf("[bootstrap] mihomo core ready at %s, starting supervisor", targetPath)
	go a.superviseMihomo(ctx)
}
