package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Bound memory before reading and decoding an uncached SQLite blob.
var thumbnailSlots = make(chan struct{}, 1)

func (s service) assetThumbnail(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, readPrograms) {
		return
	}
	digest := r.PathValue("digest")
	if !mediaDigest.MatchString(digest) {
		http.NotFound(w, r)
		return
	}
	dir := filepath.Join(s.mediaDir, ".covers")
	cover := filepath.Join(dir, digest+".jpg")
	err := s.prepareThumbnail(r.Context(), digest, dir, cover)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "thumbnail unavailable", 503)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeFile(w, r, cover)
}

func (s service) prepareThumbnail(ctx context.Context, digest, dir, cover string) error {
	// Visibility must be checked even on a cache hit.
	var mime string
	var onDisk bool
	err := s.db.QueryRowContext(ctx, `
		SELECT a.mime, f.size IS NOT NULL
		FROM assets a LEFT JOIN asset_files f USING(digest)
		WHERE a.digest=? AND NOT EXISTS (SELECT 1 FROM asset_library_removals WHERE digest=a.digest)`,
		digest).Scan(&mime, &onDisk)
	if err != nil {
		return err
	}
	if _, err := os.Stat(cover); err == nil {
		return nil
	}

	var body []byte
	if !onDisk {
		// Hold this slot until conversion finishes, including for legacy SQLite
		// videos that may have to wait for another FFmpeg process.
		select {
		case thumbnailSlots <- struct{}{}:
			defer func() { <-thumbnailSlots }()
		case <-ctx.Done():
			return ctx.Err()
		}
		if _, err := os.Stat(cover); err == nil {
			return nil
		}
		if err := s.db.QueryRowContext(ctx, "SELECT body FROM assets WHERE digest=?", digest).Scan(&body); err != nil {
			return err
		}
	}
	if mime == "video/mp4" {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return s.generateVideoCover(ctx, dir, cover, digest, body, onDisk)
	}
	return generateImageCover(dir, cover, body)
}

func generateImageCover(dir, cover string, body []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 32768 || cfg.Height > 32768 ||
		cfg.Width*cfg.Height > 24_000_000 {
		return errors.New("invalid or oversized image")
	}
	source, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		return err
	}
	scale := min(1.0, 480.0/float64(cfg.Width), 320.0/float64(cfg.Height))
	width := max(1, int(math.Round(float64(cfg.Width)*scale)))
	height := max(1, int(math.Round(float64(cfg.Height)*scale)))
	thumb := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			area := image.Rect(x*cfg.Width/width, y*cfg.Height/height, (x+1)*cfg.Width/width, (y+1)*cfg.Height/height)
			thumb.SetRGBA(x, y, sampleImage(source, area))
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	out, err := os.CreateTemp(dir, "thumb-*.jpg")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	err = jpeg.Encode(out, thumb, &jpeg.Options{Quality: 85})
	if closeErr := out.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(out.Name(), cover)
}

// Average up to 4 × 4 samples per pixel and composite transparency onto white.
func sampleImage(src image.Image, area image.Rectangle) color.RGBA {
	var r, g, b, count uint32
	for y := area.Min.Y; y < area.Max.Y; y += (area.Dy() + 3) / 4 {
		for x := area.Min.X; x < area.Max.X; x += (area.Dx() + 3) / 4 {
			cr, cg, cb, a := src.At(x, y).RGBA()
			r += cr + (65535 - a)
			g += cg + (65535 - a)
			b += cb + (65535 - a)
			count++
		}
	}
	return color.RGBA{R: uint8(r / count >> 8), G: uint8(g / count >> 8), B: uint8(b / count >> 8), A: 255}
}
