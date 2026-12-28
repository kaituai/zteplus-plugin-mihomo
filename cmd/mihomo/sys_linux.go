//go:build linux

package main

import "syscall"

// Keep mihomo in the SAME process group as the companion (return nil SysProcAttr).
// ZTEPlus host stops plugins via killProcessGroup(companionPGID); sharing the PGID
// ensures mihomo is ALWAYS terminated together with the companion and never becomes
// an orphan holding ports 7892/1058.
func sysProcAttr() *syscall.SysProcAttr { return nil }

func terminateProcess(pid int) {
	_ = syscall.Kill(pid, syscall.SIGTERM)
}
