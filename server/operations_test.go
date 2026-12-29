package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"
)

func TestOperationLogRetainsPublicationSnapshot(t *testing.T) {
	db, err := openDB(filepath.Join(t.TempDir(), "operations.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := service{db: db, logins: testSessions(t, db)}
	h := s.routes()
	admin := testAdmin(t, h)
	deviceID, device := pairTestDevice(t, h, admin, "接待屏")
	upload := func(name string) string {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/assets", bytes.NewBufferString("\x89PNG\r\n\x1a\noperation"))
		req.AddCookie(admin)
		req.Header.Set("X-Signage-Filename", url.PathEscape(name))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var asset struct{ Digest string }
		if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &asset) != nil || asset.Digest == "" {
			t.Fatalf("upload failed: %d %s", w.Code, w.Body.String())
		}
		return asset.Digest
	}
	digest := upload("原始公告.png")
	revision := testPublish(t, h, admin, deviceID, []playlistItem{{Digest: digest, Duration: 12}})
	testRequest(t, h, "DELETE", "/api/v1/assets/"+digest, admin, "", nil, 204)
	testRequest(t, h, "DELETE", "/api/v1/assets/"+digest, admin, "", nil, 204)
	if upload("改名公告.png") != digest {
		t.Fatal("same bytes changed digest")
	}
	path := "/api/v1/operations"
	testRequest(t, h, "GET", path, nil, device, nil, 401)
	raw := testRequest(t, h, "GET", path+"?action=publish&q="+url.QueryEscape("原始公告.png"), admin, "", nil, 200)
	var page struct{ Entries []operationEntry }
	if err := json.Unmarshal(raw, &page); err != nil || len(page.Entries) != 1 {
		t.Fatalf("publication missing from audit search: %s", raw)
	}
	entry := page.Entries[0]
	var details operationDetails
	if err := json.Unmarshal(entry.Details, &details); err != nil {
		t.Fatal(err)
	}
	if entry.Actor != "operator" || entry.Action != opPublish || entry.OccurredAt <= 0 ||
		details.Program == nil || details.Program.Version != 1 || details.ValidUntil == "" ||
		len(details.Assets) != 1 || details.Assets[0].Name != "原始公告.png" ||
		details.Assets[0].Digest != digest || details.Assets[0].Duration != 12 ||
		len(details.Targets) != 1 || details.Targets[0] != (operationTarget{ID: deviceID, Name: "接待屏", Revision: revision}) {
		t.Fatalf("incorrect publication snapshot: %s", raw)
	}
	raw = testRequest(t, h, "GET", path+"?action=asset_remove", admin, "", nil, 200)
	if err := json.Unmarshal(raw, &page); err != nil || len(page.Entries) != 1 || !bytes.Contains(raw, []byte("原始公告.png")) {
		t.Fatalf("invalid removal audit: %s", raw)
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_audit BEFORE INSERT ON operation_log
		WHEN NEW.action='publish' BEGIN SELECT RAISE(FAIL, 'test audit failure'); END`); err != nil {
		t.Fatal(err)
	}
	manifest := "/api/v1/device/manifest"
	before := testRequest(t, h, "GET", manifest, nil, device, nil, 200)
	testRequest(t, h, "POST", "/api/v1/programs/1/publish", admin, "", map[string]any{
		"device_id": deviceID, "version": 1, "valid_until": time.Now().Add(time.Hour),
	}, 503)
	if after := testRequest(t, h, "GET", manifest, nil, device, nil, 200); !bytes.Equal(before, after) {
		t.Fatal("a publication with a failed audit write changed the terminal manifest")
	}
}
