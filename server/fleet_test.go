package main

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFleetTargetsAndRevocation(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "fleet.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service{db: db, logins: testSessions(t, db)}
	handler := s.routes()
	admin := testAdmin(t, handler)
	call := func(method, url, token string, input any, want int) []byte {
		t.Helper()
		if token == "admin-test" {
			return testRequest(t, handler, method, url, admin, "", input, want)
		}
		return testRequest(t, handler, method, url, nil, token, input, want)
	}
	da, ta := pairTestDevice(t, handler, admin, "A")
	dbID, tb := pairTestDevice(t, handler, admin, "B")
	digA, digB := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if err := s.saveAsset(t.Context(), digA, "image/png", "a", []byte("A"), 0); err != nil {
		t.Fatal(err)
	}
	if err := s.saveAsset(t.Context(), digB, "image/png", "b", []byte("B"), 0); err != nil {
		t.Fatal(err)
	}
	ra := testPublish(t, handler, admin, da, []playlistItem{{Digest: digA, Duration: 10}})
	rb := testPublish(t, handler, admin, dbID, []playlistItem{{Digest: digB, Duration: 10}})
	if !bytes.Contains(call("GET", "/api/v1/device/manifest", ta, nil, 200), []byte(digA)) ||
		!bytes.Contains(call("GET", "/api/v1/device/manifest", tb, nil, 200), []byte(digB)) {
		t.Fatal("wrong assigned manifest")
	}
	call("GET", "/api/v1/device/manifest", "legacy-test", nil, 401)
	testRequest(t, handler, "GET", "/api/v1/assets", nil, "admin-test", nil, 401)
	call("GET", "/api/v1/device/manifest", "admin-test", nil, 401)
	call("GET", "/api/v1/devices/status", "admin-test", nil, 400)
	call("POST", "/api/v1/releases", "admin-test", nil, 404)
	call("POST", "/api/v1/player/session", "admin-test", nil, 404)
	call("GET", "/api/v1/device/assets/"+digB, ta, nil, 404)
	call("GET", "/api/v1/device/assets/"+digA, tb, nil, 404)
	call("POST", "/api/v1/device/status", ta, map[string]any{"revision": rb, "state": "displaying"}, 400)
	call("POST", "/api/v1/device/status", ta, map[string]any{"revision": ra, "state": "displaying"}, 204)
	statusURL := fmt.Sprintf("/api/v1/devices/status?device_id=%d", da)
	previewURL := fmt.Sprintf("/api/v1/devices/preview/%s?device_id=%d&revision=%d", digA, da, ra)
	if bytes.Contains(call("GET", statusURL, "admin-test", nil, 200), []byte(`"playing":`)) {
		t.Fatal("legacy status unexpectedly has a preview")
	}
	report := func(digest string) {
		call("POST", "/api/v1/device/status", ta, map[string]any{"revision": ra, "state": "displaying",
			"details": deviceDetails{PlayingDigest: digest, FirstFrameAt: time.Now().UnixMilli()}}, 204)
	}
	report(digB)
	if bytes.Contains(call("GET", statusURL, "admin-test", nil, 200), []byte(`"playing":`)) {
		t.Fatal("foreign asset appeared in preview")
	}
	report(digA)
	if !bytes.Contains(call("GET", statusURL, "admin-test", nil, 200), []byte(`"playing":`)) ||
		string(call("GET", previewURL, "admin-test", nil, 200)) != "A" {
		t.Fatal("currently playing asset preview missing")
	}
	call("GET", previewURL, ta, nil, 401)
	call("GET", fmt.Sprintf("/api/v1/devices/preview/%s?device_id=%d&revision=%d", digA, dbID, ra), "admin-test", nil, 404)
	for _, state := range []string{"rendering", "failed"} {
		call("POST", "/api/v1/device/status", ta, map[string]any{"revision": ra, "state": state,
			"details": deviceDetails{Failure: "first_frame_timeout"}}, 204)
		status := call("GET", statusURL, "admin-test", nil, 200)
		if !bytes.Contains(status, []byte(`"last_playing":`)) || bytes.Contains(status, []byte(`"playing":`)) {
			t.Fatalf("previous confirmed frame missing or marked as current: %s", status)
		}
	}
	report(digA)
	if _, err := db.Exec("UPDATE fleet_status SET received_at=? WHERE device_id=?", time.Now().Add(-time.Minute).UnixMilli(), da); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(call("GET", statusURL, "admin-test", nil, 200), []byte(`"playing":`)) {
		t.Fatal("stale status appeared as current playback")
	}
	e := playbackEvent{ID: "00000000-0000-0000-0000-000000000023", Instance: "00000000-0000-0000-0000-000000000024",
		Revision: ra, Kind: "started", OccurredAt: time.Now().UnixMilli()}
	call("POST", "/api/v1/device/events", ta, []playbackEvent{e}, 200)
	data := call("POST", "/api/v1/device/events", tb, []playbackEvent{e}, 200)
	if !bytes.Contains(data, []byte(`"rejected":["`+e.ID+`"]`)) {
		t.Fatal("foreign event accepted")
	}
	call("POST", "/api/v1/devices/1/revoke", "admin-test", nil, 204)
	call("GET", "/api/v1/device/manifest", ta, nil, 401)
	call("GET", "/api/v1/device/manifest", tb, nil, 200)
}
