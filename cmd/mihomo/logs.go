package main

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// LogEntry represents one structured mihomo log line kept in the in-memory ring buffer.
type LogEntry struct {
	ID      uint64 `json:"id"`
	Time    string `json:"time"`    // Legacy HH:mm:ss (kept for log text export)
	TsMs    int64  `json:"ts_ms"`   // Unix timestamp in milliseconds for exact browser-local YYYY-MM-DD HH:mm:ss rendering
	Level   string `json:"level"`   // debug | info | warning | error
	Message string `json:"message"`
}

// LogBuffer captures mihomo stdout/stderr lines in a bounded RAM ring buffer (zero flash writes).
type LogBuffer struct {
	mu      sync.Mutex
	max     int
	nextID  uint64
	entries []LogEntry
	partial bytes.Buffer
}

func NewLogBuffer(maxEntries int) *LogBuffer {
	if maxEntries <= 0 {
		maxEntries = 400
	}
	return &LogBuffer{
		max:     maxEntries,
		entries: make([]LogEntry, 0, maxEntries),
	}
}

// Write implements io.Writer so it can be attached via io.MultiWriter to mihomo's stdout/stderr.
func (b *LogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.partial.Write(p)
	for {
		line, err := b.partial.ReadString('\n')
		if err != nil {
			// Incomplete line; put back for next write unless buffer grew unbounded.
			if len(line) > 0 && len(line) < 16384 {
				b.partial.Reset()
				b.partial.WriteString(line)
			}
			break
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		b.appendLocked(parseMihomoLogLine(line))
	}
	return len(p), nil
}

func (b *LogBuffer) appendLocked(e LogEntry) {
	b.nextID++
	e.ID = b.nextID
	if e.TsMs == 0 {
		e.TsMs = time.Now().UnixMilli()
	}
	if e.Time == "" {
		e.Time = time.UnixMilli(e.TsMs).Format("15:04:05")
	}
	if len(b.entries) >= b.max {
		copy(b.entries, b.entries[1:])
		b.entries[len(b.entries)-1] = e
	} else {
		b.entries = append(b.entries, e)
	}
}

func (b *LogBuffer) Clear() {
	b.mu.Lock()
	b.entries = b.entries[:0]
	b.mu.Unlock()
}

func (b *LogBuffer) List(level string, limit int) []LogEntry {
	b.mu.Lock()
	defer b.mu.Unlock()
	lvl := normalizeLogLevelFilter(level)
	if limit <= 0 || limit > b.max {
		limit = b.max
	}
	out := make([]LogEntry, 0, len(b.entries))
	for _, e := range b.entries {
		if matchesLogLevel(e.Level, lvl) {
			out = append(out, e)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func normalizeLogLevelFilter(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return "debug"
	case "info":
		return "info"
	case "warn", "warning":
		return "warning"
	case "err", "error":
		return "error"
	default:
		return "all"
	}
}

func logLevelRank(l string) int {
	switch l {
	case "debug":
		return 0
	case "info":
		return 1
	case "warning":
		return 2
	case "error":
		return 3
	default:
		return 1
	}
}

func matchesLogLevel(entryLevel, filter string) bool {
	if filter == "" || filter == "all" {
		return true
	}
	return logLevelRank(entryLevel) >= logLevelRank(filter)
}

// parseMihomoLogLine extracts time, level, and msg from mihomo logfmt lines such as:
// time="2026-12-28T09:07:33.536Z" level=info msg="Start initial..."
func parseMihomoLogLine(line string) LogEntry {
	nowMs := time.Now().UnixMilli()
	e := LogEntry{
		Time:  time.UnixMilli(nowMs).UTC().Format("15:04:05"),
		TsMs:  nowMs,
		Level: "info",
		Message: line,
	}
	if tVal, ok := extractLogfmtField(line, "time="); ok {
		if ts, err := time.Parse(time.RFC3339Nano, tVal); err == nil {
			e.TsMs = ts.UnixMilli()
			e.Time = ts.UTC().Format("15:04:05")
		} else if t2, err2 := time.Parse("2006-01-02 15:04:05", tVal); err2 == nil {
			// Non-RFC3339 timestamps on ZTE stock firmware have no zone suffix; they are UTC.
			t2utc := time.Date(t2.Year(), t2.Month(), t2.Day(), t2.Hour(), t2.Minute(), t2.Second(), 0, time.UTC)
			e.TsMs = t2utc.UnixMilli()
			e.Time = t2utc.Format("15:04:05")
		}
	}
	if lv, ok := extractLogfmtField(line, "level="); ok {
		switch strings.ToLower(lv) {
		case "debug":
			e.Level = "debug"
		case "warn", "warning":
			e.Level = "warning"
		case "error", "err", "fatal", "panic":
			e.Level = "error"
		default:
			e.Level = "info"
		}
	}
	if msg, ok := extractLogfmtField(line, "msg="); ok {
		e.Message = msg
	}
	return e
}

func extractLogfmtField(line, key string) (string, bool) {
	idx := strings.Index(line, key)
	if idx < 0 {
		return "", false
	}
	rest := line[idx+len(key):]
	if rest == "" {
		return "", false
	}
	if rest[0] == '"' {
		// Unquote Go-style quoted string cleanly.
		var sb strings.Builder
		escaped := false
		for i := 1; i < len(rest); i++ {
			c := rest[i]
			if escaped {
				switch c {
				case 'n':
					sb.WriteByte('\n')
				case 't':
					sb.WriteByte('\t')
				default:
					sb.WriteByte(c)
				}
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				return sb.String(), true
			}
			sb.WriteByte(c)
		}
		return sb.String(), true
	}
	if sp := strings.IndexByte(rest, ' '); sp >= 0 {
		return rest[:sp], true
	}
	return rest, true
}

func (a *App) handleLogsGet(w http.ResponseWriter, r *http.Request) {
	level := r.URL.Query().Get("level")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 250
	}
	items := a.logBuf.List(level, limit)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": items})
}

func (a *App) handleLogsClear(w http.ResponseWriter, r *http.Request) {
	a.logBuf.Clear()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleLogsStream proxies mihomo's native HTTP streaming /logs endpoint as NDJSON.
func (a *App) handleLogsStream(w http.ResponseWriter, r *http.Request) {
	level := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("level")))
	switch level {
	case "debug", "info", "warning", "error":
	default:
		level = "info"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	q := url.Values{"level": {level}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+a.client.Addr+"/logs?"+q.Encode(), nil)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if a.client.Secret != "" {
		req.Header.Set("Authorization", "Bearer "+a.client.Secret)
	}
	tr := &http.Transport{Proxy: nil}
	defer tr.CloseIdleConnections()
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	defer resp.Body.Close()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	buf := make([]byte, 4096)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if rerr != nil {
			return
		}
	}
}
