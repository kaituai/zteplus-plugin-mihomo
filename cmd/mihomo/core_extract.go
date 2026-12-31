package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ulikunitz/xz"
)

// Bundled lean core is now UPX-packed (~8.3 MiB on tmpfs vs 35.06 MiB uncompressed); UPX self-extracts in RAM.
const (
	minCoreELFSizeBytes   = 4 * 1024 * 1024
	leanCoreELFSize       = 36765820 // legacy uncompressed lean ELF size (kept for tests/back-compat)
	leanCoreMinSpaceBytes = 14 * 1024 * 1024
	stageMinFreeBytes     = 12 * 1024 * 1024
)

// cleanupExtractedCoreELF removes the unpacked mihomo core binary from tmpfs so stopping the plugin
// immediately returns tmpfs capacity to host .exec-cache and firmware OTA (Issue #9).
func cleanupExtractedCoreELF() {
	for _, p := range []string{
		"/var/tmp/zteplus-mihomo-core/mihomo",
		"/var/tmp/zteplus-mihomo-core/mihomo.stamp",
		"/var/tmp/zteplus-mihomo-core/mihomo.part",
		"/var/tmp/zteplus-mihome-core/mihomo",
	} {
		_ = os.Remove(p)
	}
	_ = os.RemoveAll("/var/tmp/zteplus-mihomo-core/.stage")
}

// runCoreUnpackHelper is executed in a fresh child process (`companion --core-unpack <dst> <xz|gz>`)
// spawned by run.sh or the companion. Before writing the uncompressed ELF to tmpfs, the child moves
// ONLY ITSELF to the root memory cgroup (if permitted). Consequently, tmpfs `shmem` pages created for
// the ELF file belong to the system root cgroup rather than the plugin's memory cgroup — while mihomo
// later exec's them as normal file-backed executable pages (not charged to plugin cgroup usage).
// Meanwhile the companion process never leaves its cgroup, so HTTP health probes stay isolated and responsive.
func runCoreUnpackHelper(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: --core-unpack <dst> <xz|gz>")
		return 2
	}
	dst, format := args[0], args[1]
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	moveSelfToRootMemoryCgroup()

	tmp := dst + ".part"
	_ = os.Remove(tmp)
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		fmt.Fprintln(os.Stderr, "open tmp failed:", err)
		return 1
	}

	var r io.Reader = bufio.NewReaderSize(os.Stdin, 64*1024)
	switch format {
	case "xz":
		xr, xerr := xz.NewReader(r)
		if xerr != nil {
			out.Close()
			_ = os.Remove(tmp)
			fmt.Fprintln(os.Stderr, "xz reader init failed:", xerr)
			return 1
		}
		r = xr
	case "gz":
		gz, gerr := gzip.NewReader(r)
		if gerr != nil {
			out.Close()
			_ = os.Remove(tmp)
			fmt.Fprintln(os.Stderr, "gzip reader init failed:", gerr)
			return 1
		}
		defer gz.Close()
		r = gz
	default:
		out.Close()
		_ = os.Remove(tmp)
		fmt.Fprintln(os.Stderr, "unsupported format:", format)
		return 2
	}

	// Stream full decompressed ELF (cap at 128 MiB to prevent bombs).
	n, cerr := io.Copy(out, io.LimitReader(r, 128<<20))
	cerrClose := out.Close()
	if cerr == nil {
		cerr = cerrClose
	}
	if cerr != nil {
		_ = os.Remove(tmp)
		fmt.Fprintln(os.Stderr, "write ELF failed (tmpfs full?):", cerr)
		return 1
	}
	_ = os.Chmod(tmp, 0o755)
	sz, verr := verifyELFAtPath(tmp)
	if verr != nil || sz != n {
		_ = os.Remove(tmp)
		fmt.Fprintln(os.Stderr, "ARM64 ELF verification failed:", verr)
		return 1
	}
	// Remove destination first if we want atomic replace without keeping two ELFs on disk during rename
	// (rename replaces in place, POSIX guarantees atomic switch of directory entry).
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		fmt.Fprintln(os.Stderr, "rename ELF failed:", err)
		return 1
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"ok": true, "size": sz})
	return 0
}

// moveSelfToRootMemoryCgroup best-effort moves current process to top-level memory cgroup.
// If cgroup is not mounted or permission denied, it silently no-ops (non-fatal).
func moveSelfToRootMemoryCgroup() {
	// Common cgroup v1 memory mount locations on ZTE firmware.
	for _, root := range []string{"/sys/fs/cgroup/memory/cgroup.procs", "/sys/fs/cgroup/cgroup.procs"} {
		if st, err := os.Stat(root); err == nil && !st.IsDir() {
			pidStr := strconv.Itoa(os.Getpid())
			if err := os.WriteFile(root, []byte(pidStr), 0o644); err == nil {
				return
			}
		}
	}
}

// runStreamUnpackHelper feeds `src` into a child helper process to unpack xz/gz to dstPath.
func runStreamUnpackHelper(src io.Reader, dstPath, format string) (int64, error) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = os.Args[0]
	}
	cmd := exec.Command(exe, "--core-unpack", dstPath, format)
	cmd.Stdin = src
	cmd.Stdout = nil
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return 0, err
	}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	errBytes, _ := io.ReadAll(io.LimitReader(stderrPipe, 4096))
	werr := cmd.Wait()
	if werr != nil {
		msg := strings.TrimSpace(string(errBytes))
		if msg == "" {
			msg = werr.Error()
		}
		return 0, fmt.Errorf("%s", msg)
	}
	sz, verr := verifyELFAtPath(dstPath)
	if verr != nil {
		return 0, verr
	}
	return sz, nil
}

func extractFileUnpackHelper(srcPath, dstPath, format string) (int64, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return runStreamUnpackHelper(f, dstPath, format)
}

// extractBundledCoreFromPkg decompresses ${pkgDir}/bin/mihomo.xz via helper into dstPath.
func (a *App) extractBundledCoreFromPkg(dstPath string) error {
	src := filepath.Join(a.pkgDir, "bin", "mihomo.xz")
	if fi, err := os.Stat(src); err != nil || fi.Size() == 0 {
		return fmt.Errorf("插件包内未内置 mihomo.xz")
	}
	_, err := extractFileUnpackHelper(src, dstPath, "xz")
	if err != nil {
		_ = os.Remove(dstPath)
		return fmt.Errorf("本地内置内核解压失败：%w", err)
	}
	return nil
}
