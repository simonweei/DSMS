package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const maxPlaylistItems = 50

var errInvalidPlaylist = errors.New("invalid playlist")

type playlistItem struct {
	Digest   string `json:"digest"`
	Duration int    `json:"duration_seconds"`
}

type manifestItem struct {
	SHA256   string `json:"sha256"`
	MIME     string `json:"mime"`
	Bytes    int64  `json:"bytes"`
	URL      string `json:"url"`
	Duration int    `json:"duration_seconds"`
}

func writePlaylist(ctx context.Context, tx *sql.Tx, items []playlistItem, loop bool, expires time.Time, deviceID int64) (int64, error) {
	var err error
	var available bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM fleet_devices WHERE id=? AND token_hash IS NOT NULL AND revoked=0)", deviceID).Scan(&available); err != nil {
		return 0, err
	}
	if !available {
		return 0, fmt.Errorf("%w: target device is not paired", errInvalidPlaylist)
	}
	var stopped bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM device_stops WHERE device_id=? AND resumed_at IS NULL)", deviceID).Scan(&stopped); err != nil {
		return 0, err
	}
	if stopped {
		return 0, errDeviceStopped
	}
	var revision int64
	err = tx.QueryRowContext(ctx, "INSERT INTO releases(digest,expires) VALUES (?,?) RETURNING revision",
		items[0].Digest, expires.UTC().Format(time.RFC3339Nano)).Scan(&revision)
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO release_playlist VALUES (?,?)", revision, loop); err != nil {
		return 0, err
	}
	for index, item := range items {
		if _, err = tx.ExecContext(ctx, "INSERT INTO release_items VALUES (?,?,?,?)", revision, index, item.Digest, item.Duration); err != nil {
			return 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO device_releases VALUES (?,?)", revision, deviceID); err != nil {
		return 0, err
	}
	return revision, nil
}

func validateItems(ctx context.Context, tx *sql.Tx, items []playlistItem) error {
	if len(items) > maxPlaylistItems {
		return fmt.Errorf("%w: at most %d items", errInvalidPlaylist, maxPlaylistItems)
	}
	for index, item := range items {
		var mime string
		if err := tx.QueryRowContext(ctx, "SELECT mime FROM assets WHERE digest=?", item.Digest).Scan(&mime); err != nil {
			return err
		}
		if (mime == "video/mp4" && item.Duration != 0) ||
			(mime != "video/mp4" && (item.Duration < 1 || item.Duration > 3600)) {
			return fmt.Errorf("%w: invalid duration at item %d", errInvalidPlaylist, index+1)
		}
	}
	return nil
}

func (s service) readPlaylist(ctx context.Context, revision int64) ([]manifestItem, bool, error) {
	var loop bool
	err := s.db.QueryRowContext(ctx, "SELECT loop FROM release_playlist WHERE revision=?", revision).Scan(&loop)
	if err != nil {
		return nil, false, err
	}
	rows, err := s.db.QueryContext(ctx, `
  SELECT i.digest,a.mime,COALESCE(f.size,length(a.body)),i.duration
  FROM release_items i JOIN assets a USING(digest) LEFT JOIN asset_files f USING(digest)
  WHERE revision=? ORDER BY position`, revision)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := make([]manifestItem, 0)
	for rows.Next() {
		var item manifestItem
		if err = rows.Scan(&item.SHA256, &item.MIME, &item.Bytes, &item.Duration); err != nil {
			return nil, false, err
		}
		item.URL = "/api/v1/device/assets/" + item.SHA256
		items = append(items, item)
	}
	return items, loop, rows.Err()
}
