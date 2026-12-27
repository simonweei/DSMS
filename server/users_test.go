package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAccountsAndRoles(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "accounts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler := service{db: db, logins: testSessions(t, db)}.routes()
	admin := testAdmin(t, handler)
	login := func(username, password string, want int) *http.Cookie {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"username": username, "password": password})
		req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(string(body)))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("login status %d want %d", w.Code, want)
		}
		if want != 200 {
			return nil
		}
		return w.Result().Cookies()[0]
	}
	call := func(method, path string, cookie *http.Cookie, input any, want int) []byte {
		t.Helper()
		return testRequest(t, handler, method, path, cookie, "", input, want)
	}
	user := func(name, password, role string) map[string]string {
		return map[string]string{"username": name, "password": password, "role": role}
	}
	call("POST", "/api/v1/users", admin, user("editor", "short", "editor"), 400)
	call("POST", "/api/v1/users", admin, user("editor", "editor-one", "editor"), 201)
	call("POST", "/api/v1/users", admin, user("EDITOR", "editor-one", "editor"), 409)
	call("POST", "/api/v1/users", admin, user("publisher", "publish-one", "publisher"), 201)
	editor := login("editor", "editor-one", 200)
	publisher := login("publisher", "publish-one", 200)
	device, _ := pairTestDevice(t, handler, admin, "Screen")
	digest := strings.Repeat("a", 64)
	if err = (service{db: db}).saveAsset(t.Context(), digest, "image/jpeg", "photo.jpg", []byte("img"), 0); err != nil {
		t.Fatal(err)
	}
	draft := draftInput{Name: "Lobby", Loop: true, Items: []playlistItem{{Digest: digest, Duration: 10}}}
	call("POST", "/api/v1/programs", editor, draft, 201)
	call("GET", "/api/v1/programs/1", publisher, nil, 200)
	call("POST", "/api/v1/programs", publisher, draft, 403)
	call("PUT", "/api/v1/programs/1", publisher, draft, 403)
	call("POST", "/api/v1/assets", publisher, nil, 403)
	call("GET", "/api/v1/users", editor, nil, 403)
	call("POST", "/api/v1/devices/pairing", publisher, map[string]string{"name": "Other"}, 403)
	call("GET", "/api/v1/devices", editor, nil, 403)
	call("GET", "/api/v1/devices", publisher, nil, 200)
	release := map[string]any{"version": 1, "device_id": device, "valid_until": time.Now().Add(time.Hour)}
	call("POST", "/api/v1/programs/1/publish", editor, release, 403)
	call("POST", "/api/v1/programs/1/publish", publisher, release, 201)
	call("POST", "/api/v1/users/1/disable", admin, nil, 409)
	call("POST", "/api/v1/users/2/password", admin, map[string]string{"password": "12345"}, 400)
	call("POST", "/api/v1/users/2/password", admin, map[string]string{"password": "abcdef"}, 204)
	call("GET", "/api/v1/auth/session", editor, nil, 401)
	login("editor", "editor-one", 401)
	editor = login("editor", "abcdef", 200)
	call("GET", "/api/v1/assets", editor, nil, 200)
	call("POST", "/api/v1/users/3/disable", admin, nil, 204)
	call("GET", "/api/v1/auth/session", publisher, nil, 401)
	login("publisher", "publish-one", 401)
	if err = bootstrapUsers(t.Context(), db, "unexpected", "different-password"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM users").Scan(&count); err != nil || count != 3 {
		t.Fatal("bootstrap changed existing accounts")
	}
}
