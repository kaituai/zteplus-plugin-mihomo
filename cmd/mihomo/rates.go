package main

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"sync"
	"time"
)

// connRateSample tracks per-connection and per-client-IP delta rates between polls (computed server-side
// so LAN clients all see identical accurate speeds even if they open/close tabs).
type rateTracker struct {
	mu        sync.Mutex
	last      map[string]rateSamplePair // key: connID -> last cumulative counters
	lastDev   map[string]rateSamplePair // key: sourceIP -> last cumulative counters
	updatedAt time.Time
}

type rateSamplePair struct {
	down  int64
	up    int64
	at    time.Time
	dRate float64 // B/s instantaneous smoothed
	uRate float64
}

func newRateTracker() *rateTracker {
	return &rateTracker{last: map[string]rateSamplePair{}, lastDev: map[string]rateSamplePair{}}
}

type connRateResult struct {
	PerConn map[string][2]float64 `json:"per_conn"` // connID -> [downBps, upBps]
	PerDev  map[string][2]float64 `json:"per_dev"`  // srcIP -> [downBps, upBps]
}

func (rt *rateTracker) compute(raw json.RawMessage) connRateResult {
	res := connRateResult{PerConn: map[string][2]float64{}, PerDev: map[string][2]float64{}}
	var doc struct {
		Connections []struct {
			ID       string `json:"id"`
			Download int64  `json:"download"`
			Upload   int64  `json:"upload"`
			Metadata struct {
				SourceIP string `json:"sourceIP"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return res
	}

	rt.mu.Lock()
	defer rt.mu.Unlock()
	now := time.Now()
	nextConn := make(map[string]rateSamplePair, len(doc.Connections))
	nextDev := make(map[string]rateSamplePair)

	devTotals := map[string][2]int64{}
	for _, c := range doc.Connections {
		d, u := c.Download, c.Upload
		nextConn[c.ID] = rateSamplePair{down: d, up: u, at: now}
		var dRate, uRate float64
		if prev, ok := rt.last[c.ID]; ok {
			dt := now.Sub(prev.at).Seconds()
			if dt >= 0.5 && dt <= 120 && d >= prev.down && u >= prev.up {
				dRate = float64(d-prev.down) / dt
				uRate = float64(u-prev.up) / dt
				// Smooth slightly with previous instantaneous to avoid spiky jitter
				if prev.dRate > 0 {
					dRate = 0.65*dRate + 0.35*prev.dRate
					uRate = 0.65*uRate + 0.35*prev.uRate
				}
			}
		}
		dRate = math.Round(dRate)
		uRate = math.Round(uRate)
		p := nextConn[c.ID]
		p.dRate, p.uRate = dRate, uRate
		nextConn[c.ID] = p
		res.PerConn[c.ID] = [2]float64{dRate, uRate}

		sip := c.Metadata.SourceIP
		if sip != "" {
			acc := devTotals[sip]
			acc[0] += d
			acc[1] += u
			devTotals[sip] = acc
		}
	}
	rt.last = nextConn

	for sip, totals := range devTotals {
		d, u := totals[0], totals[1]
		var dRate, uRate float64
		if prev, ok := rt.lastDev[sip]; ok {
			dt := now.Sub(prev.at).Seconds()
			if dt >= 0.5 && dt <= 120 && d >= prev.down && u >= prev.up {
				dRate = float64(d-prev.down) / dt
				uRate = float64(u-prev.up) / dt
				if prev.dRate > 0 {
					dRate = 0.65*dRate + 0.35*prev.dRate
					uRate = 0.65*uRate + 0.35*prev.uRate
				}
			}
		}
		dRate = math.Round(dRate)
		uRate = math.Round(uRate)
		nextDev[sip] = rateSamplePair{down: d, up: u, at: now, dRate: dRate, uRate: uRate}
		res.PerDev[sip] = [2]float64{dRate, uRate}
	}
	rt.lastDev = nextDev
	rt.updatedAt = now
	return res
}

// UpdateSafeUp helper on anonymous struct via method is not allowed; use field directly.
func (a *App) handleConnectionsWithRates(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	raw, err := a.client.ConnectionsRaw(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	rates := a.connRates.compute(raw)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// Merge rates envelope alongside mihomo's original JSON fields (`connections`, `downloadTotal`, `uploadTotal`).
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil {
		_, _ = w.Write(raw)
		return
	}
	rb, _ := json.Marshal(rates)
	envelope["rates"] = rb
	out, err := json.Marshal(envelope)
	if err != nil {
		_, _ = w.Write(raw)
		return
	}
	_, _ = w.Write(out)
}
