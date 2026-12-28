package main

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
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
	elf[4] = 2   // 64-bit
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

