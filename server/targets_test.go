package main

import (
	"bytes"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExclusiveProgramTargetsAndBatchPublication(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "targets.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service{db: db, logins: testSessions(t, db)}
	h := s.routes()
	admin := testAdmin(t, h)
	deviceA, tokenA := pairTestDevice(t, h, admin, "A")
	deviceB, tokenB := pairTestDevice(t, h, admin, "B")
	digest := strings.Repeat("a", 64)
	if err = s.saveAsset(t.Context(), digest, "image/png", "slide.png", []byte("image"), 0); err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body any, want int) []byte {
		t.Helper()
		return testRequest(t, h, method, "/api/v1"+path, admin, "", body, want)
	}
	targets := func(ids ...int64) map[string]any { return map[string]any{"device_ids": ids} }
	publication := func(ids ...int64) map[string]any {
		return map[string]any{"version": 1, "device_ids": ids, "valid_until": time.Now().Add(time.Hour)}
	}
	for _, name := range []string{"Lobby", "Hall"} {
		call(http.MethodPost, "/programs", draftInput{Name: name, Items: []playlistItem{{Digest: digest, Duration: 5}}}, 201)
	}
	call(http.MethodPost, "/programs/1/targets", targets(deviceB), 204)
	call(http.MethodPost, "/programs/2/targets", targets(deviceA, deviceB), 409)
	list := call(http.MethodGet, "/devices", nil, 200)
	if !bytes.Contains(list, []byte(`"program_name":"Lobby"`)) || !bytes.Contains(list, []byte(`"program_id":0`)) {
		t.Fatal("ownership missing or failed allocation was partially applied")
	}
	call(http.MethodPost, "/programs/1/targets", targets(deviceA), 204)
	call(http.MethodPost, "/programs/1/targets", targets(deviceA), 204)
	call(http.MethodPost, "/programs/2/publish", map[string]any{
		"version": 1, "device_id": deviceA, "valid_until": time.Now().Add(time.Hour),
	}, 409)
	call(http.MethodPost, "/programs/1/publish", publication(deviceA, deviceB), 201)
	readManifest := func(token string) []byte {
		t.Helper()
		return testRequest(t, h, http.MethodGet, "/api/v1/device/manifest", nil, token, nil, 200)
	}
	beforeA, beforeB := readManifest(tokenA), readManifest(tokenB)
	call(http.MethodDelete, fmt.Sprintf("/programs/1/targets/%d", deviceB), nil, 204)
	call(http.MethodPost, "/programs/2/targets", targets(deviceB), 204)
	call(http.MethodPost, "/programs/1/publish", publication(deviceA, deviceB), 409)
	if !bytes.Equal(beforeA, readManifest(tokenA)) || !bytes.Equal(beforeB, readManifest(tokenB)) {
		t.Fatal("reassignment or a failed batch changed current playback")
	}
	call(http.MethodPost, "/programs/2/publish", publication(deviceB), 201)
	if !bytes.Equal(beforeA, readManifest(tokenA)) || bytes.Equal(beforeB, readManifest(tokenB)) {
		t.Fatal("reassigned terminal did not receive its new publication independently")
	}
}
