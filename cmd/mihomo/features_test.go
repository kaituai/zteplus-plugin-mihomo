package main

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kaituai/zteplus-plugin-mihomo/internal/config"
	"gopkg.in/yaml.v3"
)

func TestLogBufferParsingAndFilter(t *testing.T) {
	lb := NewLogBuffer(3)
	_, _ = lb.Write([]byte("time=\"2026-12-28T09:07:33.536Z\" level=info msg=\"Start initial configuration\"\n"))
	_, _ = lb.Write([]byte("time=\"2026-12-28T09:07:34.100Z\" level=warning msg=\"dial timeout on node A\"\n"))
	_, _ = lb.Write([]byte("time=\"2026-12-28T09:07:35.200Z\" level=error msg=\"tls handshake failed\"\n"))
	_, _ = lb.Write([]byte("time=\"2026-12-28T09:07:36.300Z\" level=info msg=\"recovered\"\n"))

	all := lb.List("all", 10)
	if len(all) != 3 {
		t.Fatalf("expected ring capped at 3, got %d", len(all))
	}
	if all[0].Level != "warning" || all[1].Level != "error" || all[2].Message != "recovered" {
		t.Fatalf("unexpected ring contents: %#v", all)
	}
	errs := lb.List("error", 10)
	if len(errs) != 1 || errs[0].Message != "tls handshake failed" {
		t.Fatalf("unexpected error filter result: %#v", errs)
	}
}

func TestParseRuleBatchLineClashSyntax(t *testing.T) {
	valid := map[string]bool{"DIRECT": true, "REJECT": true, "PROXY": true, "下载加速": true}

	cases := []struct {
		line       string
		forced     string
		wantType   string
		wantVal    string
		wantTarget string
	}{
		{"- DOMAIN-SUFFIX,openai.com,PROXY", "suffix", "suffix", "openai.com", "PROXY"},
		{"DOMAIN-KEYWORD,google,下载加速", "suffix", "keyword", "google", "下载加速"},
		{"DOMAIN,api.github.com,DIRECT", "suffix", "domain", "api.github.com", "DIRECT"},
		{"IP-CIDR,8.8.8.8/32,PROXY,no-resolve", "suffix", "ipc", "8.8.8.8/32", "PROXY"},
		{"DOMAIN-SUFFIX,unknown-group.com,NO_SUCH_GROUP", "suffix", "suffix", "unknown-group.com", "PROXY"},
		{"https://play.google.com/store", "suffix", "suffix", "play.google.com", "PROXY"},
	}
	for _, tc := range cases {
		rt, val, tgt, ok := parseRuleBatchLine(tc.line, tc.forced, "PROXY", valid)
		if !ok || rt != tc.wantType || val != tc.wantVal || tgt != tc.wantTarget {
			t.Fatalf("line %q -> got (%s, %s, %s, %v), want (%s, %s, %s, true)",
				tc.line, rt, val, tgt, ok, tc.wantType, tc.wantVal, tc.wantTarget)
		}
	}
}

func TestBuildCoreDownloadSourcesAndPayloadVerify(t *testing.T) {
	asset := "https://github.com/MetaCubeX/mihomo/releases/download/v1.19.36/mihomo-linux-arm64-v1.19.36.gz"
	srcs := buildCoreDownloadSources(asset, "https://mirror.example.com")
	if len(srcs) < 5 || srcs[0].url != "https://mirror.example.com/"+asset || !srcs[0].proxy {
		t.Fatalf("custom mirror must be tried first: %#v", srcs)
	}

	// Build minimal valid ARM64 ELF header (EI_CLASS=2, e_machine=183) inside gzip and raw forms.
	elf := make([]byte, 64)
	copy(elf[:4], []byte{0x7f, 'E', 'L', 'F'})
	elf[4] = 2    // 64-bit
	elf[18] = 183 // AArch64

	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	_, _ = gw.Write(elf)
	_ = gw.Close()

	dir := t.TempDir()
	dst1 := filepath.Join(dir, "stage-gz.gz")
	if n, err := stageAndValidateCoreGz(bytes.NewReader(gzBuf.Bytes()), dst1, nil); err != nil || n != 64 {
		t.Fatalf("gzip ARM64 ELF should succeed, got n=%d err=%v", n, err)
	}
	dst2 := filepath.Join(dir, "stage-raw.gz")
	if n, err := stageAndValidateCoreGz(bytes.NewReader(elf), dst2, nil); err != nil || n != 64 {
		t.Fatalf("raw ARM64 ELF should succeed, got n=%d err=%v", n, err)
	}

	// Wrong architecture (x86_64 = 62) must be rejected cleanly without leaving staging file.
	badElf := append([]byte(nil), elf...)
	badElf[18] = 62
	dstBad := filepath.Join(dir, "stage-bad.gz")
	if _, err := stageAndValidateCoreGz(bytes.NewReader(badElf), dstBad, nil); err == nil {
		t.Fatalf("non-ARM64 ELF must be rejected")
	}
	if _, err := os.Stat(dstBad); !os.IsNotExist(err) {
		t.Fatalf("rejected upload must not leave destination file")
	}
}

func TestNodeIdentityFingerprintHashed(t *testing.T) {
	secret := "super-secret-uuid-1234"
	p1 := map[string]any{
		"type":   "vless",
		"server": "Example.COM",
		"port":   443,
		"uuid":   secret,
	}
	p2 := map[string]any{
		"type":   "VLESS",
		"server": "example.com",
		"port":   "443",
		"uuid":   secret,
	}
	p3 := map[string]any{
		"type":   "vless",
		"server": "example.com",
		"port":   443,
		"uuid":   "other-uuid",
	}

	fp1 := nodeIdentityFingerprint(p1)
	fp2 := nodeIdentityFingerprint(p2)
	fp3 := nodeIdentityFingerprint(p3)

	if len(fp1) != 16 {
		t.Fatalf("expected 16-char hex digest, got %q", fp1)
	}
	if strings.Contains(fp1, secret) || strings.Contains(fp1, "example.com") {
		t.Fatalf("fingerprint must not expose plaintext credentials or host: %q", fp1)
	}
	if fp1 != fp2 {
		t.Fatalf("equivalent nodes must produce identical fingerprint: %q vs %q", fp1, fp2)
	}
	if fp1 == fp3 {
		t.Fatalf("different credentials must produce different fingerprints")
	}
}

func TestWriteConfigFileMaterializesAllPoolProxiesForDelay(t *testing.T) {
	dir := t.TempDir()
	provDir := filepath.Join(dir, "core-data", "providers")
	if err := os.MkdirAll(provDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sub1 := "proxies:\n  - {name: HK-1, type: ss, server: 1.1.1.1, port: 443, cipher: aes-128-gcm, password: a}\n  - {name: Shared, type: ss, server: 2.2.2.2, port: 443, cipher: aes-128-gcm, password: b}\n"
	sub2 := "proxies:\n  - {name: Shared, type: ss, server: 3.3.3.3, port: 443, cipher: aes-128-gcm, password: c}\n"
	if err := os.WriteFile(filepath.Join(provDir, "sub1.yaml"), []byte(sub1), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(provDir, "sub2.yaml"), []byte(sub2), 0o600); err != nil {
		t.Fatal(err)
	}

	s := config.Default()
	s.SubProviders = []config.SubProvider{
		{ID: "sub1", Name: "SubA", URL: "https://example.com/1", Enabled: true},
		{ID: "sub2", Name: "SubB", URL: "https://example.com/2", Enabled: true},
	}
	a := &App{
		runDir:    dir,
		dataDir:   dir,
		settings:  s,
		httpPort:  DefaultHTTPPort,
		redirPort: DefaultRedirPort,
		dnsPort:   DefaultDNSPort,
		ctlPort:   DefaultControllerPort,
		secret:    "test",
	}

	raw, _, err := a.writeConfigFile()
	if err != nil {
		t.Fatalf("writeConfigFile failed: %v", err)
	}
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal generated config.yaml: %v", err)
	}
	topNames := map[string]bool{}
	for _, p := range doc.Proxies {
		topNames[p["name"].(string)] = true
	}
	if !topNames["HK-1"] {
		t.Fatalf("pool nodes must be present in top-level proxies so /proxies/{name}/delay works for unassigned pool nodes, got: %v", topNames)
	}
	if !topNames["Shared · SubA"] || !topNames["Shared · SubB"] {
		t.Fatalf("collision-renamed nodes must be present in top-level proxies, got: %v", topNames)
	}
}

func TestStaticAssetETagNotModified(t *testing.T) {
	a := &App{}
	h := a.routes()

	req1 := httptest.NewRequest(http.MethodGet, "/core.js", nil)
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("expected 200 for /core.js, got %d", rec1.Code)
	}
	etag := rec1.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected ETag header on static asset")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/core.js", nil)
	req2.Header.Set("If-None-Match", etag)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotModified {
		t.Fatalf("expected 304 for matching ETag, got %d", rec2.Code)
	}
}

func TestDecodeJSONLimit(t *testing.T) {
	big := `{"mode":"` + strings.Repeat("a", 128) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/mode", strings.NewReader(big))
	var out struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSON(req, 32, &out); err == nil {
		t.Fatalf("expected error when JSON body exceeds maxBytes")
	}
}

func TestDecodeJSONRejectsOversizedTrailingBytes(t *testing.T) {
	body := "{\"mode\":\"rule\"}" + strings.Repeat(" ", 128)
	request := httptest.NewRequest(http.MethodPost, "/api/mode", strings.NewReader(body))
	var decoded struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSON(request, 32, &decoded); err == nil {
		t.Fatal("expected trailing oversized content to be rejected")
	}
}

func TestDecodeJSONRejectsMultipleValues(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/mode", strings.NewReader("{\"mode\":\"rule\"}{\"mode\":\"global\"}"))
	var decoded struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSON(request, 128, &decoded); err == nil {
		t.Fatal("expected multiple JSON values to be rejected")
	}
}

func TestDecodeJSONAllowsEmptyOptionalBody(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/cache/fakeip/flush", nil)
	var decoded struct {
		CloseConnections bool `json:"close_connections"`
	}
	if err := decodeJSON(request, 64<<10, &decoded); err != nil {
		t.Fatalf("empty optional request body should keep its default behavior: %v", err)
	}
}

func TestWriteConfigFileDoesNotMutateSettingsDuringChainMaterialization(t *testing.T) {
	runDir := t.TempDir()
	settings := config.Default()
	settings.SubProviders = []config.SubProvider{{ID: "sub1", Name: "sub1", URL: "https://example.com/sub", Enabled: true}}
	settings.Groups = []config.ProxyGroupSpec{
		{Name: "PROXY", Type: config.GroupTypeSelect, Proxies: []string{"DIRECT"}},
		{Name: "AUTO-DELAY", Type: config.GroupTypeURLTest, Proxies: []string{"DIRECT"}},
	}
	settings.ChainProxies = []config.ChainProxySpec{{Name: "chain-node", Front: "front-node", Landing: "landing-node", Groups: []string{"PROXY"}, Enabled: true}}
	a := &App{
		runDir: runDir, dataDir: t.TempDir(), settings: settings,
		ctlPort: DefaultControllerPort, secret: "test-secret", httpPort: DefaultHTTPPort,
		redirPort: DefaultRedirPort, dnsPort: DefaultDNSPort, lanIP: "192.168.1.1",
	}
	providerPath := filepath.Join(runDir, "core-data", "providers", "sub1.yaml")
	if err := os.MkdirAll(filepath.Dir(providerPath), 0o755); err != nil {
		t.Fatal(err)
	}
	providerYAML, err := yaml.Marshal(map[string]any{"proxies": []map[string]any{
		{"name": "front-node", "type": "ss", "server": "front.example", "port": 443, "cipher": "aes-128-gcm", "password": "secret"},
		{"name": "landing-node", "type": "ss", "server": "landing.example", "port": 443, "cipher": "aes-128-gcm", "password": "secret"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(providerPath, providerYAML, 0o600); err != nil {
		t.Fatal(err)
	}

	original := append([]string(nil), a.settings.Groups[0].Proxies...)
	if _, _, err := a.writeConfigFile(); err != nil {
		t.Fatal(err)
	}
	if len(a.settings.Groups[0].Proxies) != len(original) || a.settings.Groups[0].Proxies[0] != original[0] {
		t.Fatalf("rendering wrote virtual chain nodes into user settings: got %v, want %v", a.settings.Groups[0].Proxies, original)
	}
}
