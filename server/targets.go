package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
)

var errTargetConflict = errors.New("program target conflict")

func validTargetIDs(ids []int64) bool {
	if len(ids) == 0 || len(ids) > 500 {
		return false
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id < 1 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func claimTarget(ctx context.Context, tx *sql.Tx, programID, deviceID int64) error {
	result, err := tx.ExecContext(ctx, `
 INSERT INTO program_targets(device_id,program_id)
 SELECT id,? FROM fleet_devices WHERE id=? AND token_hash IS NOT NULL AND revoked=0
 ON CONFLICT(device_id) DO UPDATE SET program_id=excluded.program_id
 WHERE program_targets.program_id=excluded.program_id`, programID, deviceID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed == 0 {
		return errTargetConflict
	}
	return err
}

func (s service) addTargets(w http.ResponseWriter, r *http.Request) {
	user, ok := s.authorizedAccount(w, r, publishPrograms)
	if !ok {
		return
	}
	id, err := draftID(r)
	var input struct {
		DeviceIDs []int64 `json:"device_ids"`
	}
	if err != nil || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&input) != nil || !validTargetIDs(input.DeviceIDs) {
		http.Error(w, "invalid program targets", 400)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		draftError(w, err)
		return
	}
	defer tx.Rollback()
	draft, _, err := readDraft(ctx, tx, id)
	if err != nil {
		draftError(w, err)
		return
	}
	var added []int64
	for _, deviceID := range input.DeviceIDs {
		var assigned bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM program_targets WHERE device_id=? AND program_id=?)", deviceID, id).Scan(&assigned); err != nil {
			draftError(w, err)
			return
		}
		if err = claimTarget(ctx, tx, id, deviceID); err != nil {
			draftError(w, err)
			return
		}
		if !assigned {
			added = append(added, deviceID)
		}
	}
	if len(added) > 0 {
		targets, err := operationTargets(ctx, tx, added, nil)
		if err == nil {
			err = recordOperation(ctx, tx, user, opAssign, operationDetails{Program: &draft, Targets: targets})
		}
		if err != nil {
			draftError(w, err)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		draftError(w, err)
		return
	}
	w.WriteHeader(204)
}

func (s service) removeTarget(w http.ResponseWriter, r *http.Request) {
	user, ok := s.authorizedAccount(w, r, publishPrograms)
	if !ok {
		return
	}
	id, err := draftID(r)
	deviceID, deviceErr := strconv.ParseInt(r.PathValue("device"), 10, 64)
	if err != nil || deviceErr != nil || deviceID < 1 {
		http.Error(w, "invalid program target", 400)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		draftError(w, err)
		return
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, "DELETE FROM program_targets WHERE program_id=? AND device_id=? RETURNING device_id", id, deviceID).Scan(&deviceID)
	if errors.Is(err, sql.ErrNoRows) {
		w.WriteHeader(204)
		return
	}
	if err != nil {
		draftError(w, err)
		return
	}
	draft, _, err := readDraft(ctx, tx, id)
	if err != nil {
		draftError(w, err)
		return
	}
	targets, err := operationTargets(ctx, tx, []int64{deviceID}, nil)
	if err == nil {
		err = recordOperation(ctx, tx, user, opUnassign, operationDetails{Program: &draft, Targets: targets})
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		draftError(w, err)
		return
	}
	w.WriteHeader(204)
}
