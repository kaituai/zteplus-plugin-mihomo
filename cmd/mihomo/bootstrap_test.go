package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStreamBootstrapGzELF(t *testing.T) {
	gzPath := filepath.Join("..", "..", "dist", "mihomo-core-arm64-lean.gz")
	if _, err := os.Stat(gzPath); err != nil {
		t.Skip("dist/mihomo-core-arm64-lean.gz not built yet; skip bootstrap archive test")
	}
	tmpDir := t.TempDir()
	dst := filepath.Join(tmpDir, "mihomo")

	gzBytes, err := os.ReadFile(gzPath)
	if err != nil {
		t.Fatal(err)
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _ = pw.Write(gzBytes)
		_ = pw.Close()
	}()

	savedStdin := os.Stdin
	os.Stdin = pr
	code := runCoreUnpackHelper([]string{dst, "gz"})
	os.Stdin = savedStdin
	_ = pr.Close()
	if code != 0 {
		t.Fatalf("runCoreUnpackHelper returned non-zero: %d", code)
	}

	sz, verr := verifyELFAtPath(dst)
	if verr != nil || sz < minCoreELFSizeBytes || sz > maxLeanELFSizeBytes {
		t.Fatalf("unexpected unpacked lean ELF size=%d err=%v", sz, verr)
	}
	if bootstrapCoreSHA256 != "PLACEHOLDER_UPX_LEAN_SHA256" {
		if got := sha256HexOfFile(dst); got != bootstrapCoreSHA256 {
			t.Fatalf("unpacked ELF sha256 mismatch with pinned bootstrapCoreSHA256: got %s want %s", got, bootstrapCoreSHA256)
		}
	}
}
