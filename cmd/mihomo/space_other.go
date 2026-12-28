//go:build !linux

package main

const (
	flashFloorBytes     = 4 * 1024 * 1024
	coreSpaceFloorBytes = 62 * 1024 * 1024
)

func dirFreeBytes(dir string) (uint64, error) { return 0, nil }
func checkSpaceForCore(dir string) error      { return nil }
func hasFlashHeadroom(dir string, extraBytes uint64) bool {
	return true
}

