package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const draftSchema = `
CREATE TABLE IF NOT EXISTS program_drafts (
 id INTEGER PRIMARY KEY,
 name TEXT NOT NULL,
 version INTEGER NOT NULL CHECK(version>0),
 loop INTEGER NOT NULL CHECK(loop IN (0,1)),
 updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS program_draft_items (
 program_id INTEGER NOT NULL REFERENCES program_drafts(id),
 position INTEGER NOT NULL,
 digest TEXT NOT NULL REFERENCES assets(digest),
 duration INTEGER NOT NULL,
 PRIMARY KEY(program_id,position)
);
CREATE TABLE IF NOT EXISTS program_targets (
 device_id INTEGER PRIMARY KEY REFERENCES fleet_devices(id),
 program_id INTEGER NOT NULL REFERENCES program_drafts(id)
);
`

var errDraftConflict = errors.New("draft changed, reload it before continuing")

type draftSummary struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Version   int64  `json:"version"`
	Loop      bool   `json:"loop"`
	UpdatedAt int64  `json:"updated_at"`
}
type draftItem struct {
	playlistItem
	Name string `json:"name"`
	MIME string `json:"mime"`
}
type draftInput struct {
	Name    string         `json:"name"`
	Version int64          `json:"version"`
	Loop    bool           `json:"loop"`
	Items   []playlistItem `json:"items"`
}

func draftID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("invalid program id")
	}
	return id, nil
}

func draftError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errDeviceStopped):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, errTargetConflict):
		http.Error(w, "终端已被其他节目占用、尚未配对或已变更，请刷新后重试", 409)
	case errors.Is(err, errDraftConflict):
		http.Error(w, "草稿已变更，请重新打开后再操作", 409)
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "找不到节目或素材", 404)
	case errors.Is(err, errInvalidPlaylist):
		http.Error(w, err.Error(), 400)
	default:
		http.Error(w, "节目存储暂不可用", 503)
	}
}

func (s service) listDrafts(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, readPrograms) {
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT id,name,version,loop,updated_at FROM program_drafts ORDER BY updated_at DESC,id DESC")
	if err != nil {
		draftError(w, err)
		return
	}
	defer rows.Close()
	drafts := make([]draftSummary, 0)
	for rows.Next() {
		var draft draftSummary
		if err = rows.Scan(&draft.ID, &draft.Name, &draft.Version, &draft.Loop, &draft.UpdatedAt); err != nil {
			draftError(w, err)
			return
		}
		drafts = append(drafts, draft)
	}
	if err = rows.Err(); err != nil {
		draftError(w, err)
		return
	}
	respond(w, 200, drafts)
}

func readDraft(ctx context.Context, tx *sql.Tx, id int64) (draftSummary, []draftItem, error) {
	var draft draftSummary
	err := tx.QueryRowContext(ctx, "SELECT id,name,version,loop,updated_at FROM program_drafts WHERE id=?", id).
		Scan(&draft.ID, &draft.Name, &draft.Version, &draft.Loop, &draft.UpdatedAt)
	if err != nil {
		return draft, nil, err
	}
	rows, err := tx.QueryContext(ctx, `
 SELECT i.digest,i.duration,COALESCE(l.name,''),a.mime FROM program_draft_items i
 JOIN assets a USING(digest) LEFT JOIN asset_labels l USING(digest) WHERE i.program_id=? ORDER BY i.position`, id)
	if err != nil {
		return draft, nil, err
	}
	defer rows.Close()
	items := make([]draftItem, 0)
	for rows.Next() {
		var item draftItem
		if err = rows.Scan(&item.Digest, &item.Duration, &item.Name, &item.MIME); err != nil {
			return draft, nil, err
		}
		items = append(items, item)
	}
	return draft, items, rows.Err()
}

func (s service) getDraft(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, readPrograms) {
		return
	}
	id, err := draftID(r)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	tx, err := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		draftError(w, err)
		return
	}
	defer tx.Rollback()
	draft, items, err := readDraft(r.Context(), tx, id)
	if err != nil {
		draftError(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		draftError(w, err)
		return
	}
	respond(w, 200, struct {
		draftSummary
		Items []draftItem `json:"items"`
	}{draft, items})
}

func (s service) createDraft(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, editPrograms) {
		return
	}
	s.saveDraft(w, r, 0)
}

func (s service) updateDraft(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, editPrograms) {
		return
	}
	id, err := draftID(r)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	s.saveDraft(w, r, id)
}

func (s service) saveDraft(w http.ResponseWriter, r *http.Request, id int64) {
	var input draftInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&input) != nil {
		http.Error(w, "invalid program", 400)
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 80 || (id != 0 && input.Version < 1) {
		http.Error(w, "节目名称须为 1 到 80 个字符", 400)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		draftError(w, err)
		return
	}
	defer tx.Rollback()
	if err = validateItems(ctx, tx, input.Items); err != nil {
		draftError(w, err)
		return
	}
	draft := draftSummary{ID: id, Name: input.Name, Loop: input.Loop, UpdatedAt: time.Now().UnixMilli()}
	httpStatus := 201
	if id == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO program_drafts(name,version,loop,updated_at)
  VALUES (?,1,?,?) RETURNING id,version`, draft.Name, draft.Loop, draft.UpdatedAt).Scan(&draft.ID, &draft.Version)
	} else {
		httpStatus = 200
		err = tx.QueryRowContext(ctx, `UPDATE program_drafts SET name=?,version=version+1,loop=?,updated_at=?
  WHERE id=? AND version=? RETURNING version`, draft.Name, draft.Loop, draft.UpdatedAt, id, input.Version).Scan(&draft.Version)
		if errors.Is(err, sql.ErrNoRows) {
			err = errDraftConflict
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM program_draft_items WHERE program_id=?", id)
		}
	}
	if err != nil {
		draftError(w, err)
		return
	}
	for index, item := range input.Items {
		if _, err = tx.ExecContext(ctx, "INSERT INTO program_draft_items VALUES (?,?,?,?)", draft.ID, index, item.Digest, item.Duration); err != nil {
			draftError(w, err)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		draftError(w, err)
		return
	}
	respond(w, httpStatus, draft)
}

func (s service) publishDraft(w http.ResponseWriter, r *http.Request) {
	user, ok := s.authorizedAccount(w, r, publishPrograms)
	if !ok {
		return
	}
	id, err := draftID(r)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	var input struct {
		Version    int64     `json:"version"`
		DeviceID   int64     `json:"device_id"`
		DeviceIDs  []int64   `json:"device_ids"`
		ValidUntil time.Time `json:"valid_until"`
	}
	now := time.Now()
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&input) != nil || input.Version < 1 ||
		!input.ValidUntil.After(now) || input.ValidUntil.After(now.Add(7*24*time.Hour)) {
		http.Error(w, "invalid publication settings", 400)
		return
	}
	legacy := input.DeviceIDs == nil
	if legacy {
		input.DeviceIDs = []int64{input.DeviceID}
	}
	if (!legacy && input.DeviceID != 0) || !validTargetIDs(input.DeviceIDs) {
		http.Error(w, "invalid publication targets", 400)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		draftError(w, err)
		return
	}
	defer tx.Rollback()
	draft, entries, err := readDraft(ctx, tx, id)
	if err != nil {
		draftError(w, err)
		return
	}
	if draft.Version != input.Version {
		draftError(w, errDraftConflict)
		return
	}
	items := make([]playlistItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, entry.playlistItem)
	}
	if len(items) == 0 {
		draftError(w, fmt.Errorf("%w: expected at least one item", errInvalidPlaylist))
		return
	}
	if err = validateItems(ctx, tx, items); err != nil {
		draftError(w, err)
		return
	}
	revisions := make(map[int64]int64, len(input.DeviceIDs))
	for _, deviceID := range input.DeviceIDs {
		if legacy {
			err = claimTarget(ctx, tx, id, deviceID)
		} else {
			var assigned bool
			err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM program_targets WHERE program_id=? AND device_id=?)", id, deviceID).Scan(&assigned)
			if err == nil && !assigned {
				err = errTargetConflict
			}
		}
		if err == nil {
			revisions[deviceID], err = writePlaylist(ctx, tx, items, draft.Loop, input.ValidUntil, deviceID)
		}
		if err != nil {
			draftError(w, err)
			return
		}
	}
	if err = recordPublication(ctx, tx, user, opPublish, draft, entries, input.DeviceIDs, revisions, input.ValidUntil, 0); err == nil {
		err = tx.Commit()
	}
	if err != nil {
		draftError(w, err)
		return
	}
	if legacy {
		respond(w, 201, map[string]int64{"revision": revisions[input.DeviceID]})
		return
	}
	respond(w, 201, map[string]any{"revisions": revisions})
}
