package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "modernc.org/sqlite"
)

const maxVideoBytes = 1 << 30
const maxImageBytes = 32 << 20

const schema = `
CREATE TABLE IF NOT EXISTS assets (
 digest TEXT PRIMARY KEY, mime TEXT NOT NULL, body BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS asset_labels (
 digest TEXT PRIMARY KEY REFERENCES assets(digest),
 name TEXT NOT NULL,
 uploaded_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS asset_library_removals (
 digest TEXT PRIMARY KEY REFERENCES assets(digest)
);
CREATE TABLE IF NOT EXISTS asset_files (
 digest TEXT PRIMARY KEY REFERENCES assets(digest),
 size INTEGER NOT NULL CHECK(size > 0)
);
CREATE TABLE IF NOT EXISTS releases (
 revision INTEGER PRIMARY KEY AUTOINCREMENT,
 digest TEXT NOT NULL REFERENCES assets(digest),
 expires TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS release_playlist (
 revision INTEGER PRIMARY KEY REFERENCES releases(revision),
 loop INTEGER NOT NULL CHECK(loop IN (0,1))
);
CREATE TABLE IF NOT EXISTS release_items (
 revision INTEGER NOT NULL REFERENCES release_playlist(revision),
 position INTEGER NOT NULL,
 digest TEXT NOT NULL REFERENCES assets(digest),
 duration INTEGER NOT NULL,
 PRIMARY KEY(revision,position)
);
`

type service struct {
	db         *sql.DB
	mediaDir   string
	logins     *loginSessions
	playerPort int
}

func respond(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Print("response interrupted")
	}
}

func (s service) routes() http.Handler {
	mux := http.NewServeMux()
	if dashboard := os.Getenv("SIGNAGE_DASHBOARD"); dashboard != "" {
		files := http.StripPrefix("/admin/", http.FileServer(http.Dir(dashboard)))
		mux.HandleFunc("GET /admin/", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/admin/" || r.URL.Path == "/admin/index.html" {
				if r.URL.Query().Get("view") == "player" && s.playerPort != 0 {
					s.redirectToPlayer(w, r)
					return
				}
				w.Header().Set("Cache-Control", "no-cache")
			}
			files.ServeHTTP(w, r)
		})
	}
	if s.playerPort != 0 {
		mux.HandleFunc("GET /player/", s.redirectToPlayer)
	}
	s.registerDeviceRoutes(mux)
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("GET /api/v1/auth/session", s.currentSession)
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.HandleFunc("GET /api/v1/users", s.listUsers)
	mux.HandleFunc("GET /api/v1/operations", s.listOperations)
	mux.HandleFunc("POST /api/v1/users", s.createUser)
	mux.HandleFunc("POST /api/v1/users/{id}/disable", s.disableUser)
	mux.HandleFunc("POST /api/v1/users/{id}/password", s.resetPassword)
	mux.HandleFunc("GET /api/v1/devices", s.listDevices)
	mux.HandleFunc("POST /api/v1/devices/pairing", s.createPairing)
	mux.HandleFunc("POST /api/v1/devices/{id}/revoke", s.revokeDevice)
	mux.HandleFunc("POST /api/v1/devices/{id}/stop", s.stopDevice)
	mux.HandleFunc("POST /api/v1/devices/{id}/resume", s.resumeDevice)
	mux.HandleFunc("PUT /api/v1/devices/{id}/display", s.updateDeviceDisplay)
	mux.HandleFunc("GET /api/v1/schedules/{id}", s.deviceSchedule)
	mux.HandleFunc("PUT /api/v1/schedules/{id}", s.deviceSchedule)
	mux.HandleFunc("POST /api/v1/assets", s.upload)
	mux.HandleFunc("GET /api/v1/assets", s.listAssets)
	mux.HandleFunc("GET /api/v1/assets/{digest}/thumbnail", s.assetThumbnail)
	mux.HandleFunc("DELETE /api/v1/assets/{digest}", s.removeAsset)
	mux.HandleFunc("GET /api/v1/programs", s.listDrafts)
	mux.HandleFunc("POST /api/v1/programs", s.createDraft)
	mux.HandleFunc("GET /api/v1/programs/{id}", s.getDraft)
	mux.HandleFunc("PUT /api/v1/programs/{id}", s.updateDraft)
	mux.HandleFunc("POST /api/v1/programs/{id}/publish", s.publishDraft)
	mux.HandleFunc("POST /api/v1/programs/{id}/targets", s.addTargets)
	mux.HandleFunc("DELETE /api/v1/programs/{id}/targets/{device}", s.removeTarget)
	mux.HandleFunc("GET /api/v1/devices/events", s.readEvents)
	mux.HandleFunc("GET /api/v1/devices/status", s.readStatus)
	mux.HandleFunc("GET /api/v1/devices/preview/{digest}", s.preview)
	return mux
}

func (s service) redirectToPlayer(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, fmt.Sprintf("http://127.0.0.1:%d/player/", s.playerPort), http.StatusFound)
}

func (s service) playerRoutes(directory string) http.Handler {
	mux := http.NewServeMux()
	s.registerDeviceRoutes(mux)
	if directory != "" {
		files := http.StripPrefix("/player/", http.FileServer(http.Dir(directory)))
		mux.HandleFunc("GET /player/", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/player/" || r.URL.Path == "/player/index.html" || r.URL.Path == "/player/player-sw.js" {
				w.Header().Set("Cache-Control", "no-cache")
			}
			files.ServeHTTP(w, r)
		})
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/player/", http.StatusFound)
		})
	}
	return mux
}

func (s service) registerDeviceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if err := s.db.PingContext(r.Context()); err != nil {
			respond(w, 503, map[string]string{"error": "database unavailable"})
			return
		}
		respond(w, 200, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("POST /api/v1/device/pair", s.redeemPairing)
	mux.HandleFunc("POST /api/v1/device/status", s.recordStatus)
	mux.HandleFunc("POST /api/v1/device/events", s.recordEvents)
	mux.HandleFunc("GET /api/v1/device/manifest", s.manifest)
	mux.HandleFunc("GET /api/v1/device/assets/{digest}", s.download)
}

func (s service) upload(w http.ResponseWriter, r *http.Request) {
	user, ok := s.authorizedAccount(w, r, editPrograms)
	if !ok {
		return
	}
	if r.ContentLength > maxVideoBytes {
		http.Error(w, "MP4 upload limit is 1 GiB", http.StatusRequestEntityTooLarge)
		return
	}
	name, err := uploadName(r.Header.Get("X-Signage-Filename"))
	if err != nil {
		http.Error(w, "invalid filename", 400)
		return
	}
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(time.Now().Add(30 * time.Minute))
	_ = controller.SetWriteDeadline(time.Now().Add(31 * time.Minute))
	buffered := bufio.NewReaderSize(r.Body, 512)
	head, err := buffered.Peek(512)
	if err != nil && !errors.Is(err, io.EOF) {
		http.Error(w, "failed to read upload", http.StatusBadRequest)
		return
	}
	mime := http.DetectContentType(head)
	switch mime {
	case "video/mp4":
		s.uploadVideo(w, r, buffered, mime, name, user)
	case "image/jpeg", "image/png":
		if r.ContentLength > maxImageBytes {
			http.Error(w, "image upload limit is 32 MiB", http.StatusRequestEntityTooLarge)
			return
		}
		body, err := io.ReadAll(io.LimitReader(buffered, maxImageBytes+1))
		if err != nil {
			http.Error(w, "failed to read upload", http.StatusBadRequest)
			return
		}
		if len(body) > maxImageBytes {
			http.Error(w, "image upload limit is 32 MiB", http.StatusRequestEntityTooLarge)
			return
		}
		sum := sha256.Sum256(body)
		digest := hex.EncodeToString(sum[:])
		if err := s.saveUpload(r.Context(), user, digest, mime, name, body, 0); err != nil {
			http.Error(w, "asset storage failed", 503)
			return
		}
		respond(w, 201, map[string]string{"digest": digest, "mime": mime})
	default:
		http.Error(w, "unsupported media", 415)
	}
}

func (s service) uploadVideo(w http.ResponseWriter, r *http.Request, input io.Reader, mime, name string, user userAccount) {
	part, err := os.CreateTemp(s.mediaDir, ".upload-*")
	if err != nil {
		http.Error(w, "video storage unavailable", 503)
		return
	}
	defer os.Remove(part.Name())
	defer part.Close()

	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(part, hash), io.LimitReader(input, maxVideoBytes+1))
	if err != nil {
		http.Error(w, "video transfer interrupted", 503)
		return
	}
	if size > maxVideoBytes {
		http.Error(w, "MP4 upload limit is 1 GiB", http.StatusRequestEntityTooLarge)
		return
	}
	if err = part.Sync(); err != nil {
		http.Error(w, "video storage failed", 503)
		return
	}
	if err = part.Close(); err != nil {
		http.Error(w, "video storage failed", 503)
		return
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	target := filepath.Join(s.mediaDir, digest)
	if err = os.Link(part.Name(), target); err != nil && !errors.Is(err, os.ErrExist) {
		http.Error(w, "video storage failed", 503)
		return
	}
	if err := s.saveUpload(r.Context(), user, digest, mime, name, []byte{}, size); err != nil {
		http.Error(w, "video metadata storage failed", 503)
		return
	}
	respond(w, 201, map[string]string{"digest": digest, "mime": mime})
}

func (s service) manifest(w http.ResponseWriter, r *http.Request) {
	deviceID, ok := s.deviceIdentity(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var revision, stopID, revisionFloor int64
	var expires string
	var rotation int
	var scheduled bool
	err := s.db.QueryRowContext(r.Context(), `
	SELECT COALESCE(r.revision,0),COALESCE(r.expires,''),COALESCE(v.rotation,0),
	 COALESCE(ds.id,0),COALESCE(ds.revision_floor,0),
	 EXISTS(SELECT 1 FROM schedule_slots WHERE plan_revision=r.revision)
	FROM fleet_devices d LEFT JOIN device_display v ON v.device_id=d.id
	LEFT JOIN device_stops ds ON ds.device_id=d.id AND ds.resumed_at IS NULL
	LEFT JOIN releases r ON r.revision=(SELECT max(revision) FROM device_releases WHERE device_id=d.id)
	WHERE d.id=?`, deviceID).Scan(&revision, &expires, &rotation, &stopID, &revisionFloor, &scheduled)
	if err != nil {
		http.Error(w, "manifest unavailable", 503)
		return
	}
	w.Header().Set("X-Display-Rotation", strconv.Itoa(rotation))
	if stopID != 0 {
		respond(w, 200, map[string]any{"schema_version": 2, "stopped": true, "stop_id": stopID,
			"revision_floor": revisionFloor, "fallback": "builtin_neutral"})
		return
	}
	if revision == 0 {
		w.WriteHeader(204)
		return
	}
	if scheduled && r.URL.Query().Get("schedule") != "1" {
		http.Error(w, "scheduled playback requires an updated player", 426)
		return
	}
	etag := fmt.Sprintf("\"%d\"", revision)
	w.Header().Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(304)
		return
	}
	if scheduled {
		s.writeScheduleManifest(w, r, revision)
		return
	}
	items, loop, err := s.readPlaylist(r.Context(), revision)
	if err != nil {
		http.Error(w, "playlist unavailable", 503)
		return
	}
	respond(w, 200, map[string]any{"schema_version": 2, "revision": revision, "valid_until": expires,
		"fallback": "builtin_neutral", "items": items, "loop": loop})
}

func (s service) download(w http.ResponseWriter, r *http.Request) {
	deviceID, ok := s.deviceIdentity(r)
	if !ok {
		http.Error(w, "unauthorized", 401)
		return
	}
	var mime, expiry string
	var body []byte
	var diskSize sql.NullInt64
	digest := r.PathValue("digest")
	err := s.db.QueryRowContext(r.Context(), `
 SELECT mime,expires,CASE WHEN f.size IS NULL THEN a.body END,f.size
 FROM releases r JOIN release_items i USING(revision) JOIN assets a ON a.digest=i.digest LEFT JOIN asset_files f ON f.digest=a.digest
 WHERE a.digest=? AND (r.revision=(SELECT max(revision) FROM device_releases WHERE device_id=?)
 OR r.revision IN (SELECT revision FROM device_schedule_slots WHERE device_id=?))
 AND NOT EXISTS(SELECT 1 FROM device_stops WHERE device_id=? AND resumed_at IS NULL)
 ORDER BY r.revision DESC LIMIT 1`, digest, deviceID, deviceID, deviceID).Scan(&mime, &expiry, &body, &diskSize)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "asset unavailable", 503)
		return
	}
	expires, err := time.Parse(time.RFC3339Nano, expiry)
	if err != nil || !time.Now().Before(expires) {
		http.NotFound(w, r)
		return
	}
	s.serveAsset(w, r, digest, mime, body, diskSize)
}

func (s service) serveAsset(w http.ResponseWriter, r *http.Request, digest, mime string, body []byte, diskSize sql.NullInt64) {
	var data io.ReadSeeker = bytes.NewReader(body)
	if diskSize.Valid {
		file, openErr := os.Open(filepath.Join(s.mediaDir, digest))
		if openErr != nil {
			http.Error(w, "video file unavailable", 503)
			return
		}
		defer file.Close()
		stat, statErr := file.Stat()
		if statErr != nil || stat.Size() != diskSize.Int64 {
			http.Error(w, "video file unavailable", 503)
			return
		}
		data = file
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Minute))
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("ETag", fmt.Sprintf("\"%s\"", digest))
	http.ServeContent(w, r, digest, time.Time{}, data)
}

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	var mode string
	err = db.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode)
	if err == nil && mode != "wal" {
		err = fmt.Errorf("unexpected journal mode %s", mode)
	}
	if err == nil {
		_, err = db.Exec("PRAGMA foreign_keys=ON; PRAGMA synchronous=FULL; PRAGMA busy_timeout=5000;" + schema + fleetSchema + draftSchema + userSchema + stopSchema + operationSchema + scheduleSchema)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func main() {
	dir := os.Getenv("SIGNAGE_DATA")
	if dir == "" {
		dir = "data"
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		log.Fatal(err)
	}
	mediaDir := filepath.Join(dir, "media")
	if err := os.MkdirAll(mediaDir, 0700); err != nil {
		log.Fatal(err)
	}
	db, err := openDB(filepath.Join(dir, "signage.sqlite"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	if err := bootstrapUsers(context.Background(), db, os.Getenv("SIGNAGE_ADMIN_USERNAME"), os.Getenv("SIGNAGE_ADMIN_PASSWORD")); err != nil {
		log.Fatal(err)
	}
	port := configuredPort("SIGNAGE_PORT", 8080)
	playerPort := configuredPort("SIGNAGE_PLAYER_PORT", 8090)
	if port == playerPort {
		log.Fatal("management and player ports must be different")
	}
	playerDirectory := os.Getenv("SIGNAGE_PLAYER")
	if dashboard := os.Getenv("SIGNAGE_DASHBOARD"); playerDirectory == "" && dashboard != "" {
		playerDirectory = filepath.Join(filepath.Dir(filepath.Clean(dashboard)), "player")
	}
	service := service{db: db, mediaDir: mediaDir, logins: newLoginSessions(), playerPort: playerPort}
	admin := localServer(port, service.routes())
	player := localServer(playerPort, service.playerRoutes(playerDirectory))
	adminListener, err := net.Listen("tcp", admin.Addr)
	if err != nil {
		log.Fatal(err)
	}
	defer adminListener.Close()
	playerListener, err := net.Listen("tcp", player.Addr)
	if err != nil {
		log.Fatal(err)
	}
	defer playerListener.Close()
	log.Printf("management listening on %s, player listening on %s", admin.Addr, player.Addr)
	serverErrors := make(chan error, 2)
	go func() { serverErrors <- admin.Serve(adminListener) }()
	go func() { serverErrors <- player.Serve(playerListener) }()
	if err := <-serverErrors; err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
		os.Exit(1)
	}
}

func configuredPort(name string, fallback int) int {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1024 || port > 65535 {
		log.Fatalf("%s must be between 1024 and 65535", name)
	}
	return port
}

func localServer(port int, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", port),
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 3 * time.Minute, WriteTimeout: 4 * time.Minute,
	}
}
