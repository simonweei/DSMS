package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

const stopSchema = `
CREATE TABLE IF NOT EXISTS device_stops (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 device_id INTEGER NOT NULL REFERENCES fleet_devices(id),
 revision_floor INTEGER NOT NULL,
 stopped_by INTEGER NOT NULL REFERENCES users(id),
 stopped_at INTEGER NOT NULL,
 confirmed_at INTEGER,
 resumed_by INTEGER REFERENCES users(id),
 resumed_at INTEGER,
 resumed_revision INTEGER REFERENCES releases(revision)
);
CREATE UNIQUE INDEX IF NOT EXISTS device_active_stop ON device_stops(device_id) WHERE resumed_at IS NULL;
`

var errDeviceStopped = errors.New("终端处于停播锁定，请在终端详情恢复播放")

func (s service) stopDevice(w http.ResponseWriter, r *http.Request) {
	user, ok := s.authorizedAccount(w, r, manageDevices)
	if !ok {
		return
	}
	deviceID, err := accountID(r)
	if err != nil {
		http.Error(w, "invalid device id", 400)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "停播指令保存失败", 503)
		return
	}
	defer tx.Rollback()
	var stopID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO device_stops(device_id,revision_floor,stopped_by,stopped_at)
		SELECT id,COALESCE((SELECT max(revision) FROM device_releases WHERE device_id=d.id),0),?,?
		FROM fleet_devices d WHERE id=? AND token_hash IS NOT NULL AND revoked=0
		ON CONFLICT(device_id) WHERE resumed_at IS NULL DO NOTHING
		RETURNING id`, user.ID, time.Now().UnixMilli(), deviceID).Scan(&stopID)
	if err == nil {
		var targets []operationTarget
		targets, err = operationTargets(ctx, tx, []int64{deviceID}, nil)
		if err == nil {
			err = recordOperation(ctx, tx, user, opStop, operationDetails{Targets: targets, StopID: stopID})
		}
	} else if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `
			SELECT ds.id FROM device_stops ds JOIN fleet_devices d ON ds.device_id=d.id
			WHERE d.id=? AND d.token_hash IS NOT NULL AND d.revoked=0 AND ds.resumed_at IS NULL`, deviceID).Scan(&stopID)
	}
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "找不到已配对终端", 404)
		return
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		http.Error(w, "停播指令保存失败", 503)
		return
	}
	respond(w, 200, map[string]int64{"stop_id": stopID})
}

func (s service) resumeDevice(w http.ResponseWriter, r *http.Request) {
	user, ok := s.authorizedAccount(w, r, manageDevices)
	if !ok {
		return
	}
	deviceID, err := accountID(r)
	var input struct {
		StopID     int64     `json:"stop_id"`
		ProgramID  int64     `json:"program_id"`
		Version    int64     `json:"version"`
		ValidUntil time.Time `json:"valid_until"`
	}
	now := time.Now()
	if err != nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil ||
		input.StopID < 1 || input.ProgramID < 1 || input.Version < 1 ||
		!input.ValidUntil.After(now) || input.ValidUntil.After(now.Add(7*24*time.Hour)) {
		http.Error(w, "invalid recovery settings", 400)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		draftError(w, err)
		return
	}
	defer tx.Rollback()
	var programID int64
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(t.program_id,0)
		FROM device_stops ds LEFT JOIN program_targets t USING(device_id)
		WHERE ds.id=? AND ds.device_id=? AND ds.resumed_at IS NULL`, input.StopID, deviceID).Scan(&programID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && programID != input.ProgramID) {
		http.Error(w, "停播状态或节目分配已变更，请刷新后再操作", 409)
		return
	}
	if err != nil {
		draftError(w, err)
		return
	}
	draft, entries, err := readDraft(ctx, tx, programID)
	if err != nil {
		draftError(w, err)
		return
	}
	if draft.Version != input.Version {
		draftError(w, errDraftConflict)
		return
	}
	if len(entries) == 0 {
		http.Error(w, "请先为节目添加素材", 400)
		return
	}
	items := make([]playlistItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, entry.playlistItem)
	}
	if _, err = tx.ExecContext(ctx, "UPDATE device_stops SET resumed_by=?,resumed_at=? WHERE id=?", user.ID, now.UnixMilli(), input.StopID); err != nil {
		draftError(w, err)
		return
	}
	revision, err := writePlaylist(ctx, tx, items, draft.Loop, input.ValidUntil, deviceID)
	if err == nil {
		_, err = tx.ExecContext(ctx, "UPDATE device_stops SET resumed_revision=? WHERE id=?", revision, input.StopID)
	}
	if err == nil {
		err = recordPublication(ctx, tx, user, opResume, draft, entries, []int64{deviceID},
			map[int64]int64{deviceID: revision}, input.ValidUntil, input.StopID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		draftError(w, err)
		return
	}
	respond(w, 201, map[string]int64{"revision": revision})
}
