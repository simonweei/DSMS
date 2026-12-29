package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSameAdministratorCanResumeStoppedDevice(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "stop.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service{db: db, logins: testSessions(t, db)}
	h := s.routes()
	admin := testAdmin(t, h)
	testRequest(t, h, "POST", "/api/v1/users", admin, "", map[string]string{
		"username": "publisher", "password": "test-publisher", "role": "publisher",
	}, 201)
	login := httptest.NewRecorder()
	h.ServeHTTP(login, httptest.NewRequest("POST", "/api/v1/auth/login",
		strings.NewReader(`{"username":"publisher","password":"test-publisher"}`)))
	if login.Code != 200 {
		t.Fatalf("publisher login: %d", login.Code)
	}
	publisher := login.Result().Cookies()[0]
	deviceID, device := pairTestDevice(t, h, admin, "Lobby")
	otherID, other := pairTestDevice(t, h, admin, "Dining room")
	digest := strings.Repeat("a", 64)
	if err = s.saveAsset(t.Context(), digest, "image/png", "slide.png", []byte("image"), 0); err != nil {
		t.Fatal(err)
	}
	items := []playlistItem{{Digest: digest, Duration: 5}}
	revision := testPublish(t, h, admin, deviceID, items)
	testPublish(t, h, admin, otherID, items)
	path := fmt.Sprintf("/api/v1/devices/%d", deviceID)
	asset := "/api/v1/device/assets/" + digest
	manifest := "/api/v1/device/manifest"
	testRequest(t, h, "POST", path+"/stop", nil, device, nil, 401)
	first := testRequest(t, h, "POST", path+"/stop", admin, "", nil, 200)
	if repeated := testRequest(t, h, "POST", path+"/stop", admin, "", nil, 200); !bytes.Equal(first, repeated) {
		t.Fatal("duplicate stop changed the command")
	}
	var stop struct {
		ID int64 `json:"stop_id"`
	}
	if err = json.Unmarshal(first, &stop); err != nil || stop.ID == 0 {
		t.Fatalf("invalid stop command: %s", first)
	}
	req := httptest.NewRequest("GET", manifest, nil)
	req.Header.Set("Authorization", "Bearer "+device)
	req.Header.Set("If-None-Match", fmt.Sprintf("\"%d\"", revision))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"stopped":true`) ||
		!strings.Contains(w.Body.String(), fmt.Sprintf(`"revision_floor":%d`, revision)) {
		t.Fatalf("expected stop even with matching ETag: %d %s", w.Code, w.Body.String())
	}
	testRequest(t, h, "GET", asset, nil, device, nil, 404)
	testRequest(t, h, "GET", asset, nil, other, nil, 200)
	status := fmt.Sprintf("/api/v1/devices/status?device_id=%d", deviceID)
	testRequest(t, h, "POST", "/api/v1/device/status", nil, device, map[string]any{"state": "idle"}, 204)
	body := testRequest(t, h, "GET", status, admin, "", nil, 200)
	if !bytes.Contains(body, []byte(`"stop_confirmed":false`)) {
		t.Fatal("ordinary idle state incorrectly confirmed a stop")
	}
	testRequest(t, h, "POST", "/api/v1/device/status", nil, device, map[string]any{
		"state": "idle", "details": deviceDetails{StopID: stop.ID},
	}, 204)
	testRequest(t, h, "POST", "/api/v1/device/status", nil, device, map[string]any{"state": "idle"}, 204)
	body = testRequest(t, h, "GET", status, admin, "", nil, 200)
	if !bytes.Contains(body, []byte(`"stop_confirmed":true`)) {
		t.Fatal("matching stop report did not confirm the fallback")
	}
	until := time.Now().Add(time.Hour)
	testRequest(t, h, "POST", "/api/v1/programs/1/publish", publisher, "", map[string]any{
		"version": 1, "device_ids": []int64{deviceID}, "valid_until": until,
	}, 409)
	recovery := map[string]any{"stop_id": stop.ID, "program_id": 1, "version": 1, "valid_until": until}
	testRequest(t, h, "GET", "/api/v1/operations", publisher, "", nil, 403)
	testRequest(t, h, "POST", path+"/resume", publisher, "", recovery, 403)
	testRequest(t, h, "PUT", "/api/v1/programs/1", admin, "",
		draftInput{Name: "Updated lobby", Version: 1, Items: items}, 200)
	testRequest(t, h, "POST", path+"/resume", admin, "", recovery, 409)
	testRequest(t, h, "GET", asset, nil, device, nil, 404)
	recovery["version"] = 2
	body = testRequest(t, h, "POST", path+"/resume", admin, "", recovery, 201)
	var resumed struct{ Revision int64 }
	if err = json.Unmarshal(body, &resumed); err != nil || resumed.Revision <= revision {
		t.Fatalf("recovery must issue a higher revision: %s", body)
	}
	testRequest(t, h, "GET", asset, nil, device, nil, 200)
	testRequest(t, h, "POST", path+"/resume", admin, "", recovery, 409)
	testRequest(t, h, "POST", path+"/stop", admin, "", nil, 200)
	testRequest(t, h, "POST", path+"/resume", admin, "", recovery, 409)
}
