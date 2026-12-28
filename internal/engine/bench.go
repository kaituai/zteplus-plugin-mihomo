package engine

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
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
	type cand struct {
		name  string
		delay int
	}
	cands := make([]cand, len(nodeNames))
	for i, n := range nodeNames {
		d, derr := c.ProxyDelay(ctx, n, "https://www.gstatic.com/generate_204", 5000)
		if derr != nil || d <= 0 {
			d = 99999
		}
		cands[i] = cand{name: n, delay: d}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].delay < cands[j].delay })
	maxTest := 8
	if len(cands) < maxTest {
		maxTest = len(cands)
	}
	testList := make([]string, 0, maxTest)
	for _, cd := range cands[:maxTest] {
		testList = append(testList, cd.name)
	}

	proxyURL, _ := url.Parse("http://127.0.0.1:17890")
	bestMbps := -1.0
	for _, name := range testList {
		select {
		case <-ctx.Done():
			return best, results, details, ctx.Err()
		default:
		}
		if err := c.SelectProxy(ctx, GroupSpeedBench, name); err != nil {
			results[name] = 0
			details[name] = "切换测速通道失败"
			continue
		}
		time.Sleep(200 * time.Millisecond)
		mbps, kbps, bytesGot, secs, derr := measureOne(ctx, proxyURL, testURL)
		results[name] = mbps
		if derr != nil && bytesGot < 16*1024 {
			details[name] = derr.Error()
		} else {
			details[name] = fmt.Sprintf("%.0f KB/s (%.2f Mbps)", kbps, mbps)
		}
		log.Printf("[engine] throughput %s -> %.2f Mbps (%d bytes in %.2fs, err=%v)", name, mbps, bytesGot, secs, derr)
		if mbps > bestMbps {
			bestMbps = mbps
			best = name
		}
	}
	return best, results, details, nil
}

func measureOne(ctx context.Context, proxyURL *url.URL, testURL string) (mbps float64, kbps float64, total int64, secs float64, err error) {
	ctx, cancel := context.WithTimeout(ctx, 14*time.Second)
	defer cancel()
	tr := &http.Transport{Proxy: http.ProxyURL(proxyURL), DisableKeepAlives: true, TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr}
	start := time.Now()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, testURL, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Safari/537.36")
	req.Header.Set("Range", "bytes=0-1048575")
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
	const maxBytes = 1024 * 1024
	for total < maxBytes {
		n, rerr := resp.Body.Read(buf)
		total += int64(n)
		if total >= 256*1024 && time.Since(start) >= 5*time.Second {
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
