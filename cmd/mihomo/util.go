package main

import (
	"fmt"
	"log"
	"strings"
)

func fmtSprint(v any) string { return fmt.Sprint(v) }

func logErrorf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Printf("ERROR: %s", msg)
	if strings.TrimSpace(msg) != "" {
		// Errors logged to stdout/stderr automatically flow to ZTEPlus 64 KiB in-memory log ring.
	}
}
