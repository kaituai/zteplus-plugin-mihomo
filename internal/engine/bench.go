package engine

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"
)

// BenchmarkThroughput measures per-node download throughput through the isolated BENCH-SPEED group
// (traffic routed into BENCH-SPEED via SRC-IP-CIDR,127.0.0.1/32 in mihomo rules — LAN devices unaffected).
func (c *Client) BenchmarkThroughput(ctx context.Context, nodeNames []string, testURL string) (best string, results map[string]float64, err error) {
	best, results, _, err = c.BenchmarkThroughputDetailed(ctx, nodeNames, testURL)
	return best, results, err
}

func (c *Client) BenchmarkThroughputDetailed(ctx context.Context, nodeNames []string, testURL string) (best string, results map[string]float64, details map[string]string, err error) {
	if len(nodeNames) == 0 {
		return "", nil, nil, fmt.Errorf("没有可测速的节点")
	}
	results = map[string]float64{}
	details = map[string]string{}

	// Measure ALL candidates in the group directly (no slow serial pre-delay filter that could exhaust ctx).
	maxTest := len(nodeNames)
	if maxTest > 12 {
		maxTest = 12
	}

	proxyURL, _ := url.Parse("http://127.0.0.1:17890")
	bestMbps := -1.0
	for i := 0; i < maxTest; i++ {
		name := nodeNames[i]
		if ctx.Err() != nil {
			return best, results, details, ctx.Err()
		}

		// Give each node its own fresh 20s budget independent of outer timeout pressure.
		nCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		// Clear any keep-alive pooled connections so the next node opens a fresh tunnel via BENCH-SPEED!
		c.HTTP.CloseIdleConnections()
		if err := c.SelectProxy(nCtx, GroupSpeedBench, name); err != nil {
			cancel()
			log.Printf("[engine] SelectProxy BENCH-SPEED -> %s failed: %v", name, err)
			results[name] = 0
			details[name] = "切换测速通道失败: " + err.Error()
			continue
		}
		time.Sleep(250 * time.Millisecond)

		mbps, kbps, bytesGot, secs, derr := measureOne(nCtx, proxyURL, testURL)
		cancel()
		c.HTTP.CloseIdleConnections()

		results[name] = mbps
		if derr != nil && bytesGot < 16*1024 {
			details[name] = derr.Error()
		} else {
			details[name] = fmt.Sprintf("%.0f KB/s (%.2f Mbps)", kbps, mbps)
		}
		log.Printf("[engine] throughput %s -> %.2f Mbps (%.0f KB/s, %d bytes in %.2fs, err=%v)", name, mbps, kbps, bytesGot, secs, derr)
		if mbps > bestMbps {
			bestMbps = mbps
			best = name
		}
	}
	return best, results, details, nil
}

func measureOne(ctx context.Context, proxyURL *url.URL, testURL string) (mbps float64, kbps float64, total int64, secs float64, err error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	tr := &http.Transport{
		Proxy:               http.ProxyURL(proxyURL),
		DisableKeepAlives:   true, // CRITICAL: never reuse previous node's proxy tunnel!
		TLSHandshakeTimeout: 6 * time.Second,
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	start := time.Now()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	req.Header.Set("Connection", "close")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	req.Header.Set("Range", "bytes=0-2097151") // request up to 2 MiB so fast nodes show true ceiling
	resp, err := client.Do(req)
	if err != nil {
		msg := err.Error()
		if ue, ok := err.(*url.Error); ok && ue.Err != nil {
			msg = ue.Err.Error()
		}
		return 0, 0, 0, time.Since(start).Seconds(), fmt.Errorf("%s", msg)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, 0, 0, time.Since(start).Seconds(), fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	buf := make([]byte, 32*1024)
	const maxBytes = 2 * 1024 * 1024
	for total < maxBytes {
		n, rerr := resp.Body.Read(buf)
		total += int64(n)
		// Stop after >=3s and >=256 KiB to get a stable sustained reading
		if total >= 256*1024 && time.Since(start) >= 3*time.Second {
			break
		}
		if rerr != nil {
			if rerr != io.EOF && total < 16*1024 {
				secs = time.Since(start).Seconds()
				if secs > 0.05 {
					kbps = float64(total) / secs / 1024.0
					mbps = kbps * 1024 * 8 / 1_000_000
				}
				return mbps, kbps, total, secs, fmt.Errorf("传输中断")
			}
			break
		}
	}
	secs = time.Since(start).Seconds()
	if secs <= 0.05 || total < 1024 {
		return 0, 0, total, secs, fmt.Errorf("未收到有效流量")
	}
	kbps = float64(total) / secs / 1024.0
	mbps = kbps * 1024 * 8 / 1_000_000
	return mbps, kbps, total, secs, nil
}
