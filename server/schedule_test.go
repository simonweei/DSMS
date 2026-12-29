package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDeviceSchedulePublication(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "schedule.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service{db: db, logins: testSessions(t, db)}
	h := s.routes()
	admin := testAdmin(t, h)
	a, tokenA := pairTestDevice(t, h, admin, "A")
	b, tokenB := pairTestDevice(t, h, admin, "B")
	digestA, digestNext, digestB := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	program := func(name, digest string) {
		t.Helper()
		if err := s.saveAsset(t.Context(), digest, "image/png", name+".png", []byte(name), 0); err != nil {
			t.Fatal(err)
		}
		testRequest(t, h, "POST", "/api/v1/programs", admin, "", draftInput{
			Name: name, Loop: true, Items: []playlistItem{{Digest: digest, Duration: 30}},
		}, 201)
	}
	program("Before midnight", digestA)
	program("After midnight", digestNext)
	program("Announcement", digestB)
	now := time.Now().UTC().Truncate(time.Millisecond)
	// Choose a midnight a short time ahead in a fixed local zone so the test
	// has a current slot and a future midnight slot at any wall-clock time.
	midnight := now.Truncate(time.Minute).Add(2 * time.Minute)
	zone := time.FixedZone("Test station", -midnight.Hour()*3600-midnight.Minute()*60)
	midnight = midnight.In(zone)
	before := scheduleSlot{ProgramID: 1, Version: 1, Start: now.Add(-time.Hour), End: midnight}
	after := scheduleSlot{ProgramID: 2, Version: 1, Start: midnight, End: midnight.Add(time.Hour)}
	bNotice := scheduleSlot{ProgramID: 3, Version: 1, Start: now.Add(-time.Minute), End: midnight.Add(-30 * time.Second)}
	pathA := fmt.Sprintf("/api/v1/schedules/%d", a)
	pathB := fmt.Sprintf("/api/v1/schedules/%d", b)
	save := func(path string, revision int64, want int, slots ...scheduleSlot) []byte {
		t.Helper()
		return testRequest(t, h, "PUT", path, admin, "", map[string]any{"revision": revision, "slots": slots}, want)
	}
	overlap := after
	overlap.Start = midnight.Add(-time.Second)
	save(pathA, 0, 409, before, overlap)
	stale := after
	stale.Version++
	save(pathA, 0, 409, before, stale)
	testRequest(t, h, "GET", "/api/v1/device/manifest?schedule=1", nil, tokenA, nil, 204)
	var state scheduleState
	if err := json.Unmarshal(save(pathA, 0, 201, after, before), &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Slots) != 2 || !state.Slots[0].End.Equal(midnight) ||
		state.Slots[0].ProgramID != 1 || state.Revision != state.Slots[1].Revision ||
		state.Until.Sub(state.Now) != 24*time.Hour {
		t.Fatalf("unexpected schedule: %+v", state)
	}
	save(pathB, 0, 201, bNotice)
	save(pathA, 0, 409, before)
	manifest := testRequest(t, h, "GET", "/api/v1/device/manifest?schedule=1", nil, tokenA, nil, 200)
	if !bytes.Contains(manifest, []byte(digestA)) || !bytes.Contains(manifest, []byte(digestNext)) ||
		bytes.Contains(manifest, []byte(digestB)) {
		t.Fatalf("manifest has unexpected assets: %s", manifest)
	}
	testRequest(t, h, "GET", "/api/v1/device/manifest", nil, tokenA, nil, 426)
	testRequest(t, h, "GET", "/api/v1/device/assets/"+digestNext, nil, tokenA, nil, 200)
	testRequest(t, h, "GET", "/api/v1/device/assets/"+digestNext, nil, tokenB, nil, 404)
	testRequest(t, h, "GET", "/api/v1/device/assets/"+digestB, nil, tokenA, nil, 404)
	status := testRequest(t, h, "GET", fmt.Sprintf("/api/v1/devices/status?device_id=%d", a), admin, "", nil, 200)
	if !bytes.Contains(status, []byte(fmt.Sprintf(`"target_revision":%d`, state.Slots[0].Revision))) {
		t.Fatalf("target should name the current slot: %s", status)
	}
	testRequest(t, h, "POST", fmt.Sprintf("/api/v1/devices/%d/stop", a), admin, "", nil, 200)
	testRequest(t, h, "GET", "/api/v1/device/assets/"+digestNext, nil, tokenA, nil, 404)
	testRequest(t, h, "GET", "/api/v1/device/assets/"+digestB, nil, tokenB, nil, 200)
	save(pathA, state.Revision, 409, before)
	testRequest(t, h, "POST", "/api/v1/programs/3/publish", admin, "", map[string]any{
		"version": 1, "device_id": b, "valid_until": now.Add(time.Hour),
	}, 201)
	immediate := testRequest(t, h, "GET", "/api/v1/device/manifest", nil, tokenB, nil, 200)
	if bytes.Contains(immediate, []byte(`"slots"`)) {
		t.Fatalf("direct publication did not replace schedule: %s", immediate)
	}
}
