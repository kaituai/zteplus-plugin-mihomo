package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestStreamBootstrapGzELF(t *testing.T) {
	gzPath := filepath.Join("..", "..", "dist", "mihomo-core-arm64-lean.gz")
	gzBytes, err := os.ReadFile(gzPath)
	if err != nil {
		t.Skip("dist/mihomo-core-arm64-lean.gz not built yet; skip bootstrap archive test")
	}
	h := sha256.Sum256(gzBytes)
	if got := hex.EncodeToString(h[:]); got != "61730452c19972ae09331808fc97313fcdd8bc3d71214406fd53213f60852049" {
		t.Fatalf("gzip archive sha256 mismatch: got %s", got)
	}

	tmpDir := t.TempDir()
	dst := filepath.Join(tmpDir, "mihomo")

	// Feed gz bytes into the unpack helper via stdin using an exec of test helper process or direct pipe.
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _ = pw.Write(gzBytes)
		_ = pw.Close()
	}()

	// Save/restore os.Stdin so helper reads from our pipe.
	savedStdin := os.Stdin
	os.Stdin = pr
	code := runCoreUnpackHelper([]string{dst, "gz"})
	os.Stdin = savedStdin
	_ = pr.Close()
	if code != 0 {
		t.Fatalf("runCoreUnpackHelper returned non-zero: %d", code)
	}

	sz, verr := verifyELFAtPath(dst)
	if verr != nil || sz != leanCoreELFSize {
		t.Fatalf("unexpected unpacked ELF size=%d (want %d) err=%v", sz, leanCoreELFSize, verr)
	}
	if got := sha256HexOfFile(dst); got != bootstrapCoreSHA256 {
		t.Fatalf("unpacked ELF sha256 mismatch with pinned bootstrapCoreSHA256: got %s want %s", got, bootstrapCoreSHA256)
	}
}
