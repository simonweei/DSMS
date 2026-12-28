package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLibraryThumbnailPermissionsAndCache(t *testing.T) {
	dir := t.TempDir()
	db, err := openDB(filepath.Join(dir, "test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service{db: db, mediaDir: dir, logins: testSessions(t, db)}
	h := s.routes()
	admin := testAdmin(t, h)
	_, token := pairTestDevice(t, h, admin, "Screen")
	testRequest(t, h, "POST", "/api/v1/users", admin, "", map[string]string{
		"username": "editor", "password": "test-editor", "role": "editor",
	}, 201)
	login := httptest.NewRecorder()
	h.ServeHTTP(login, httptest.NewRequest("POST", "/api/v1/auth/login",
		strings.NewReader(`{"username":"editor","password":"test-editor"}`)))
	if login.Code != 200 {
		t.Fatalf("editor login failed: %d", login.Code)
	}
	editor := login.Result().Cookies()[0]
	digest := strings.Repeat("a", 64)
	asset := "/api/v1/assets/" + digest
	url := asset + "/thumbnail"
	testRequest(t, h, "GET", url, nil, "", nil, 401)
	testRequest(t, h, "GET", url, editor, "", nil, 404)
	testRequest(t, h, "GET", "/api/v1/assets/not-a-digest/thumbnail", editor, "", nil, 404)

	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 960, 540))); err != nil {
		t.Fatal(err)
	}
	if err := s.saveAsset(t.Context(), digest, "image/png", "banner.png", data.Bytes(), 0); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", url, nil)
	req.AddCookie(editor)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("thumbnail response: %d %v", w.Code, w.Header())
	}
	thumb, err := jpeg.Decode(bytes.NewReader(w.Body.Bytes()))
	if err != nil || thumb.Bounds().Size() != image.Pt(480, 270) {
		t.Fatalf("unexpected thumbnail: %v", err)
	}
	if r, g, b, _ := thumb.At(0, 0).RGBA(); min(r, g, b) < 65000 {
		t.Fatal("transparent PNG was not composited on white")
	}
	testRequest(t, h, "GET", url, nil, token, nil, 401)
	testRequest(t, h, "GET", "/api/v1/device/assets/"+digest, editor, "", nil, 401)
	testRequest(t, h, "GET", "/api/v1/devices/preview/"+digest, editor, "", nil, 403)
	testRequest(t, h, "DELETE", asset, admin, "", nil, 204)
	testRequest(t, h, "GET", url, editor, "", nil, 404)
	if err := s.saveAsset(t.Context(), digest, "image/png", "restored.png", data.Bytes(), 0); err != nil {
		t.Fatal(err)
	}
	if restored := testRequest(t, h, "GET", url, admin, "", nil, 200); !bytes.Equal(restored, w.Body.Bytes()) {
		t.Fatal("thumbnail changed on restore")
	}

	// A video must serve only its cached cover, even when a client sends a Range request.
	video := strings.Repeat("b", 64)
	if err := s.saveAsset(t.Context(), video, "video/mp4", "clip.mp4", []byte{}, 42); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".covers", video+".jpg"), w.Body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest("GET", "/api/v1/assets/"+video+"/thumbnail", nil)
	req.Header.Set("Range", "bytes=0-15")
	req.AddCookie(editor)
	part := httptest.NewRecorder()
	h.ServeHTTP(part, req)
	if part.Code != 206 || !bytes.Equal(part.Body.Bytes(), w.Body.Bytes()[:16]) {
		t.Fatalf("wrong video cover range: %d", part.Code)
	}
	testRequest(t, h, "DELETE", "/api/v1/assets/"+video, admin, "", nil, 204)
	testRequest(t, h, "GET", "/api/v1/assets/"+video+"/thumbnail", admin, "", nil, 404)
}

func TestImageCoverLimits(t *testing.T) {
	dir := t.TempDir()
	cover := filepath.Join(dir, "test.jpg")
	var data bytes.Buffer
	if err := jpeg.Encode(&data, image.NewGray(image.Rect(0, 0, 360, 640)), nil); err != nil {
		t.Fatal(err)
	}
	if err := generateImageCover(dir, cover, data.Bytes()); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(cover)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width != 180 || cfg.Height != 320 {
		t.Fatalf("unexpected portrait cover: %+v %v", cfg, err)
	}
	if err := generateImageCover(dir, cover, []byte("broken image")); err == nil {
		t.Fatal("corrupt image accepted")
	}
	data.Reset()
	if err := png.Encode(&data, image.NewGray(image.Rect(0, 0, 40000, 1))); err != nil {
		t.Fatal(err)
	}
	if err := generateImageCover(dir, cover, data.Bytes()); err == nil {
		t.Fatal("oversized image accepted")
	}
}
