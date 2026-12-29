package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func uploadName(encoded string) (string, error) {
	name, err := url.PathUnescape(encoded)
	name = strings.TrimSpace(name)
	if err != nil || !utf8.ValidString(name) || len(name) > 1024 ||
		strings.ContainsAny(name, "/\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", errors.New("invalid filename")
	}
	return name, nil
}

func (s service) saveUpload(ctx context.Context, actor userAccount, digest, mime, name string, body []byte, size int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := writeAsset(ctx, tx, digest, mime, name, body, size); err != nil {
		return err
	}
	details := operationDetails{Assets: []draftItem{{playlistItem: playlistItem{Digest: digest}, Name: name, MIME: mime}}}
	if err := recordOperation(ctx, tx, actor, opUpload, details); err != nil {
		return err
	}
	return tx.Commit()
}

func writeAsset(ctx context.Context, tx *sql.Tx, digest, mime, name string, body []byte, size int64) error {
	var err error
	if _, err = tx.ExecContext(ctx, "INSERT INTO assets VALUES (?,?,?) ON CONFLICT DO NOTHING", digest, mime, body); err != nil {
		return err
	}
	if size > 0 {
		if _, err = tx.ExecContext(ctx, "INSERT INTO asset_files VALUES (?,?) ON CONFLICT DO NOTHING", digest, size); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `
  INSERT INTO asset_labels (digest,name,uploaded_at) VALUES (?,?,?)
  ON CONFLICT(digest) DO UPDATE SET name=excluded.name, uploaded_at=excluded.uploaded_at
  WHERE excluded.name<>'' AND (
    asset_labels.name='' OR EXISTS (
      SELECT 1 FROM asset_library_removals WHERE digest=excluded.digest
    )
  )`,
		digest, name, time.Now().UnixMilli()); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM asset_library_removals WHERE digest=?", digest)
	return err
}

func (s service) removeAsset(w http.ResponseWriter, r *http.Request) {
	user, ok := s.authorizedAccount(w, r, editPrograms)
	if !ok {
		return
	}
	digest := r.PathValue("digest")
	if !mediaDigest.MatchString(digest) {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		http.Error(w, "无法从素材库移除素材", 503)
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
  INSERT INTO asset_library_removals(digest)
  SELECT digest FROM assets WHERE digest=? ON CONFLICT(digest) DO NOTHING`, digest)
	if err == nil {
		var changed int64
		changed, err = result.RowsAffected()
		if err == nil && changed > 0 {
			asset := draftItem{playlistItem: playlistItem{Digest: digest}}
			err = tx.QueryRowContext(ctx, `
				SELECT COALESCE(l.name,''),a.mime FROM assets a LEFT JOIN asset_labels l USING(digest)
				WHERE a.digest=?`, digest).Scan(&asset.Name, &asset.MIME)
			if err == nil {
				err = recordOperation(ctx, tx, user, opRemove, operationDetails{Assets: []draftItem{asset}})
			}
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		http.Error(w, "无法从素材库移除素材", 503)
		return
	}
	w.WriteHeader(204)
}

type libraryAsset struct {
	Digest     string `json:"digest"`
	Name       string `json:"name"`
	MIME       string `json:"mime"`
	Bytes      int64  `json:"bytes"`
	UploadedAt int64  `json:"uploaded_at"`
}

func (s service) listAssets(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, readPrograms) {
		return
	}
	var before int64
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	mediaType := r.URL.Query().Get("type")
	if len(query) > 512 || (mediaType != "" && mediaType != "image" && mediaType != "video") {
		http.Error(w, "invalid asset filter", 400)
		return
	}
	if raw := r.URL.Query().Get("before"); raw != "" {
		var err error
		before, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || before <= 0 {
			http.Error(w, "invalid asset cursor", 400)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	rows, err := s.db.QueryContext(r.Context(), `
  SELECT a.rowid,a.digest,COALESCE(l.name,''),a.mime,COALESCE(f.size,length(a.body)),COALESCE(l.uploaded_at,0)
  FROM assets a LEFT JOIN asset_labels l USING(digest) LEFT JOIN asset_files f USING(digest)
  WHERE (?=0 OR a.rowid<?)
    AND NOT EXISTS (SELECT 1 FROM asset_library_removals removed WHERE removed.digest=a.digest)
    AND (?='' OR instr(lower(COALESCE(l.name,'')),lower(?))>0 OR instr(a.digest,lower(?))>0)
    AND (?='' OR (?='image' AND a.mime LIKE 'image/%') OR (?='video' AND a.mime='video/mp4'))
  ORDER BY a.rowid DESC LIMIT 51`, before, before, query, query, query, mediaType, mediaType, mediaType)
	if err != nil {
		http.Error(w, "asset library unavailable", 503)
		return
	}
	defer rows.Close()
	assets := make([]libraryAsset, 0, 50)
	var last int64
	next := ""
	for rows.Next() {
		if len(assets) == 50 {
			next = strconv.FormatInt(last, 10)
			break
		}
		var item libraryAsset
		if err = rows.Scan(&last, &item.Digest, &item.Name, &item.MIME, &item.Bytes, &item.UploadedAt); err != nil {
			http.Error(w, "asset library unavailable", 503)
			return
		}
		assets = append(assets, item)
	}
	if err = rows.Err(); err != nil {
		http.Error(w, "asset library unavailable", 503)
		return
	}
	respond(w, 200, map[string]any{"assets": assets, "next": next})
}
