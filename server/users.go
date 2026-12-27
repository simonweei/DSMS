package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const userSchema = `
CREATE TABLE IF NOT EXISTS users (
 id INTEGER PRIMARY KEY,
 username TEXT NOT NULL UNIQUE,
 role TEXT NOT NULL CHECK(role IN ('admin','editor','publisher')),
 enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0,1)),
 salt BLOB NOT NULL,
 password_hash BLOB NOT NULL,
 session_version INTEGER NOT NULL DEFAULT 1
);
`

type userAccount struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	Enabled  bool   `json:"enabled"`
}

func normalizeUsername(value string) (string, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	return value, utf8.ValidString(value) && utf8.RuneCountInString(value) >= 1 &&
		utf8.RuneCountInString(value) <= 64 &&
		strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) < 0
}

func validPassword(password string) bool {
	return utf8.ValidString(password) && utf8.RuneCountInString(password) >= 6 && len(password) <= 256
}

func passwordHash(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, 600000, 32)
}

func passwordRecord(password string) (salt, hash []byte, err error) {
	salt = make([]byte, 16)
	rand.Read(salt)
	hash, err = passwordHash(password, salt)
	return
}

func bootstrapUsers(ctx context.Context, db *sql.DB, username, password string) error {
	var initialized bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users)").Scan(&initialized); err != nil {
		return err
	}
	if initialized {
		return nil
	}
	username, valid := normalizeUsername(username)
	if !valid || !validPassword(password) {
		return errors.New("initial administrator requires a username and password of at least six characters")
	}
	salt, hash, err := passwordRecord(password)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
 INSERT INTO users(username,role,salt,password_hash)
 SELECT ?,'admin',?,? WHERE NOT EXISTS(SELECT 1 FROM users)`, username, salt, hash)
	return err
}

func (s service) listUsers(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, manageUsers) {
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT id,username,role,enabled FROM users ORDER BY id")
	if err != nil {
		http.Error(w, "无法读取用户", 503)
		return
	}
	defer rows.Close()
	items := make([]userAccount, 0)
	for rows.Next() {
		var user userAccount
		if err = rows.Scan(&user.ID, &user.Username, &user.Role, &user.Enabled); err != nil {
			http.Error(w, "无法读取用户", 503)
			return
		}
		items = append(items, user)
	}
	if rows.Err() != nil {
		http.Error(w, "无法读取用户", 503)
		return
	}
	respond(w, 200, items)
}

func (s service) createUser(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, manageUsers) {
		return
	}
	var input struct{ Username, Password, Role string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil {
		http.Error(w, "用户信息无效", 400)
		return
	}
	name, valid := normalizeUsername(input.Username)
	if !valid || !validPassword(input.Password) || (input.Role != "admin" && input.Role != "editor" && input.Role != "publisher") {
		http.Error(w, "用户名或角色无效，密码至少需要 6 个字符且最多 256 字节", 400)
		return
	}
	salt, hash, err := passwordRecord(input.Password)
	if err != nil {
		http.Error(w, "无法保存密码", 503)
		return
	}
	result := userAccount{Username: name, Role: input.Role, Enabled: true}
	err = s.db.QueryRowContext(r.Context(), `
 INSERT INTO users(username,role,salt,password_hash) VALUES (?,?,?,?)
 ON CONFLICT(username) DO NOTHING RETURNING id`, name, input.Role, salt, hash).Scan(&result.ID)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "用户名已存在", 409)
		return
	}
	if err != nil {
		http.Error(w, "无法新增用户", 503)
		return
	}
	respond(w, 201, result)
}

func accountID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, errors.New("invalid user id")
	}
	return id, nil
}

func (s service) disableUser(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, manageUsers) {
		return
	}
	id, err := accountID(r)
	if err != nil {
		http.Error(w, "用户编号无效", 400)
		return
	}
	var changed int64
	err = s.db.QueryRowContext(r.Context(), `
 UPDATE users SET enabled=0,session_version=session_version+1
 WHERE id=? AND enabled=1 AND (role<>'admin' OR EXISTS(
 SELECT 1 FROM users AS other WHERE other.id<>? AND other.enabled=1 AND other.role='admin'
 )) RETURNING id`, id, id).Scan(&changed)
	if errors.Is(err, sql.ErrNoRows) {
		var enabled bool
		err = s.db.QueryRowContext(r.Context(), "SELECT enabled FROM users WHERE id=?", id).Scan(&enabled)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "用户不存在", 404)
			return
		}
		if err == nil && !enabled {
			w.WriteHeader(204)
			return
		}
		if err == nil {
			http.Error(w, "至少保留一个启用的管理员", 409)
			return
		}
	}
	if err != nil {
		http.Error(w, "无法停用用户", 503)
		return
	}
	w.WriteHeader(204)
}

func (s service) resetPassword(w http.ResponseWriter, r *http.Request) {
	if !s.requirePermission(w, r, manageUsers) {
		return
	}
	id, err := accountID(r)
	if err != nil {
		http.Error(w, "用户编号无效", 400)
		return
	}
	var input struct{ Password string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&input) != nil || !validPassword(input.Password) {
		http.Error(w, "密码至少需要 6 个字符且最多 256 字节", 400)
		return
	}
	salt, hash, err := passwordRecord(input.Password)
	if err != nil {
		http.Error(w, "无法保存密码", 503)
		return
	}
	var changed int64
	err = s.db.QueryRowContext(r.Context(), `
 UPDATE users SET salt=?,password_hash=?,session_version=session_version+1
 WHERE id=? AND enabled=1 RETURNING id`, salt, hash, id).Scan(&changed)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "找不到启用的用户", 404)
		return
	}
	if err != nil {
		http.Error(w, "无法重置密码", 503)
		return
	}
	w.WriteHeader(204)
}
