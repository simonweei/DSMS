package main

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

var coverSlots = make(chan struct{}, 1)

func (s service) serveVideoCover(w http.ResponseWriter, r *http.Request, digest string, body []byte, onDisk bool) {
	dir := filepath.Join(s.mediaDir, ".covers")
	cover := filepath.Join(dir, digest+".jpg")
	if _, err := os.Stat(cover); err != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := s.generateVideoCover(ctx, dir, cover, digest, body, onDisk); err != nil {
			http.Error(w, "video cover unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, cover)
}

func (s service) generateVideoCover(ctx context.Context, dir, cover, digest string, body []byte, onDisk bool) error {
	select {
	case coverSlots <- struct{}{}:
		defer func() { <-coverSlots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if _, err := os.Stat(cover); err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	source := filepath.Join(s.mediaDir, digest)
	if !onDisk {
		input, err := os.CreateTemp(dir, "source-*.mp4")
		if err != nil {
			return err
		}
		source = input.Name()
		defer os.Remove(source)
		_, writeErr := input.Write(body)
		closeErr := input.Close()
		if writeErr != nil {
			return writeErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	output, err := os.CreateTemp(dir, "cover-*.jpg")
	if err != nil {
		return err
	}
	defer os.Remove(output.Name())
	if err := output.Close(); err != nil {
		return err
	}
	ffmpeg := os.Getenv("SIGNAGE_FFMPEG")
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-loglevel", "error", "-y",
		"-protocol_whitelist", "file", "-threads", "1", "-f", "mov", "-i", source,
		"-map", "0:V:0", "-an", "-sn", "-frames:v", "1", "-filter_threads", "1",
		"-vf", "scale=640:640:force_original_aspect_ratio=decrease", "-c:v", "mjpeg",
		"-threads", "1", "-update", "1", output.Name())
	if err := cmd.Run(); err != nil {
		return err
	}
	return os.Rename(output.Name(), cover)
}
