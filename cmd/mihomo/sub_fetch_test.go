package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
)

func TestReadSubscriptionResponseLimit(t *testing.T) {
	accepted := bytes.Repeat([]byte{'a'}, maxSubscriptionResponseBytes)
	body, err := readSubscriptionResponse(bytes.NewReader(accepted))
	if err != nil {
		t.Fatalf("response at limit was rejected: %v", err)
	}
	if len(body) != maxSubscriptionResponseBytes {
		t.Fatalf("read %d bytes, want %d", len(body), maxSubscriptionResponseBytes)
	}

	tooLarge := bytes.Repeat([]byte{'a'}, maxSubscriptionResponseBytes+1)
	if _, err := readSubscriptionResponse(bytes.NewReader(tooLarge)); err == nil {
		t.Fatal("response larger than the limit was accepted")
	}
}

func TestSubscriptionRequestErrorRedactsURL(t *testing.T) {
	requestURL := "https://example.com/sub?token=fixture-token"
	err := subscriptionRequestError("直连", &url.Error{
		Op:  http.MethodGet,
		URL: requestURL,
		Err: errors.New("connection refused"),
	})
	if strings.Contains(err.Error(), "fixture-token") || strings.Contains(err.Error(), requestURL) {
		t.Fatalf("request URL leaked in error: %v", err)
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("underlying cause was lost: %v", err)
	}
}

func TestFetchUniversalSubscriptionRejectsUntrustedTLS(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("proxies:\n  - name: node\n    type: socks5\n    server: 127.0.0.1\n    port: 443\n"))
	}))
	defer server.Close()

	a := &App{}
	a.settings = config.Settings{SubUpdateMode: config.SubUpdateModeDirect}
	sub := config.SubProvider{ID: "test-sub", URL: server.URL}
	if _, err := a.fetchUniversalSubscription(sub); err == nil {
		t.Fatal("subscription fetch accepted a server with an untrusted TLS certificate")
	}
}

func TestFetchUniversalSubscriptionOversizePreservesCache(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bytes.Repeat([]byte{'x'}, maxSubscriptionResponseBytes+1))
	}))
	defer server.Close()

	runDir := t.TempDir()
	cacheDir := t.TempDir()
	providerPath := filepath.Join(cacheDir, "sub_cache", "sub-1.yaml")
	if err := os.MkdirAll(filepath.Dir(providerPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(providerPath, []byte("old provider data"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &App{runDir: runDir, dataDir: cacheDir, settings: config.Settings{SubUpdateMode: config.SubUpdateModeDirect}}
	sub := config.SubProvider{ID: "sub-1", URL: server.URL}
	if _, err := a.fetchUniversalSubscription(sub); err == nil {
		t.Fatal("subscription fetch accepted a response larger than the limit")
	}
	got, err := os.ReadFile(providerPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old provider data" {
		t.Fatalf("old cache changed after an oversized response: %q", got)
	}
}
