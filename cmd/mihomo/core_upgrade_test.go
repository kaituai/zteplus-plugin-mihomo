package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
)

func TestCoreReleaseAssetValidation(t *testing.T) {
	if !isTrustedGitHubAssetURL("https://github.com/MetaCubeX/mihomo/releases/download/v1.0.0/mihomo-linux-arm64-v1.0.0.gz") {
		t.Fatal("official GitHub release asset should be trusted")
	}
	for _, raw := range []string{
		"http://github.com/example.gz",
		"https://github.com.attacker.example/example.gz",
		"https://evil.example/example.gz",
		"https://user@github.com/example.gz",
		"https://github.com/attacker/repo/releases/download/v1.0.0/core.gz",
	} {
		if isTrustedGitHubAssetURL(raw) {
			t.Errorf("untrusted release asset URL accepted: %s", raw)
		}
	}
	if !isSHA256Hex(strings.Repeat("a", 64)) {
		t.Fatal("valid SHA-256 was rejected")
	}
	for _, digest := range []string{"", "sha256:abc", "z" + strings.Repeat("a", 63)} {
		if isSHA256Hex(digest) {
			t.Errorf("invalid SHA-256 was accepted: %q", digest)
		}
	}
}

func TestDownloadGzToStageChecksOfficialAssetDigest(t *testing.T) {
	elf := make([]byte, 64)
	copy(elf[:4], []byte{0x7f, 'E', 'L', 'F'})
	elf[4] = 2
	elf[18] = 183
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(elf); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(compressed.Bytes())
	stagePath := filepath.Join(t.TempDir(), "stage.gz")
	if _, err := stageAndVerifyCoreGz(bytes.NewReader(compressed.Bytes()), stagePath, hex.EncodeToString(digest[:]), int64(compressed.Len()), nil); err != nil {
		t.Fatalf("valid asset digest should pass: %v", err)
	}
	wrong := strings.Repeat("0", 64)
	if _, err := stageAndVerifyCoreGz(bytes.NewReader(compressed.Bytes()), stagePath, wrong, int64(compressed.Len()), nil); err == nil {
		t.Fatal("mismatched asset digest should fail")
	}
	if _, err := stageAndVerifyCoreGz(bytes.NewReader(compressed.Bytes()), stagePath, hex.EncodeToString(digest[:]), int64(compressed.Len()+1), nil); err == nil {
		t.Fatal("short asset payload should fail")
	}
	tooLong := append(append([]byte(nil), compressed.Bytes()...), 0)
	if _, err := stageAndVerifyCoreGz(bytes.NewReader(tooLong), stagePath, hex.EncodeToString(digest[:]), int64(compressed.Len()), nil); err == nil {
		t.Fatal("overlong asset payload should fail")
	}
}
