package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Notifier reuses the ZTEPlus host notification center (v2.0.2+ env vars).
// All outbound requests disable proxy, enforce short timeout, and never hold locks during HTTP calls.
type Notifier struct {
	url   string
	token string
	mu    sync.Mutex
	last  map[string]time.Time
}

func NewNotifier() *Notifier {
	return &Notifier{
		url:   os.Getenv("RPKG_NOTIFY_URL"),
		token: os.Getenv("RPKG_NOTIFY_TOKEN"),
		last:  map[string]time.Time{},
	}
}

func (n *Notifier) Enabled() bool {
	return n != nil && n.url != "" && n.token != ""
}

// Send emits a host notification asynchronously with per-key cooldown to avoid flooding.
func (n *Notifier) Send(key, title, msg, level string, cooldown time.Duration) {
	if !n.Enabled() {
		return
	}
	if key == "" {
		key = "mihomo-status"
	}
	if cooldown > 0 {
		n.mu.Lock()
		if prev, ok := n.last[key]; ok && time.Since(prev) < cooldown {
			n.mu.Unlock()
			return
		}
		n.last[key] = time.Now()
		n.mu.Unlock()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_ = n.SendSync(ctx, key, title, msg, level)
	}()
}

// SendSync posts a notification directly to loopback RPKG_NOTIFY_URL (never holds locks, bypasses HTTP_PROXY).
func (n *Notifier) SendSync(ctx context.Context, key, title, msg, level string) error {
	if !n.Enabled() {
		return fmt.Errorf("宿主通知中心未接入（请在 ZTEPlus 面板配置通知渠道并重启插件）")
	}
	if key == "" {
		key = "mihomo-status"
	}
	body, err := json.Marshal(map[string]string{
		"title": title, "message": msg, "level": level, "key": key,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+n.token)
	req.Header.Set("Content-Type", "application/json")
	tr := &http.Transport{Proxy: nil}
	defer tr.CloseIdleConnections()
	resp, err := (&http.Client{Transport: tr, Timeout: 6 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("宿主通知返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return nil
}
