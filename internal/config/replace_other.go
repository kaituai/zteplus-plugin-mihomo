//go:build !windows

package config

import (
	"errors"
	"os"
	"syscall"
)

func replaceSettingsFile(source, destination string) error {
	if err := os.Rename(source, destination); err == nil {
		return nil
	} else if !errors.Is(err, syscall.EEXIST) {
		return err
	}
	if err := syscall.Unlink(destination); err != nil {
		return err
	}
	return os.Rename(source, destination)
}
