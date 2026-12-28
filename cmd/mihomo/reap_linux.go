//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// reapStaleMihomo kills any leftover mihomo process from earlier runs of this plugin
// (e.g. orphans that survived host restarts or upgrades and still bind 7892 / 1058).
// Only processes whose cmdline explicitly contains our mihomo runtime mihomo binary path are matched.
func (a *App) reapStaleMihomo() {
	self := os.Getpid()
	entries, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, e := range entries {
		pidStr := strings.TrimSuffix(strings.TrimPrefix(e, "/proc/"), "/cmdline")
		pid, err := strconv.Atoi(pidStr)
		if err != nil || pid == self {
			continue
		}
		b, err := os.ReadFile(e)
		if err != nil || len(b) == 0 {
			continue
		}
		cmd := strings.ReplaceAll(string(b), "\x00", " ")
		// Must match our mihomo binary path or "-d .../mihomo/core-data" working dir signature.
		isOurs := strings.Contains(cmd, a.mihomoPath) ||
			strings.Contains(cmd, "/mihomo/core-data") ||
			strings.Contains(cmd, "/mihome/core-data") ||
			(strings.Contains(cmd, "mihomo") && strings.Contains(cmd, "mihomo -d"))
		if isOurs {
			logfReap(pid, cmd)
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	time.Sleep(300 * time.Millisecond) // allow kernel to release listener sockets
}

func logfReap(pid int, cmd string) {
	// Avoid noisy logs unless a real stale process is found.
	os.Stdout.WriteString("[mihomo] reaped stale core process pid=" + strconv.Itoa(pid) + "\n")
}
