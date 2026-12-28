//go:build linux

package main

import (
	"fmt"
	"syscall"
)

const (
	flashFloorBytes     = 4 * 1024 * 1024  // keep >= 4 MiB free (well above 2.5 MiB hard floor)
	coreSpaceFloorBytes = 66 * 1024 * 1024 // mihomo arm64 ELF is ~60-64 MiB
)

func dirFreeBytes(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

func checkSpaceForCore(dir string) error {
	avail, err := dirFreeBytes(dir)
	if err == nil && avail < coreSpaceFloorBytes {
		return fmt.Errorf("系统临时分区剩余空间不足（可用 %.1f MB，需要约 62 MB）", float64(avail)/1048576.0)
	}
	return nil
}

func hasFlashHeadroom(dir string, extraBytes uint64) bool {
	avail, err := dirFreeBytes(dir)
	if err != nil {
		return false
	}
	return avail > flashFloorBytes+extraBytes
}
