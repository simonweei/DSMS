package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDraftSaveEditAndRepublish(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "draft.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service{db: db, logins: testSessions(t, db)}
	digest := strings.Repeat("a", 64)
	if err = s.saveAsset(t.Context(), digest, "image/png", "slide.png", []byte("image"), 0); err != nil {
		t.Fatal(err)
	}
	handler := s.routes()
	admin := testAdmin(t, handler)
	deviceID, device := pairTestDevice(t, handler, admin, "A")
	call := func(method, url, token string, input any, want int) []byte {
		t.Helper()
		if token == "admin-test" {
			return testRequest(t, handler, method, url, admin, "", input, want)
		}
		return testRequest(t, handler, method, url, nil, token, input, want)
	}
	path := "/api/v1/programs"
	call("GET", path, device, nil, 401)
	draft := draftInput{Name: "M1 lobby", Loop: true, Items: []playlistItem{{Digest: digest, Duration: 5}}}
	call("POST", path, "admin-test", draft, 201)
	call("GET", "/api/v1/device/manifest", device, nil, 204)
	detail := call("GET", path+"/1", "admin-test", nil, 200)
	if !bytes.Contains(detail, []byte(`"name":"slide.png"`)) {
		t.Fatal("missing draft asset")
	}
	publication := map[string]any{"version": 1, "device_id": deviceID, "valid_until": time.Now().Add(time.Hour)}
	call("POST", path+"/1/publish", "admin-test", publication, 201)
	old := call("GET", "/api/v1/device/manifest", device, nil, 200)
	draft.Version = 1
	draft.Name = "M1 lobby updated"
	draft.Items[0].Duration = 12
	call("PUT", path+"/1", "admin-test", draft, 200)
	after := call("GET", "/api/v1/device/manifest", device, nil, 200)
	if !bytes.Equal(old, after) {
		t.Fatal("editing changed active release")
	}
	call("PUT", path+"/1", "admin-test", draft, 409)
	call("POST", path+"/1/publish", "admin-test", publication, 409)
	publication["version"] = 2
	call("POST", path+"/1/publish", "admin-test", publication, 201)
	latest := call("GET", "/api/v1/device/manifest", device, nil, 200)
	if !bytes.Contains(latest, []byte(`"duration_seconds":12`)) {
		t.Fatal("republication did not include edit")
	}
	items, _, err := s.readPlaylist(t.Context(), 1)
	if err != nil || len(items) != 1 || items[0].Duration != 5 {
		t.Fatal("prior publication was overwritten")
	}
}
