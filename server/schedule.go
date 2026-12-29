package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"time"
)

const maxScheduleSlots = 12

const scheduleSchema = `
CREATE TABLE IF NOT EXISTS schedule_slots (
 plan_revision INTEGER NOT NULL REFERENCES releases(revision),
 revision INTEGER PRIMARY KEY REFERENCES releases(revision),
 program_id INTEGER NOT NULL REFERENCES program_drafts(id),
 program_version INTEGER NOT NULL,
 program_name TEXT NOT NULL,
 starts_at INTEGER NOT NULL,
 ends_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS schedule_slots_by_plan ON schedule_slots(plan_revision,starts_at);
CREATE VIEW IF NOT EXISTS device_schedule_slots AS
 SELECT d.device_id,s.* FROM device_releases d JOIN schedule_slots s ON s.plan_revision=d.revision
 WHERE d.revision=(SELECT max(revision) FROM device_releases WHERE device_id=d.device_id);
`

type scheduleSlot struct {
	ProgramID int64     `json:"program_id"`
	Version   int64     `json:"version"`
	Name      string    `json:"name,omitempty"`
	Start     time.Time `json:"starts_at"`
	End       time.Time `json:"ends_at"`
	Revision  int64     `json:"revision,omitempty"`
}

type scheduleState struct {
	Revision int64          `json:"revision"`
	Slots    []scheduleSlot `json:"slots"`
	Now      time.Time      `json:"now"`
	Until    time.Time      `json:"until"`
	Direct   *scheduleSlot  `json:"direct,omitempty"`
	Stopped  bool           `json:"stopped"`
}

func scheduleSlots(ctx context.Context, tx *sql.Tx, deviceID int64) ([]scheduleSlot, error) {
	rows, err := tx.QueryContext(ctx, `SELECT program_id,program_version,program_name,starts_at,ends_at,revision
		FROM device_schedule_slots WHERE device_id=? ORDER BY starts_at`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	slots := make([]scheduleSlot, 0)
	for rows.Next() {
		var slot scheduleSlot
		var start, end int64
		if err := rows.Scan(&slot.ProgramID, &slot.Version, &slot.Name, &start, &end, &slot.Revision); err != nil {
			return nil, err
		}
		slot.Start, slot.End = time.UnixMilli(start).UTC(), time.UnixMilli(end).UTC()
		slots = append(slots, slot)
	}
	return slots, rows.Err()
}

func readScheduleState(ctx context.Context, tx *sql.Tx, deviceID int64, now time.Time) (scheduleState, error) {
	state := scheduleState{Now: now, Until: now.Add(24 * time.Hour)}
	var expiry string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(r.revision,0),COALESCE(r.expires,''),
		EXISTS(SELECT 1 FROM device_stops WHERE device_id=d.id AND resumed_at IS NULL)
		FROM fleet_devices d LEFT JOIN releases r ON r.revision=(
			SELECT max(revision) FROM device_releases WHERE device_id=d.id)
		WHERE d.id=? AND d.token_hash IS NOT NULL AND d.revoked=0`, deviceID).
		Scan(&state.Revision, &expiry, &state.Stopped)
	if err != nil {
		return state, err
	}
	state.Slots, err = scheduleSlots(ctx, tx, deviceID)
	if len(state.Slots) == 0 && !state.Stopped {
		if end, parseErr := time.Parse(time.RFC3339Nano, expiry); parseErr == nil && end.After(now) {
			state.Direct = &scheduleSlot{Revision: state.Revision, Name: "直接发布的节目", Start: now, End: end}
		}
	}
	return state, err
}

func (s service) deviceSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.authorizedAccount(w, r, publishPrograms)
	if !ok {
		return
	}
	deviceID, err := accountID(r)
	if err != nil {
		http.Error(w, "无效的终端编号", 400)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		draftError(w, err)
		return
	}
	defer tx.Rollback()
	now := time.Now().UTC().Truncate(time.Millisecond)
	state, err := readScheduleState(ctx, tx, deviceID, now)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "找不到已配对终端", 404)
		return
	}
	if err != nil {
		draftError(w, err)
		return
	}
	if r.Method == http.MethodGet {
		respond(w, 200, state)
		return
	}
	var input struct {
		Revision *int64         `json:"revision"`
		Slots    []scheduleSlot `json:"slots"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&input) != nil ||
		input.Revision == nil || len(input.Slots) < 1 || len(input.Slots) > maxScheduleSlots {
		http.Error(w, "请提供 1–12 个排期时段", 400)
		return
	}
	if *input.Revision != state.Revision || state.Stopped {
		http.Error(w, "终端已停播或发布版本已变更，请刷新后重试", 409)
		return
	}
	sort.SliceStable(input.Slots, func(i, j int) bool { return input.Slots[i].Start.Before(input.Slots[j].Start) })
	for i := range input.Slots {
		slot := &input.Slots[i]
		slot.Start, slot.End = slot.Start.UTC().Truncate(time.Millisecond), slot.End.UTC().Truncate(time.Millisecond)
		if slot.ProgramID < 1 || slot.Version < 1 || slot.Start.Before(now.Add(-24*time.Hour)) ||
			!slot.End.After(slot.Start) || !slot.End.After(now) || slot.End.After(state.Until) {
			http.Error(w, "时段必须有有效的开始和结束时间，且结束时间须在未来 24 小时内", 400)
			return
		}
		if i > 0 && slot.Start.Before(input.Slots[i-1].End) {
			http.Error(w, "排期冲突：同一终端的两个时段重叠", 409)
			return
		}
	}
	var planRevision int64
	for i := range input.Slots {
		slot := &input.Slots[i]
		draft, entries, err := readDraft(ctx, tx, slot.ProgramID)
		if err != nil {
			draftError(w, err)
			return
		}
		if draft.Version != slot.Version {
			draftError(w, errDraftConflict)
			return
		}
		items := make([]playlistItem, 0, len(entries))
		for _, entry := range entries {
			items = append(items, entry.playlistItem)
		}
		if len(items) == 0 {
			http.Error(w, "排期节目必须至少包含一项素材", 400)
			return
		}
		if err = validateItems(ctx, tx, items); err != nil {
			draftError(w, err)
			return
		}
		slot.Name = draft.Name
		slot.Revision, err = writePlaylist(ctx, tx, items, draft.Loop, slot.End, deviceID)
		if err != nil {
			draftError(w, err)
			return
		}
		planRevision = slot.Revision
		targets, err := operationTargets(ctx, tx, []int64{deviceID}, map[int64]int64{deviceID: slot.Revision})
		if err == nil {
			err = recordOperation(ctx, tx, user, opPublish, operationDetails{Program: &draft, Targets: targets,
				Assets: entries, ValidFrom: slot.Start.Format(time.RFC3339Nano), ValidUntil: slot.End.Format(time.RFC3339Nano)})
		}
		if err != nil {
			draftError(w, err)
			return
		}
	}
	for _, slot := range input.Slots {
		_, err = tx.ExecContext(ctx, `INSERT INTO schedule_slots VALUES (?,?,?,?,?,?,?)`,
			planRevision, slot.Revision, slot.ProgramID, slot.Version, slot.Name, slot.Start.UnixMilli(), slot.End.UnixMilli())
		if err != nil {
			draftError(w, err)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		draftError(w, err)
		return
	}
	state.Revision, state.Slots, state.Direct = planRevision, input.Slots, nil
	respond(w, 201, state)
}

// For scheduled devices the target is the slot active now, or zero in a gap.
// The latest release still serves as the version floor for stop and replacement.
const currentTargetSQL = `CASE WHEN EXISTS (SELECT 1 FROM device_schedule_slots WHERE device_id=d.id)
 THEN COALESCE((SELECT revision FROM device_schedule_slots WHERE device_id=d.id
 AND starts_at<=unixepoch('subsec')*1000 AND ends_at>unixepoch('subsec')*1000),0)
 ELSE COALESCE((SELECT max(revision) FROM device_releases WHERE device_id=d.id),0) END`

func (s service) writeScheduleManifest(w http.ResponseWriter, r *http.Request, revision int64) {
	ctx := r.Context()
	rows, err := s.db.QueryContext(ctx, `SELECT revision,starts_at,ends_at FROM schedule_slots
		WHERE plan_revision=? ORDER BY starts_at`, revision)
	if err != nil {
		http.Error(w, "schedule unavailable", 503)
		return
	}
	type manifestSlot struct {
		Schema   int            `json:"schema_version"`
		Revision int64          `json:"revision"`
		Start    time.Time      `json:"starts_at"`
		End      time.Time      `json:"valid_until"`
		Items    []manifestItem `json:"items"`
		Loop     bool           `json:"loop"`
	}
	slots := make([]manifestSlot, 0)
	for rows.Next() {
		slot := manifestSlot{Schema: 2}
		var start, end int64
		if err = rows.Scan(&slot.Revision, &start, &end); err != nil {
			break
		}
		slot.Start, slot.End = time.UnixMilli(start).UTC(), time.UnixMilli(end).UTC()
		slots = append(slots, slot)
	}
	rows.Close()
	if err != nil || rows.Err() != nil {
		http.Error(w, "schedule unavailable", 503)
		return
	}
	for i := range slots {
		slot := &slots[i]
		slot.Items, slot.Loop, err = s.readPlaylist(ctx, slot.Revision)
		if err != nil {
			http.Error(w, "scheduled playlist unavailable", 503)
			return
		}
	}
	respond(w, 200, map[string]any{"schema_version": 2, "revision": revision, "slots": slots, "fallback": "builtin_neutral"})
}
