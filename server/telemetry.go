package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"time"
)

type deviceDetails struct {
	StopID             int64  `json:"stop_id,omitempty"`
	AppVersion         string `json:"app_version"`
	OSVersion          string `json:"os_version"`
	Model              string `json:"model"`
	Width              int    `json:"width"`
	Height             int    `json:"height"`
	FreeBytes          int64  `json:"free_bytes"`
	UptimeSeconds      int64  `json:"uptime_seconds"`
	DownloadRevision   int64  `json:"download_revision"`
	DownloadBytes      int64  `json:"download_bytes"`
	TotalBytes         int64  `json:"total_bytes"`
	VerifiedRevision   int64  `json:"verified_revision"`
	CachedPlanRevision int64  `json:"cached_plan_revision,omitempty"`
	CacheExpiresAt     int64  `json:"cache_expires_at"`
	FirstFrameAt       int64  `json:"first_frame_at"`
	PlayingDigest      string `json:"playing_digest,omitempty"`
	Failure            string `json:"failure"`
}

func (d deviceDetails) valid() bool {
	return d.StopID >= 0 && len(d.AppVersion) <= 64 && len(d.OSVersion) <= 64 && len(d.Model) <= 160 &&
		d.Width >= 0 && d.Height >= 0 && d.FreeBytes >= 0 && d.UptimeSeconds >= 0 &&
		d.DownloadRevision >= 0 && d.DownloadBytes >= 0 && d.DownloadBytes <= d.TotalBytes &&
		d.VerifiedRevision >= 0 && d.CachedPlanRevision >= 0 && d.CacheExpiresAt >= 0 && d.FirstFrameAt >= 0 &&
		len(d.Failure) <= 80 && (d.PlayingDigest == "" || mediaDigest.MatchString(d.PlayingDigest))
}

var mediaDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

type playbackEvent struct {
	ID         string `json:"id"`
	Instance   string `json:"instance"`
	Revision   int64  `json:"revision"`
	Kind       string `json:"kind"`
	OccurredAt int64  `json:"occurred_at"`
	Reason     string `json:"reason"`
}

var eventID = regexp.MustCompile(`^[a-f0-9-]{36}$`)

func (e playbackEvent) valid() bool {
	return eventID.MatchString(e.ID) && eventID.MatchString(e.Instance) && e.Revision > 0 &&
		e.OccurredAt > 0 && len(e.Reason) <= 80 &&
		(e.Kind == "started" || e.Kind == "completed" || e.Kind == "interrupted")
}

func (s service) recordEvents(w http.ResponseWriter, r *http.Request) {
	deviceID, ok := s.deviceIdentity(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	var events []playbackEvent
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 24<<10)).Decode(&events) != nil || len(events) == 0 || len(events) > 50 {
		http.Error(w, "invalid event batch", 400)
		return
	}
	for _, e := range events {
		if !e.valid() {
			http.Error(w, "invalid playback event", 400)
			return
		}
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		http.Error(w, "event storage unavailable", 503)
		return
	}
	defer tx.Rollback()
	ids := make([]string, 0, len(events))
	rejected := make([]string, 0)
	for _, e := range events {
		known, err := knownDeviceRevision(r.Context(), tx, deviceID, e.Revision)
		if err != nil {
			http.Error(w, "event storage unavailable", 503)
			return
		}
		if !known {
			rejected = append(rejected, e.ID)
			continue
		}
		result, err := tx.ExecContext(r.Context(), `
		INSERT INTO fleet_events (event_id,instance_id,revision,kind,occurred_at,reason,received_at,device_id)
		VALUES (?,?,?,?,?,?,?,?) ON CONFLICT(device_id,event_id) DO NOTHING`,
			e.ID, e.Instance, e.Revision, e.Kind, e.OccurredAt, e.Reason, time.Now().UnixMilli(), deviceID)
		if err != nil {
			http.Error(w, "event storage unavailable", 503)
			return
		}
		written, err := result.RowsAffected()
		if err != nil {
			http.Error(w, "event storage unavailable", 503)
			return
		}
		if written == 0 {
			var existing playbackEvent
			existing.ID = e.ID
			err = tx.QueryRowContext(r.Context(), `
			SELECT instance_id,revision,kind,occurred_at,reason FROM fleet_events WHERE event_id=? AND device_id=?`,
				e.ID, deviceID).Scan(&existing.Instance, &existing.Revision, &existing.Kind, &existing.OccurredAt, &existing.Reason)
			if err != nil {
				http.Error(w, "event storage unavailable", 503)
				return
			}
			if existing != e {
				rejected = append(rejected, e.ID)
				continue
			}
		}
		ids = append(ids, e.ID)
	}
	if err = tx.Commit(); err != nil {
		http.Error(w, "event commit failed", 503)
		return
	}
	respond(w, 200, map[string][]string{"accepted": ids, "rejected": rejected})
}

func (s service) readEvents(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, readDevices) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	deviceID, err := requestedDevice(r)
	if err != nil {
		http.Error(w, "invalid device id", 400)
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `
	SELECT event_id,instance_id,revision,kind,occurred_at,reason FROM fleet_events
	WHERE device_id=? ORDER BY seq DESC LIMIT 50`, deviceID)
	if err != nil {
		http.Error(w, "event history unavailable", 503)
		return
	}
	defer rows.Close()
	events := make([]playbackEvent, 0, 50)
	for rows.Next() {
		var e playbackEvent
		if err = rows.Scan(&e.ID, &e.Instance, &e.Revision, &e.Kind, &e.OccurredAt, &e.Reason); err != nil {
			http.Error(w, "event history unavailable", 503)
			return
		}
		events = append(events, e)
	}
	if err = rows.Err(); err != nil {
		http.Error(w, "event history unavailable", 503)
		return
	}
	respond(w, 200, events)
}

func detailsJSON(details *deviceDetails) ([]byte, error) {
	if !details.valid() {
		return nil, fmt.Errorf("invalid device details")
	}
	return json.Marshal(details)
}
