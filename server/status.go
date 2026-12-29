package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

func (s service) recordStatus(w http.ResponseWriter, r *http.Request) {
	deviceID, ok := s.deviceIdentity(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	var status struct {
		Revision int64          `json:"revision"`
		State    string         `json:"state"`
		Details  *deviceDetails `json:"details"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&status) != nil ||
		!((status.State == "idle" && status.Revision == 0) ||
			((status.State == "rendering" || status.State == "displaying" || status.State == "failed") && status.Revision > 0)) {
		http.Error(w, "invalid device status", 400)
		return
	}
	var details []byte
	if status.Details != nil {
		var err error
		details, err = detailsJSON(status.Details)
		if err != nil {
			http.Error(w, "invalid device details", 400)
			return
		}
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "status storage failed", 503)
		return
	}
	defer tx.Rollback()
	if status.Revision != 0 {
		known, err := knownDeviceRevision(r.Context(), tx, deviceID, status.Revision)
		if err != nil {
			http.Error(w, "status storage failed", 503)
			return
		}
		if !known {
			http.Error(w, "unknown revision", 400)
			return
		}
	}
	_, err = tx.ExecContext(r.Context(), `INSERT INTO fleet_status VALUES (?,?,?,?,?)
	ON CONFLICT(device_id) DO UPDATE SET revision=excluded.revision,state=excluded.state,
	received_at=excluded.received_at,details=excluded.details`,
		deviceID, status.Revision, status.State, time.Now().UnixMilli(), string(details))
	if err == nil && status.State == "idle" && status.Details != nil && status.Details.StopID > 0 {
		_, err = tx.ExecContext(r.Context(), `
			UPDATE device_stops SET confirmed_at=?
			WHERE id=? AND device_id=? AND resumed_at IS NULL AND confirmed_at IS NULL`,
			time.Now().UnixMilli(), status.Details.StopID, deviceID)
	}
	if err == nil && status.State == "displaying" && status.Details != nil &&
		status.Details.PlayingDigest != "" && status.Details.FirstFrameAt > 0 {
		_, err = tx.ExecContext(r.Context(), `
			INSERT INTO fleet_last_frame(device_id,revision,digest,started_at)
			SELECT d.device_id,d.revision,i.digest,? FROM device_releases d
			JOIN release_items i USING(revision)
			WHERE d.device_id=? AND d.revision=? AND i.digest=? LIMIT 1
			ON CONFLICT(device_id) DO UPDATE SET revision=excluded.revision,
				digest=excluded.digest,started_at=excluded.started_at
			WHERE fleet_last_frame.revision<>excluded.revision OR fleet_last_frame.digest<>excluded.digest
				OR fleet_last_frame.started_at<>excluded.started_at`,
			status.Details.FirstFrameAt, deviceID, status.Revision, status.Details.PlayingDigest)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		http.Error(w, "status storage failed", 503)
		return
	}
	w.WriteHeader(204)
}

func (s service) readStatus(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, readDevices) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var target, stopID, stoppedBy int64
	var revision, received, stopConfirmedAt sql.NullInt64
	var state, details sql.NullString
	var frameRevision, startedAt sql.NullInt64
	var digest, name, mime sql.NullString
	deviceID, err := requestedDevice(r)
	if err != nil {
		http.Error(w, "invalid device id", 400)
		return
	}
	err = s.db.QueryRowContext(r.Context(), `
	SELECT `+currentTargetSQL+`,
	COALESCE(ds.id,0),COALESCE(ds.stopped_by,0),ds.confirmed_at,
	s.revision,s.state,s.received_at,s.details,f.revision,f.started_at,f.digest,l.name,a.mime
	FROM fleet_devices d LEFT JOIN fleet_status s ON s.device_id=d.id
	LEFT JOIN device_stops ds ON ds.device_id=d.id AND ds.resumed_at IS NULL
	LEFT JOIN fleet_last_frame f ON f.device_id=d.id AND d.revoked=0
	LEFT JOIN assets a ON a.digest=f.digest LEFT JOIN asset_labels l ON l.digest=f.digest
	WHERE d.id=?`, deviceID).Scan(&target, &stopID, &stoppedBy, &stopConfirmedAt, &revision, &state, &received, &details,
		&frameRevision, &startedAt, &digest, &name, &mime)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "device not found", 404)
		return
	}
	if err != nil {
		http.Error(w, "status unavailable", 503)
		return
	}
	payload := map[string]any{"target_revision": target, "state": "unreported", "fresh": false}
	if received.Valid {
		seen := time.UnixMilli(received.Int64)
		payload["revision"] = revision.Int64
		payload["state"] = state.String
		payload["received_at"] = seen.UTC().Format(time.RFC3339Nano)
		payload["fresh"] = time.Since(seen) < 20*time.Second
	}
	var detail deviceDetails
	if details.Valid && json.Valid([]byte(details.String)) {
		payload["details"] = json.RawMessage(details.String)
		_ = json.Unmarshal([]byte(details.String), &detail)
	}
	if stopID != 0 {
		payload["stop_id"] = stopID
		payload["stopped_by"] = stoppedBy
		payload["stop_confirmed"] = stopConfirmedAt.Valid
	}
	if digest.Valid {
		key := "last_playing"
		if payload["fresh"] == true && state.String == "displaying" && frameRevision.Int64 == revision.Int64 &&
			detail.PlayingDigest == digest.String && detail.FirstFrameAt == startedAt.Int64 {
			key = "playing"
		}
		payload[key] = map[string]any{"name": name.String, "mime": mime.String, "started_at": startedAt.Int64,
			"url": fmt.Sprintf("/api/v1/devices/preview/%s?device_id=%d&revision=%d", digest.String, deviceID, frameRevision.Int64)}
	}
	respond(w, 200, payload)
}

func (s service) preview(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, readDevices) {
		return
	}
	deviceID, err := requestedDevice(r)
	revision, revErr := strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
	digest := r.PathValue("digest")
	if err != nil || revErr != nil || revision < 1 || !mediaDigest.MatchString(digest) {
		http.NotFound(w, r)
		return
	}
	var mime string
	var body []byte
	var diskSize sql.NullInt64
	err = s.db.QueryRowContext(r.Context(), `
		SELECT a.mime,CASE WHEN af.size IS NULL THEN a.body END,af.size
		FROM assets a LEFT JOIN asset_files af USING(digest)
		WHERE a.digest=? AND EXISTS (
			SELECT 1 FROM device_releases d JOIN release_items i USING(revision)
			JOIN fleet_devices f ON f.id=d.device_id AND f.revoked=0
			WHERE d.device_id=? AND d.revision=? AND i.digest=a.digest
		)`, digest, deviceID, revision).Scan(&mime, &body, &diskSize)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "preview unavailable", 503)
		return
	}
	if mime == "video/mp4" {
		s.serveVideoCover(w, r, digest, body, diskSize.Valid)
		return
	}
	s.serveAsset(w, r, digest, mime, body, diskSize)
}
