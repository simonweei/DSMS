package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const operationSchema = `
CREATE TABLE IF NOT EXISTS operation_log (
 id INTEGER PRIMARY KEY,
 occurred_at INTEGER NOT NULL,
 actor_id INTEGER NOT NULL,
 actor_name TEXT NOT NULL,
 action TEXT NOT NULL,
 details TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS operation_log_by_action ON operation_log(action,id);
`

const (
	opPublish  = "publish"
	opStop     = "stop"
	opResume   = "resume"
	opUpload   = "asset_upload"
	opRemove   = "asset_remove"
	opAssign   = "target_assign"
	opUnassign = "target_unassign"
	opRevoke   = "device_revoke"
)

type operationTarget struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Revision int64  `json:"revision,omitempty"`
}

type operationDetails struct {
	Program    *draftSummary     `json:"program,omitempty"`
	Targets    []operationTarget `json:"targets,omitempty"`
	Assets     []draftItem       `json:"assets,omitempty"`
	ValidFrom  string            `json:"valid_from,omitempty"`
	ValidUntil string            `json:"valid_until,omitempty"`
	StopID     int64             `json:"stop_id,omitempty"`
}

func operationTargets(ctx context.Context, tx *sql.Tx, ids []int64, revisions map[int64]int64) ([]operationTarget, error) {
	targets := make([]operationTarget, 0, len(ids))
	for _, id := range ids {
		target := operationTarget{ID: id, Revision: revisions[id]}
		if err := tx.QueryRowContext(ctx, "SELECT name FROM fleet_devices WHERE id=?", id).Scan(&target.Name); err != nil {
			return nil, err
		}
		targets = append(targets, target)
	}
	return targets, nil
}

func recordOperation(ctx context.Context, tx *sql.Tx, user userAccount, action string, details operationDetails) error {
	raw, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO operation_log(occurred_at,actor_id,actor_name,action,details) VALUES (?,?,?,?,?)",
		time.Now().UnixMilli(), user.ID, user.Username, action, string(raw))
	return err
}

func recordPublication(ctx context.Context, tx *sql.Tx, user userAccount, action string, program draftSummary,
	items []draftItem, ids []int64, revisions map[int64]int64, until time.Time, stopID int64) error {
	targets, err := operationTargets(ctx, tx, ids, revisions)
	if err != nil {
		return err
	}
	return recordOperation(ctx, tx, user, action, operationDetails{Program: &program, Targets: targets,
		Assets: items, ValidUntil: until.UTC().Format(time.RFC3339Nano), StopID: stopID})
}

type operationEntry struct {
	ID         int64           `json:"id"`
	OccurredAt int64           `json:"occurred_at"`
	Actor      string          `json:"actor"`
	Action     string          `json:"action"`
	Details    json.RawMessage `json:"details"`
}

func (s service) listOperations(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, manageUsers) {
		return
	}
	query := r.URL.Query()
	action := query.Get("action")
	switch action {
	case "", opPublish, opStop, opResume, opUpload, opRemove, opAssign, opUnassign, opRevoke:
	default:
		http.Error(w, "无效的操作类型", 400)
		return
	}
	search := strings.TrimSpace(query.Get("q"))
	var before int64
	if raw := query.Get("before"); raw != "" {
		var err error
		before, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || before < 1 {
			http.Error(w, "无效的操作记录页码", 400)
			return
		}
	}
	if len(search) > 320 {
		http.Error(w, "搜索条件过长", 400)
		return
	}
	const pageSize = 30
	rows, err := s.db.QueryContext(r.Context(), `
		SELECT id,occurred_at,actor_name,action,details FROM operation_log
		WHERE (?=0 OR id<?) AND (?='' OR action=?)
		  AND (?='' OR instr(lower(actor_name),lower(?))>0 OR EXISTS (
		    SELECT 1 FROM json_tree(operation_log.details) part
		    WHERE part.type='text' AND instr(lower(part.atom),lower(?))>0
		  ))
		ORDER BY id DESC LIMIT ?`, before, before, action, action, search, search, search, pageSize+1)
	if err != nil {
		http.Error(w, "操作日志暂不可用", 503)
		return
	}
	defer rows.Close()
	entries := make([]operationEntry, 0, pageSize)
	next := ""
	for rows.Next() {
		if len(entries) == pageSize {
			next = strconv.FormatInt(entries[pageSize-1].ID, 10)
			break
		}
		var entry operationEntry
		var details string
		if err := rows.Scan(&entry.ID, &entry.OccurredAt, &entry.Actor, &entry.Action, &details); err != nil {
			http.Error(w, "操作日志暂不可用", 503)
			return
		}
		entry.Details = json.RawMessage(details)
		entries = append(entries, entry)
	}
	if rows.Err() != nil {
		http.Error(w, "操作日志暂不可用", 503)
		return
	}
	respond(w, 200, map[string]any{"entries": entries, "next": next})
}
