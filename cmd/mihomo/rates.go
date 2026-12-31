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
	mu         sync.Mutex
	snapshotMu sync.Mutex
	last       map[string]rateSamplePair // key: connID -> last cumulative counters
	snapshotAt time.Time
	cached     *connectionSnapshot
}

type rateSamplePair struct {
	down  int64
	up    int64
	at    time.Time
	dRate float64 // B/s instantaneous smoothed
	uRate float64
}

func newRateTracker() *rateTracker {
	return &rateTracker{last: map[string]rateSamplePair{}}
}

type connRateResult struct {
	PerConn map[string][2]float64 `json:"per_conn"` // connID -> [downBps, upBps]
	PerDev  map[string][2]float64 `json:"per_dev"`  // srcIP -> [downBps, upBps]
}

type connectionSnapshot struct {
	raw         json.RawMessage
	rates       connRateResult
	proxyConns  int
	directConns int
	totalDown   int64
}

func (rt *rateTracker) snapshot(ctx context.Context, fetch func(context.Context) (json.RawMessage, error)) (*connectionSnapshot, error) {
	rt.snapshotMu.Lock()
	defer rt.snapshotMu.Unlock()

	if rt.cached != nil && time.Since(rt.snapshotAt) < time.Second {
		return rt.cached, nil
	}

	raw, err := fetch(ctx)
	if err != nil {
		return nil, err
	}
	snapshot := rt.compute(raw)
	rt.cached = snapshot
	rt.snapshotAt = time.Now()
	return snapshot, nil
}

func (rt *rateTracker) compute(raw json.RawMessage) *connectionSnapshot {
	snapshot := &connectionSnapshot{
		raw: raw,
		rates: connRateResult{
			PerConn: map[string][2]float64{},
			PerDev:  map[string][2]float64{},
		},
	}
	var doc struct {
		Connections []struct {
			ID       string   `json:"id"`
			Download int64    `json:"download"`
			Upload   int64    `json:"upload"`
			Chains   []string `json:"chains"`
			Metadata struct {
				SourceIP string `json:"sourceIP"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return snapshot
	}

	rt.mu.Lock()
	defer rt.mu.Unlock()
	now := time.Now()
	nextConn := make(map[string]rateSamplePair, len(doc.Connections))
	for _, c := range doc.Connections {
		d, u := c.Download, c.Upload
		if len(c.Chains) > 0 && c.Chains[0] == "DIRECT" {
			snapshot.directConns++
		} else {
			snapshot.proxyConns++
		}
		snapshot.totalDown += d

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
		snapshot.rates.PerConn[c.ID] = [2]float64{dRate, uRate}

		sip := c.Metadata.SourceIP
		if sip != "" {
			deviceRate := snapshot.rates.PerDev[sip]
			deviceRate[0] += dRate
			deviceRate[1] += uRate
			snapshot.rates.PerDev[sip] = deviceRate
		}
	}
	rt.last = nextConn
	for sip, deviceRate := range snapshot.rates.PerDev {
		deviceRate[0] = math.Round(deviceRate[0])
		deviceRate[1] = math.Round(deviceRate[1])
		snapshot.rates.PerDev[sip] = deviceRate
	}
	return snapshot
}

func (a *App) connectionSnapshot(ctx context.Context) (*connectionSnapshot, error) {
	tracker := a.connRates
	if tracker == nil {
		tracker = newRateTracker()
	}
	return tracker.snapshot(ctx, a.client.ConnectionsRaw)
}

// UpdateSafeUp helper on anonymous struct via method is not allowed; use field directly.
func (a *App) handleConnectionsWithRates(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	snapshot, err := a.connectionSnapshot(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	raw := snapshot.raw
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// Merge rates envelope alongside mihomo's original JSON fields (`connections`, `downloadTotal`, `uploadTotal`).
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil {
		_, _ = w.Write(raw)
		return
	}
	rb, _ := json.Marshal(snapshot.rates)
	envelope["rates"] = rb
	out, err := json.Marshal(envelope)
	if err != nil {
		_, _ = w.Write(raw)
		return
	}
	_, _ = w.Write(out)
}
