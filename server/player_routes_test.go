package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestPlayerListenerServesOnlyDeviceRoutes(t *testing.T) {
	dir := t.TempDir()
	db, err := openDB(filepath.Join(dir, "test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	playerDir := filepath.Join(dir, "player")
	if err := os.Mkdir(playerDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(playerDir, "index.html"), []byte("player shell"), 0600); err != nil {
		t.Fatal(err)
	}
	s := service{db: db, logins: testSessions(t, db)}
	management := s.routes()
	player := s.playerRoutes(playerDir)
	admin := testAdmin(t, management)
	for _, path := range []string{"/admin", "/admin/", "/admin/?view=player", "/admin/assets/admin.js",
		"/api/v1/auth/session", "/api/v1/users", "/api/v1/programs", "/api/v1/devices", "/api/v1/assets", "/api/v1/operations"} {
		testRequest(t, player, "GET", path, admin, "", nil, http.StatusNotFound)
	}
	testRequest(t, player, "POST", "/api/v1/auth/login", nil, "", nil, http.StatusNotFound)
	testRequest(t, player, "POST", "/api/v1/devices/pairing", admin, "", nil, http.StatusNotFound)
	if body := testRequest(t, player, "GET", "/player/", nil, "", nil, 200); string(body) != "player shell" {
		t.Fatalf("unexpected player shell: %s", body)
	}
	testRequest(t, player, "GET", "/api/v1/device/manifest", nil, "", nil, 401)
	_, token := pairTestDevice(t, management, admin, "Screen")
	testRequest(t, player, "GET", "/api/v1/device/manifest", nil, token, nil, 204)
	testRequest(t, player, "POST", "/api/v1/device/status", nil, token, map[string]string{"state": "idle"}, 204)
}
