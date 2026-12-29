package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func (s service) saveAsset(ctx context.Context, digest, mime, name string, body []byte, size int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = writeAsset(ctx, tx, digest, mime, name, body, size); err != nil {
		return err
	}
	return tx.Commit()
}

func testRequest(t *testing.T, h http.Handler, method, path string, cookie *http.Cookie, token string, input any, want int) []byte {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %s status %d: %s", method, path, w.Code, w.Body)
	}
	return w.Body.Bytes()
}

func testSessions(t *testing.T, db *sql.DB) *loginSessions {
	t.Helper()
	if err := bootstrapUsers(t.Context(), db, "operator", "test-password"); err != nil {
		t.Fatal(err)
	}
	return newLoginSessions()
}

func testAdmin(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	r := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"username":"operator","password":"test-password"}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	cookies := w.Result().Cookies()
	if w.Code != 200 || len(cookies) != 1 {
		t.Fatalf("test login failed: %d", w.Code)
	}
	return cookies[0]
}

func pairTestDevice(t *testing.T, h http.Handler, admin *http.Cookie, name string) (int64, string) {
	t.Helper()
	var created struct {
		ID   int64
		Code string
	}
	if err := json.Unmarshal(testRequest(t, h, "POST", "/api/v1/devices/pairing", admin, "", map[string]string{"name": name}, 201), &created); err != nil {
		t.Fatal(err)
	}
	var paired struct{ Token string }
	redeem := map[string]string{"code": created.Code, "platform": "browser"}
	if err := json.Unmarshal(testRequest(t, h, "POST", "/api/v1/device/pair", nil, "", redeem, 200), &paired); err != nil {
		t.Fatal(err)
	}
	testRequest(t, h, "POST", "/api/v1/device/pair", nil, "", redeem, 401)
	return created.ID, paired.Token
}

func testPublish(t *testing.T, h http.Handler, admin *http.Cookie, device int64, items []playlistItem) int64 {
	t.Helper()
	var draft draftSummary
	if err := json.Unmarshal(testRequest(t, h, "POST", "/api/v1/programs", admin, "", draftInput{Name: "Test program", Loop: true, Items: items}, 201), &draft); err != nil {
		t.Fatal(err)
	}
	var result struct{ Revision int64 }
	if err := json.Unmarshal(testRequest(t, h, "POST", fmt.Sprintf("/api/v1/programs/%d/publish", draft.ID), admin, "",
		map[string]any{"version": draft.Version, "device_id": device, "valid_until": time.Now().Add(time.Hour)}, 201), &result); err != nil {
		t.Fatal(err)
	}
	return result.Revision
}

func TestPublishPersistsAndServesAuthorizedRanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.sqlite")
	db, err := openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	const admin = "local-test-admin"
	logins := testSessions(t, db)
	handler := service{db: db, mediaDir: filepath.Dir(path), logins: logins}.routes()
	cookie := testAdmin(t, handler)
	deviceID, device := pairTestDevice(t, handler, cookie, "Test Screen")
	request := func(method, path, token string, body []byte, headers map[string]string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		if token == admin {
			r.AddCookie(cookie)
		} else {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d (%s)", method, path, w.Code, want, w.Body)
		}
		return w
	}
	image := []byte{0xff, 0xd8, 0xff, 0xe0, 0, 0, 0, 0}
	displayURL := fmt.Sprintf("/api/v1/devices/%d/display", deviceID)
	initial := request("GET", "/api/v1/device/manifest", device, nil, nil, 204)
	if initial.Header().Get("X-Display-Rotation") != "0" {
		t.Fatal("new device did not default to 0°")
	}
	request("PUT", displayURL, device, []byte(`{"rotation":90}`), nil, 401)
	request("PUT", displayURL, admin, []byte(`{"rotation":45}`), nil, 400)
	request("PUT", displayURL, admin, []byte(`{}`), nil, 400)
	request("PUT", displayURL, admin, []byte(`{"rotation":90}`), nil, 204)
	idle := request("GET", "/api/v1/device/manifest", device, nil, nil, 204)
	if idle.Header().Get("X-Display-Rotation") != "90" {
		t.Fatal("unpublished device did not receive rotation")
	}
	request("POST", "/api/v1/device/status", device, []byte(`{"revision":0,"state":"idle","details":{"width":1920,"height":1080}}`), nil, 204)
	list := request("GET", "/api/v1/devices", admin, nil, nil, 200)
	var devices []struct {
		Width  int `json:"effective_width"`
		Height int `json:"effective_height"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &devices); err != nil ||
		len(devices) != 1 || devices[0].Width != 1080 || devices[0].Height != 1920 {
		t.Fatalf("unexpected effective resolution: %s", list.Body)
	}
	request("POST", "/api/v1/assets", device, image, nil, 401)
	upload := request("POST", "/api/v1/assets", admin, image, nil, 201)
	var asset map[string]string
	if err := json.Unmarshal(upload.Body.Bytes(), &asset); err != nil {
		t.Fatal(err)
	}
	url := "/api/v1/device/assets/" + asset["digest"]
	request("GET", url, device, nil, nil, 404)
	testPublish(t, handler, cookie, deviceID, []playlistItem{{Digest: asset["digest"], Duration: 5}})
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = openDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	handler = service{db: db, mediaDir: filepath.Dir(path), logins: logins}.routes()
	manifest := request("GET", "/api/v1/device/manifest", device, nil, nil, 200)
	if !bytes.Contains(manifest.Body.Bytes(), []byte(asset["digest"])) {
		t.Fatal("manifest lacks asset")
	}
	if manifest.Header().Get("X-Display-Rotation") != "90" {
		t.Fatal("rotation was not persisted")
	}
	request("PUT", displayURL, admin, []byte(`{"rotation":180}`), nil, 204)
	unchanged := request("GET", "/api/v1/device/manifest", device, nil, map[string]string{"If-None-Match": manifest.Header().Get("ETag")}, 304)
	if unchanged.Header().Get("X-Display-Rotation") != "180" {
		t.Fatal("rotation update was not returned with unchanged manifest")
	}
	partial := request("GET", url, device, nil, map[string]string{"Range": "bytes=0-2"}, 206)
	if !bytes.Equal(partial.Body.Bytes(), image[:3]) {
		t.Fatal("invalid range body")
	}
	request("GET", "/api/v1/assets", device, nil, nil, 401)
	request("GET", "/api/v1/assets?before=-1", admin, nil, nil, 400)
	request("POST", "/api/v1/assets", admin, image, map[string]string{"X-Signage-Filename": "%E6%B5%8B%E8%AF%95.jpg"}, 201)
	request("POST", "/api/v1/assets", admin, image, map[string]string{"X-Signage-Filename": "duplicate.jpg"}, 201)
	library := request("GET", "/api/v1/assets", admin, nil, nil, 200)
	var page struct{ Assets []libraryAsset }
	if err := json.Unmarshal(library.Body.Bytes(), &page); err != nil || len(page.Assets) != 1 ||
		page.Assets[0].Name != "测试.jpg" || page.Assets[0].Digest != asset["digest"] {
		t.Fatalf("unexpected library: %s", library.Body)
	}
	request("GET", "/api/v1/devices/status", device, nil, nil, 401)
	request("POST", "/api/v1/device/status", admin, []byte(`{"revision":1,"state":"displaying"}`), nil, 401)
	request("POST", "/api/v1/device/status", device, []byte(`{"revision":2,"state":"displaying"}`), nil, 400)
	request("POST", "/api/v1/device/status", device, []byte(`{"revision":1,"state":"displaying"}`), nil, 204)
	report := request("GET", "/api/v1/devices/status?device_id=1", admin, nil, nil, 200)
	var playback struct {
		Revision int64
		State    string
		Fresh    bool
	}
	if err := json.Unmarshal(report.Body.Bytes(), &playback); err != nil {
		t.Fatal(err)
	}
	if playback.Revision != 1 || playback.State != "displaying" || !playback.Fresh {
		t.Fatalf("unexpected playback status: %+v", playback)
	}
	request("POST", "/api/v1/device/status", device, []byte(`{"revision":1,"state":"displaying","details":{"model":"test handset","verified_revision":1,"download_revision":1,"download_bytes":8,"total_bytes":8}}`), nil, 204)
	report = request("GET", "/api/v1/devices/status?device_id=1", admin, nil, nil, 200)
	if !bytes.Contains(report.Body.Bytes(), []byte("test handset")) {
		t.Fatal("terminal details missing")
	}
	batch := []byte(`[{"id":"00000000-0000-0000-0000-000000000001","instance":"00000000-0000-0000-0000-000000000003","revision":1,"kind":"started","occurred_at":1700000000000,"reason":""},{"id":"00000000-0000-0000-0000-000000000002","instance":"00000000-0000-0000-0000-000000000003","revision":1,"kind":"interrupted","occurred_at":1700000005000,"reason":"player_closed"}]`)
	request("GET", "/api/v1/devices/events", device, nil, nil, 401)
	request("POST", "/api/v1/device/events", admin, batch, nil, 401)
	for attempt := 0; attempt < 2; attempt++ {
		response := request("POST", "/api/v1/device/events", device, batch, nil, 200)
		var ack map[string][]string
		if err := json.Unmarshal(response.Body.Bytes(), &ack); err != nil || len(ack["accepted"]) != 2 {
			t.Fatalf("event batch not acknowledged: %s", response.Body)
		}
	}
	results := request("GET", "/api/v1/devices/events?device_id=1", admin, nil, nil, 200)
	var history []playbackEvent
	if err := json.Unmarshal(results.Body.Bytes(), &history); err != nil || len(history) != 2 || history[0].OccurredAt != 1700000005000 {
		t.Fatalf("invalid playback history: %s", results.Body)
	}
	video := []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0, 'm', 'p', '4', '2', 'i', 's', 'o', 'm'}
	clip := request("POST", "/api/v1/assets", admin, video, nil, 201)
	if err := json.Unmarshal(clip.Body.Bytes(), &asset); err != nil {
		t.Fatal(err)
	}
	videoDigest := asset["digest"]
	testRequest(t, handler, "POST", "/api/v1/programs", cookie, "", draftInput{Name: "Invalid video duration", Items: []playlistItem{{Digest: videoDigest, Duration: 5}}}, 400)
	testRequest(t, handler, "DELETE", fmt.Sprintf("/api/v1/programs/1/targets/%d", deviceID), cookie, "", nil, 204)
	testPublish(t, handler, cookie, deviceID, []playlistItem{{Digest: videoDigest}, {Digest: page.Assets[0].Digest, Duration: 8}, {Digest: videoDigest}})
	mixed := request("GET", "/api/v1/device/manifest", device, nil, nil, 200)
	var plan struct {
		Schema int `json:"schema_version"`
		Loop   bool
		Items  []manifestItem
	}
	if err := json.Unmarshal(mixed.Body.Bytes(), &plan); err != nil || plan.Schema != 2 || !plan.Loop || len(plan.Items) != 3 ||
		plan.Items[0].SHA256 != videoDigest || plan.Items[1].Duration != 8 || plan.Items[2].SHA256 != videoDigest {
		t.Fatalf("unexpected mixed manifest: %s", mixed.Body)
	}
	for _, item := range plan.Items {
		request("GET", item.URL, device, nil, map[string]string{"Range": "bytes=0-1"}, 206)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestStreamOneGiBVideo(t *testing.T) {
	dir := t.TempDir()
	db, err := openDB(filepath.Join(dir, "video.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const admin = "test-admin"
	handler := service{db: db, mediaDir: dir, logins: testSessions(t, db)}.routes()
	cookie := testAdmin(t, handler)
	deviceID, device := pairTestDevice(t, handler, cookie, "Video Screen")
	// Test the storage and download limit, using a container header and generated padding.
	header := []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0, 0, 0, 0, 'm', 'p', '4', '2', 'i', 's', 'o', 'm'}
	request := func(method, path, token string, body io.Reader, length int64, byteRange string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, body)
		if length >= 0 {
			r.ContentLength = length
		}
		if token == admin {
			r.AddCookie(cookie)
		} else {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if byteRange != "" {
			r.Header.Set("Range", byteRange)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d (%s)", method, path, w.Code, want, w.Body)
		}
		return w
	}
	request("POST", "/api/v1/assets", "test-admin", bytes.NewReader(header), maxVideoBytes+1, "", 413)
	reader := io.MultiReader(bytes.NewReader(header), io.LimitReader(zeroReader{}, maxVideoBytes-int64(len(header))))
	response := request("POST", "/api/v1/assets", "test-admin", reader, maxVideoBytes, "", 201)
	var asset map[string]string
	if err := json.Unmarshal(response.Body.Bytes(), &asset); err != nil {
		t.Fatal(err)
	}
	digest := asset["digest"]
	var blobSize, fileSize int64
	if err := db.QueryRow("SELECT length(body),size FROM assets JOIN asset_files USING(digest) WHERE digest=?", digest).Scan(&blobSize, &fileSize); err != nil {
		t.Fatal(err)
	}
	if blobSize != 0 || fileSize != maxVideoBytes {
		t.Fatalf("blob=%d file=%d", blobSize, fileSize)
	}
	testPublish(t, handler, cookie, deviceID, []playlistItem{{Digest: digest}})
	manifest := request("GET", "/api/v1/device/manifest", device, nil, -1, "", 200)
	var plan struct{ Items []manifestItem }
	if err := json.Unmarshal(manifest.Body.Bytes(), &plan); err != nil || len(plan.Items) != 1 || plan.Items[0].Bytes != maxVideoBytes {
		t.Fatalf("incorrect manifest: %s", manifest.Body)
	}
	part := request("GET", "/api/v1/device/assets/"+digest, device, nil, -1, "bytes=0-23", 206)
	if !bytes.Equal(part.Body.Bytes(), header) {
		t.Fatal("invalid video range data")
	}
}
