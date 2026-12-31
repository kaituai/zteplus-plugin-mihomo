package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRateTrackerSnapshotReusesFreshData(t *testing.T) {
	tracker := newRateTracker()
	var fetches int
	fetch := func(context.Context) (json.RawMessage, error) {
		fetches++
		return json.RawMessage(`{"connections":[]}`), nil
	}

	first, err := tracker.snapshot(context.Background(), fetch)
	if err != nil {
		t.Fatal(err)
	}
	second, err := tracker.snapshot(context.Background(), fetch)
	if err != nil {
		t.Fatal(err)
	}
	if fetches != 1 || first != second {
		t.Fatalf("fresh snapshot should be shared, fetches=%d same=%v", fetches, first == second)
	}
}

func TestRateTrackerSumsCurrentConnectionRatesPerDevice(t *testing.T) {
	tracker := newRateTracker()
	previous := time.Now().Add(-time.Second)
	tracker.last["closing-connection"] = rateSamplePair{down: 1000, up: 100, at: previous}
	tracker.last["active-connection"] = rateSamplePair{down: 2000, up: 200, at: previous}

	snapshot := tracker.compute(json.RawMessage(`{"connections":[{"id":"active-connection","download":2500,"upload":350,"chains":["proxy"],"metadata":{"sourceIP":"192.0.2.10"}}]}`))
	deviceRate := snapshot.rates.PerDev["192.0.2.10"]
	if deviceRate[0] < 400 || deviceRate[0] > 600 || deviceRate[1] < 100 || deviceRate[1] > 200 {
		t.Fatalf("device rate should follow remaining connection deltas, got %v", deviceRate)
	}
}

func TestHandleBuildIDReturnsOnlyBuildID(t *testing.T) {
	rec := httptest.NewRecorder()
	(&App{}).handleBuildID(rec, httptest.NewRequest(http.MethodGet, "/api/build-id", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["build_id"] != buildID || len(body) != 1 {
		t.Fatalf("unexpected build ID response: %#v", body)
	}
}

func TestConnectionCloseRequiresExplicitOperation(t *testing.T) {
	app := &App{}
	cases := []struct {
		name string
		body string
	}{
		{name: "empty id does not close all", body: `{}`},
		{name: "close all cannot also select an id", body: `{"id":"conn-1","close_all":true}`},
		{name: "malformed json is rejected", body: `{`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/connections/close", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			app.handleConnectionClose(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
		})
	}
}
