package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestUnpackBootstrapResponseTracksCompressedLength(t *testing.T) {
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	if _, err := gz.Write([]byte("synthetic core archive")); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	unpack := func(src io.Reader, dstPath, format string) (int64, error) {
		if format != "gz" {
			t.Fatalf("unexpected archive format %q", format)
		}
		if _, err := io.Copy(io.Discard, src); err != nil {
			return 0, err
		}
		elf := make([]byte, minCoreELFSizeBytes)
		copy(elf[:4], []byte{0x7f, 'E', 'L', 'F'})
		elf[4] = 2
		elf[18] = 183
		if err := os.WriteFile(dstPath, elf, 0o755); err != nil {
			return 0, err
		}
		return int64(len(elf)), nil
	}

	newResponse := func(contentLength int64) *http.Response {
		return &http.Response{Body: io.NopCloser(bytes.NewReader(archive.Bytes())), ContentLength: contentLength}
	}

	t.Run("complete response", func(t *testing.T) {
		dst := filepath.Join(t.TempDir(), "mihomo")
		if err := unpackBootstrapResponse(newResponse(int64(archive.Len())), dst, nil, "", unpack); err != nil {
			t.Fatalf("complete response rejected: %v", err)
		}
	})

	t.Run("incomplete response", func(t *testing.T) {
		dst := filepath.Join(t.TempDir(), "mihomo")
		resp := newResponse(int64(archive.Len() + 1))
		if err := unpackBootstrapResponse(resp, dst, nil, "", unpack); err == nil {
			t.Fatal("expected content-length mismatch")
		}
		if _, err := os.Stat(dst); !os.IsNotExist(err) {
			t.Fatalf("mismatched response left destination behind: %v", err)
		}
	})
}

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
	// Note: dist/mihomo-core-arm64-lean.gz is compiled locally from source and is NOT byte-identical to the
	// pinned remote bootstrap asset (bootstrapCoreSHA256 points at v1.4.14). Local compilation only validates
	// ELF structure, size bounds and non-empty pinned hash; remote asset SHA-256 pinning is covered in TestPinnedBootstrapSHA256.
	selfSHA := sha256HexOfFile(dst)
	if len(selfSHA) != 64 || bootstrapCoreSHA256 == "" {
		t.Fatalf("invalid sha256 state: self=%q pinned=%q", selfSHA, bootstrapCoreSHA256)
	}
}
