package engine

import (
	"context"
	"fmt"
	"net/url"
	"time"
)

// ProbeSingleThroughput switches BENCH-SPEED to one node and measures download speed over a bounded
// 1 MiB range request (max 12s per node, never touches LAN traffic). Returns KB/s throughput.
func (c *Client) ProbeSingleThroughput(ctx context.Context, httpPort int, nodeName string) (kbps float64, err error) {
	if err := c.SelectProxy(ctx, GroupSpeedBench, nodeName); err != nil {
		return 0, err
	}
	time.Sleep(150 * time.Millisecond)
	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", httpPort))
	_, kb, bytesGot, _, merr := measureOne(ctx, proxyURL, "https://dl.google.com/android/repository/platform-tools-latest-windows.zip")
	if bytesGot < 32*1024 {
		if merr != nil {
			return 0, merr
		}
		return 0, fmt.Errorf("测速样本过小")
	}
	return kb, nil
}
