package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const fleetSchema = `
CREATE TABLE IF NOT EXISTS fleet_devices (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 name TEXT NOT NULL,
 pair_hash BLOB UNIQUE,
 pair_expires INTEGER NOT NULL,
 token_hash BLOB UNIQUE,
 platform TEXT NOT NULL DEFAULT '',
 revoked INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS device_display (
 device_id INTEGER PRIMARY KEY REFERENCES fleet_devices(id),
 rotation INTEGER NOT NULL CHECK(rotation IN (0,90,180,270))
);
CREATE TABLE IF NOT EXISTS device_releases (
 revision INTEGER PRIMARY KEY REFERENCES releases(revision),
 device_id INTEGER NOT NULL REFERENCES fleet_devices(id)
);
CREATE INDEX IF NOT EXISTS device_releases_by_device ON device_releases(device_id,revision);
CREATE TABLE IF NOT EXISTS fleet_status (
 device_id INTEGER PRIMARY KEY REFERENCES fleet_devices(id),
 revision INTEGER NOT NULL,
 state TEXT NOT NULL,
 received_at INTEGER NOT NULL,
 details TEXT
);
CREATE TABLE IF NOT EXISTS fleet_last_frame (
 device_id INTEGER PRIMARY KEY REFERENCES fleet_devices(id),
 revision INTEGER NOT NULL REFERENCES releases(revision),
 digest TEXT NOT NULL REFERENCES assets(digest),
 started_at INTEGER NOT NULL
);
INSERT OR IGNORE INTO fleet_last_frame(device_id,revision,digest,started_at)
SELECT s.device_id,s.revision,i.digest,json_extract(s.details,'$.first_frame_at')
FROM fleet_status s JOIN device_releases d ON d.device_id=s.device_id AND d.revision=s.revision
JOIN release_items i ON i.revision=s.revision
WHERE s.state='displaying' AND CASE WHEN json_valid(s.details) THEN
 json_extract(s.details,'$.playing_digest')=i.digest AND
 json_type(s.details,'$.first_frame_at')='integer' AND json_extract(s.details,'$.first_frame_at')>0
 ELSE 0 END;
CREATE TABLE IF NOT EXISTS fleet_events (
 seq INTEGER PRIMARY KEY,
 device_id INTEGER NOT NULL REFERENCES fleet_devices(id),
 event_id TEXT NOT NULL,
 instance_id TEXT NOT NULL,
 revision INTEGER NOT NULL REFERENCES releases(revision),
 kind TEXT NOT NULL,
 occurred_at INTEGER NOT NULL,
 reason TEXT NOT NULL,
 received_at INTEGER NOT NULL,
 UNIQUE(device_id,event_id)
);
CREATE INDEX IF NOT EXISTS fleet_events_by_device ON fleet_events(device_id,seq);
`

func secret(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func secretHash(value string) []byte {
	hashed := sha256.Sum256([]byte(value))
	return hashed[:]
}

func (s service) deviceIdentity(r *http.Request) (int64, bool) {
	value, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(value) != 64 {
		return 0, false
	}
	var id int64
	err := s.db.QueryRowContext(r.Context(), "SELECT id FROM fleet_devices WHERE token_hash=? AND revoked=0", secretHash(value)).Scan(&id)
	return id, err == nil
}

func (s service) listDevices(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, readDevices) {
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
 SELECT d.id,d.name,d.platform,
 CASE WHEN d.revoked=1 THEN 'revoked' WHEN d.token_hash IS NOT NULL THEN 'paired'
 WHEN d.pair_expires>? THEN 'pending' ELSE 'expired' END,
 `+currentTargetSQL+`,
 COALESCE(st.received_at,0), COALESCE(t.program_id,0), COALESCE(p.name,''),
 COALESCE(v.rotation,0),COALESCE(ds.id,0),ds.confirmed_at IS NOT NULL,
 COALESCE(json_extract(NULLIF(st.details,''),'$.width'),0),
 COALESCE(json_extract(NULLIF(st.details,''),'$.height'),0)
 FROM fleet_devices d LEFT JOIN fleet_status st ON st.device_id=d.id
 LEFT JOIN device_display v ON v.device_id=d.id
 LEFT JOIN device_stops ds ON ds.device_id=d.id AND ds.resumed_at IS NULL
 LEFT JOIN program_targets t ON t.device_id=d.id LEFT JOIN program_drafts p ON p.id=t.program_id
 ORDER BY d.id DESC LIMIT 500`, time.Now().Unix())
	if err != nil {
		http.Error(w, "device list unavailable", 503)
		return
	}
	defer rows.Close()
	type device struct {
		ID            int64  `json:"id"`
		Name          string `json:"name"`
		Platform      string `json:"platform"`
		State         string `json:"state"`
		Target        int64  `json:"target_revision"`
		Seen          int64  `json:"last_seen"`
		ProgramID     int64  `json:"program_id"`
		ProgramName   string `json:"program_name"`
		Rotation      int    `json:"rotation"`
		StopID        int64  `json:"stop_id,omitempty"`
		StopConfirmed bool   `json:"stop_confirmed,omitempty"`
		Width         int    `json:"effective_width"`
		Height        int    `json:"effective_height"`
	}
	items := make([]device, 0)
	for rows.Next() {
		var item device
		if rows.Scan(&item.ID, &item.Name, &item.Platform, &item.State, &item.Target, &item.Seen,
			&item.ProgramID, &item.ProgramName, &item.Rotation, &item.StopID, &item.StopConfirmed, &item.Width, &item.Height) != nil {
			http.Error(w, "device list unavailable", 503)
			return
		}
		if item.Rotation == 90 || item.Rotation == 270 {
			item.Width, item.Height = item.Height, item.Width
		}
		items = append(items, item)
	}
	if rows.Err() != nil {
		http.Error(w, "device list unavailable", 503)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, items)
}

func (s service) updateDeviceDisplay(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, manageDevices) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid device id", 400)
		return
	}
	var input struct {
		Rotation *int `json:"rotation"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil || input.Rotation == nil {
		http.Error(w, "invalid rotation", 400)
		return
	}
	switch *input.Rotation {
	case 0, 90, 180, 270:
	default:
		http.Error(w, "invalid rotation", 400)
		return
	}
	var saved int
	err = s.db.QueryRowContext(r.Context(), `
		INSERT INTO device_display(device_id,rotation)
		SELECT id,? FROM fleet_devices WHERE id=? AND revoked=0
		ON CONFLICT(device_id) DO UPDATE SET rotation=excluded.rotation RETURNING rotation`,
		*input.Rotation, id).Scan(&saved)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "device not found", 404)
		return
	}
	if err != nil {
		http.Error(w, "device display update failed", 503)
		return
	}
	w.WriteHeader(204)
}

func (s service) createPairing(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, manageDevices) {
		return
	}
	var input struct{ Name string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil {
		http.Error(w, "invalid device name", 400)
		return
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || len(name) > 120 {
		http.Error(w, "invalid device name", 400)
		return
	}
	code := secret(8)
	expires := time.Now().Add(10 * time.Minute)
	var id int64
	if err := s.db.QueryRowContext(r.Context(), `INSERT INTO fleet_devices(name,pair_hash,pair_expires)
 VALUES(?,?,?) RETURNING id`, name, secretHash(code), expires.Unix()).Scan(&id); err != nil {
		http.Error(w, "pairing unavailable", 503)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 201, map[string]any{"id": id, "code": code, "expires_at": expires})
}

func (s service) redeemPairing(w http.ResponseWriter, r *http.Request) {
	var input struct{ Code, Platform string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil ||
		(input.Platform != "android" && input.Platform != "browser") {
		http.Error(w, "invalid pairing request", 400)
		return
	}
	code := strings.ToLower(strings.TrimSpace(input.Code))
	if len(code) != 16 {
		http.Error(w, "invalid pairing code", 400)
		return
	}
	token := secret(32)
	var id int64
	err := s.db.QueryRowContext(r.Context(), `
 UPDATE fleet_devices SET token_hash=?,platform=?,pair_hash=NULL
 WHERE pair_hash=? AND pair_expires>? AND revoked=0 AND token_hash IS NULL RETURNING id`,
		secretHash(token), input.Platform, secretHash(code), time.Now().Unix()).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "invalid or expired pairing code", 401)
		return
	}
	if err != nil {
		http.Error(w, "pairing unavailable", 503)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	respond(w, 200, map[string]any{"device_id": id, "token": token})
}

func (s service) revokeDevice(w http.ResponseWriter, r *http.Request) {
	user, ok := s.authorizedAccount(w, r, manageDevices)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid device id", 400)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "device update failed", 503)
		return
	}
	defer tx.Rollback()
	target := operationTarget{ID: id}
	var revoked bool
	err = tx.QueryRowContext(ctx, "SELECT name,revoked FROM fleet_devices WHERE id=?", id).Scan(&target.Name, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "device not found", 404)
		return
	}
	if err == nil && !revoked {
		_, err = tx.ExecContext(ctx, "UPDATE fleet_devices SET revoked=1,pair_hash=NULL,token_hash=NULL WHERE id=?", id)
		if err == nil {
			err = recordOperation(ctx, tx, user, opRevoke, operationDetails{Targets: []operationTarget{target}})
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		http.Error(w, "device update failed", 503)
		return
	}
	w.WriteHeader(204)
}

func requestedDevice(r *http.Request) (int64, error) {
	value := r.URL.Query().Get("device_id")
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id < 1 {
		return 0, fmt.Errorf("invalid device id")
	}
	return id, nil
}

func knownDeviceRevision(ctx context.Context, tx *sql.Tx, deviceID, revision int64) (bool, error) {
	var known bool
	err := tx.QueryRowContext(ctx, `
 SELECT EXISTS(SELECT 1 FROM device_releases WHERE revision=? AND device_id=?)`, revision, deviceID).Scan(&known)
	return known, err
}
