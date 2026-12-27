package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
)

func TestAssetSearchFiltersBeforePagination(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service{db: db, logins: testSessions(t, db)}
	for i := range 55 {
		name, mime := "Banner.png", "image/png"
		if i == 0 {
			name, mime = "Banner.mp4", "video/mp4"
		}
		if err = s.saveAsset(t.Context(), fmt.Sprintf("%064x", i), mime, name, []byte("asset"), 0); err != nil {
			t.Fatal(err)
		}
	}
	handler := s.routes()
	admin := testAdmin(t, handler)
	var page struct {
		Assets []libraryAsset `json:"assets"`
		Next   string         `json:"next"`
	}
	read := func(query string) {
		t.Helper()
		body := testRequest(t, handler, http.MethodGet, "/api/v1/assets?"+query, admin, "", nil, 200)
		if err := json.Unmarshal(body, &page); err != nil {
			t.Fatal(err)
		}
	}
	read("q=banner&type=video")
	if len(page.Assets) != 1 || page.Assets[0].Name != "Banner.mp4" || page.Next != "" {
		t.Fatalf("video outside the first unfiltered page was not found: %+v", page)
	}
	read("q=BANNER&type=image")
	if len(page.Assets) != 50 || page.Next == "" {
		t.Fatalf("unexpected first filtered page: %d items, cursor %q", len(page.Assets), page.Next)
	}
	read("q=BANNER&type=image&before=" + page.Next)
	if len(page.Assets) != 4 || page.Next != "" {
		t.Fatalf("unexpected second filtered page: %d items, cursor %q", len(page.Assets), page.Next)
	}
}

func TestRemoveAssetPreservesPublishedMediaAndCanBeRestored(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "library.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service{db: db, logins: testSessions(t, db)}
	handler := s.routes()
	admin := testAdmin(t, handler)
	device, token := pairTestDevice(t, handler, admin, "Screen")
	digest := fmt.Sprintf("%064x", 1)
	body := []byte("image")
	if err = s.saveAsset(t.Context(), digest, "image/png", "", body, 0); err != nil {
		t.Fatal(err)
	}
	testPublish(t, handler, admin, device, []playlistItem{{Digest: digest, Duration: 5}})
	testRequest(t, handler, http.MethodDelete, "/api/v1/assets/"+digest, nil, token, nil, 401)
	testRequest(t, handler, http.MethodDelete, "/api/v1/assets/"+digest, admin, "", nil, 204)
	var page struct {
		Assets []libraryAsset `json:"assets"`
	}
	read := func() {
		t.Helper()
		response := testRequest(t, handler, http.MethodGet, "/api/v1/assets", admin, "", nil, 200)
		if err := json.Unmarshal(response, &page); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if len(page.Assets) != 0 {
		t.Fatal("removed asset still appears in library")
	}
	response := testRequest(t, handler, http.MethodGet, "/api/v1/device/assets/"+digest, nil, token, nil, 200)
	if string(response) != string(body) {
		t.Fatal("published asset changed after removal")
	}
	if err = s.saveAsset(t.Context(), digest, "image/png", "大厅公告.png", body, 0); err != nil {
		t.Fatal(err)
	}
	read()
	if len(page.Assets) != 1 || page.Assets[0].Name != "大厅公告.png" {
		t.Fatalf("unarchived asset did not recover its upload name: %+v", page)
	}
}
