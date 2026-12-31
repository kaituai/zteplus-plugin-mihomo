package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Slim bootstrap downloads the pinned low-memory lean mihomo ARM64 core (uncompressed ELF ~35.06 MiB,
// gzip archive ~13.47 MiB) from this plugin's Release assets. Official mihomo releases (60.2 MiB ELF
// with gVisor + Tailscale + ZeroTier + EasyTier) cannot fit inside Nebula MAX's 55 MiB `/var` tmpfs.
const (
	pinnedBootstrapVersion = "v1.19.36"
	// Updated per release so slim bootstrap fetches the matching lean build.
	bootstrapCoreAssetURL  = "https://github.com/kaituai/zteplus-plugin-mihomo/releases/download/v1.4.14/mihomo-core-arm64-lean.gz"
	bootstrapCoreSHA256    = "8abf6a460fc50e9f9d46a18956a16132f2982eec579d1cf43c77787a1b3e8623"
	bootstrapELFSizeApprox = int64(8721888)
	// Max ELF size accepted as a lightweight lean core (official stock ELF is 60.2 MiB / 63.1 MB decimal).
	maxLeanELFSizeBytes = 46 * 1024 * 1024
)

// defaultBootstrapCoreURLs returns mirror-first URLs for our lean (uncompressed ELF, gzip stream) core.
func defaultBootstrapCoreURLs() []string {
	urls := make([]string, 0, 4)
	if custom := strings.TrimSpace(os.Getenv("MIHOMO_BOOTSTRAP_URL")); custom != "" {
		if u, err := url.Parse(custom); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil {
			urls = append(urls, custom)
		}
	}
	return append(urls,
		"https://gh-proxy.com/"+bootstrapCoreAssetURL,
		bootstrapCoreAssetURL,
		"https://ghproxy.net/"+bootstrapCoreAssetURL,
	)
}

func trustedBootstrapURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil
}

func proxyListenerAlive(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 400*time.Millisecond)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// bootstrapCoreOnDemand handles slim package installs that do not bundle bin/mihomo.xz.
// Companion binds standby readiness sockets so ZTEPlus's 30s port probe passes within ~1s, then
// streams & decompresses the 35 MiB lean ELF directly into tmpfs (without writing a separate 13 MB .gz
// file on tmpfs — avoiding the double tmpfs occupancy of old bootstrap).
func (a *App) bootstrapCoreOnDemand(ctx context.Context, targetPath string) {
	upgState.mu.Lock()
	upgState.Running = true
	upgState.Op = "bootstrap"
	upgState.Stage = "checking"
	upgState.Message = "精简版模式：正在准备低内存 mihomo 内核…"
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
		upgState.Message = "首次内核准备未完成：" + msg + "（可到「内核设置」点击「上传本地内核」手动安装）"
		upgState.mu.Unlock()
		// Keep supervisor alive so a later manual core upload starts immediately.
		a.startSupervisor()
	}

	// 1) Reuse an already unpacked lean core at targetPath (avoid re-downloading on restart).
	if sz, err := verifyELFAtPath(targetPath); err == nil && sz >= minCoreELFSizeBytes {
		if sz <= maxLeanELFSizeBytes {
			log.Printf("[bootstrap] reusing existing lean mihomo core at %s (%.1f MiB)", targetPath, float64(sz)/1048576.0)
			a.bundledCoreVer = pinnedBootstrapVersion
			doneMsg("已就绪本地低内存 mihomo 内核")
			a.setMihomoPath(targetPath)
			a.startSupervisor()
			return
		}
		// Old v1.4.2 stock 63 MB ELF left over from full->slim upgrade: remove it so it stops occupying tmpfs.
		log.Printf("[bootstrap] removing oversized legacy ELF at %s (%.1f MiB) to free tmpfs for lean core", targetPath, float64(sz)/1048576.0)
		_ = os.Remove(targetPath)
	}

	// 2) Try local bundled mihomo.xz first (covers downgrades/fallbacks or locally staged packages).
	if _, err := os.Stat(filepath.Join(a.pkgDir, "bin", "mihomo.xz")); err == nil {
		if sz, err := verifyELFAtPath(targetPath); err == nil && sz >= minCoreELFSizeBytes && sz <= maxLeanELFSizeBytes {
			doneMsg("已复用本地内核")
			a.startSupervisor()
			return
		}
	}

	type bSrc struct {
		label string
		url   string
		proxy bool
	}
	var srcs []bSrc
	for i, u := range defaultBootstrapCoreURLs() {
		srcs = append(srcs, bSrc{label: fmt.Sprintf("低内存内核加速源 %d", i+1), url: u, proxy: false})
	}
	if proxyListenerAlive(a.httpPort) {
		srcs = append(srcs, bSrc{label: "低内存内核（本地代理通道）", url: bootstrapCoreAssetURL, proxy: true})
	}

	downloaded := false
	var lastErr error
	for idx, s := range srcs {
		if ctx.Err() != nil {
			return
		}
		upgState.mu.Lock()
		upgState.Stage = "downloading"
		upgState.Message = fmt.Sprintf("正在拉取精简原生内核（源 %d/%d：%s）…", idx+1, len(srcs), s.label)
		upgState.Progress = 12
		upgState.mu.Unlock()

		err := a.streamDownloadGzELF(s.url, targetPath, s.proxy, a.httpPort, 6*time.Minute, func(got int64) {
			pct := 12 + int(got*76/(14*1024*1024))
			if pct > 88 {
				pct = 88
			}
			upgState.mu.Lock()
			upgState.Progress = pct
			upgState.Message = fmt.Sprintf("拉取低内存内核中（%s）：已下载 %.1f / 13.5 MB", s.label, float64(got)/1048576.0)
			upgState.mu.Unlock()
		})
		if err == nil {
			downloaded = true
			break
		}
		lastErr = err
		log.Printf("[bootstrap] source %s failed: %v", s.label, err)
		_ = os.Remove(targetPath + ".part")
	}

	if !downloaded {
		fail("所有下载源均失败（最后错误：" + fmt.Sprint(lastErr) + "）")
		return
	}

	upgState.mu.Lock()
	upgState.Running = false
	upgState.Op = ""
	upgState.Stage = "done"
	upgState.Progress = 100
	upgState.UpdatedAt = time.Now().Format("2006-01-02 15:04")
	upgState.Message = "低内存 mihomo 内核准备完成，正在启动分流服务…"
	upgState.mu.Unlock()

	log.Printf("[bootstrap] lean mihomo core ready at %s (%.1f MiB), starting supervisor", targetPath, float64(mustFileSize(targetPath))/1048576.0)
	a.bundledCoreVer = pinnedBootstrapVersion + "-lean"
	a.setMihomoPath(targetPath)
	a.startSupervisor()
}

// streamDownloadGzELF downloads a gzip stream and pipes it straight to the unpack helper (no staging .gz file on tmpfs).
func (a *App) streamDownloadGzELF(rawURL, dstPath string, useProxy bool, httpPort int, timeout time.Duration, onBytes func(int64)) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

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
			if !trustedBootstrapURL(req.URL.String()) {
				return fmt.Errorf("bootstrap redirect to insecure URL rejected")
			}
			return nil
		},
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	req.Header.Set("User-Agent", "mihomo-plugin-bootstrap")
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return unpackBootstrapResponse(resp, dstPath, onBytes, bootstrapCoreSHA256, runStreamUnpackHelper)
}

func unpackBootstrapResponse(resp *http.Response, dstPath string, onBytes func(int64), expectedSHA string, unpack func(io.Reader, string, string) (int64, error)) error {
	// Stream gz bytes straight into the unpack helper (zero extra .gz file on tmpfs), then verify SHA-256 of the ELF itself.
	counter := &countingReader{r: io.LimitReader(resp.Body, 32<<20), onBytes: onBytes}
	sz, uerr := unpack(counter, dstPath, "gz")
	if uerr != nil {
		return uerr
	}
	if expectedSHA != "" {
		gotSum := sha256HexOfFile(dstPath)
		if !strings.EqualFold(gotSum, expectedSHA) {
			_ = os.Remove(dstPath)
			return fmt.Errorf("内核 ELF SHA-256 校验不匹配（期望 %s…，实得 %s…），已拒绝运行", expectedSHA[:12], gotSum[:12])
		}
	}
	if sz < minCoreELFSizeBytes || sz > maxLeanELFSizeBytes {
		_ = os.Remove(dstPath)
		return fmt.Errorf("解压后内核体积异常（%.1f MB）", float64(sz)/1048576.0)
	}
	if resp.ContentLength > 0 && counter.n != resp.ContentLength {
		_ = os.Remove(dstPath)
		return fmt.Errorf("精简内核压缩包长度不完整：读取 %d / %d 字节", counter.n, resp.ContentLength)
	}
	return nil
}

type countingReader struct {
	r       io.Reader
	n       int64
	last    time.Time
	onBytes func(int64)
	sha     hash.Hash
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.n += int64(n)
		if c.sha != nil {
			_, _ = c.sha.Write(p[:n])
		}
		if c.onBytes != nil && (c.last.IsZero() || time.Since(c.last) >= 300*time.Millisecond) {
			c.last = time.Now()
			c.onBytes(c.n)
		}
	}
	return n, err
}

func mustFileSize(p string) int64 {
	fi, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return fi.Size()
}

func sha256HexOfFile(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	_, _ = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil))
}
