package main

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
  token TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS items (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  needed INTEGER NOT NULL CHECK (needed IN (0,1)),
  updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS items_user ON items(user_id, needed, updated_at DESC);
`

type Item struct {
	ID     int64
	Name   string
	Needed bool
}

type DB struct{ *sql.DB }

func openDB(path string) (*DB, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{db}, nil
}

// backup は稼働中でも一貫した DB のスナップショットを w に書き出す。
// VACUUM INTO で一時ファイルに書き出してから、それを w にコピーする。
func (db *DB) backup(w io.Writer) error {
	dir, err := os.MkdirTemp("", "buylist-backup")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "backup.db")
	if _, err := db.Exec(`VACUUM INTO ?`, path); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

func (db *DB) createUser(name, hash string) (int64, error) {
	res, err := db.Exec(`INSERT INTO users(name, password_hash) VALUES(?, ?)`, name, hash)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (db *DB) userByName(name string) (id int64, hash string, err error) {
	err = db.QueryRow(`SELECT id, password_hash FROM users WHERE name = ?`, name).Scan(&id, &hash)
	return
}

func (db *DB) createSession(token string, userID int64, expires time.Time) error {
	_, err := db.Exec(`INSERT INTO sessions(token, user_id, expires_at) VALUES(?, ?, ?)`, token, userID, expires.Unix())
	return err
}

func (db *DB) sessionUser(token string) (int64, error) {
	var id int64
	err := db.QueryRow(`SELECT user_id FROM sessions WHERE token = ? AND expires_at > ?`, token, time.Now().Unix()).Scan(&id)
	return id, err
}

func (db *DB) deleteSession(token string) error {
	_, err := db.Exec(`DELETE FROM sessions WHERE token = ?`, token)
	return err
}

func (db *DB) deleteExpiredSessions() error {
	_, err := db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, time.Now().Unix())
	return err
}

func (db *DB) items(userID int64) ([]Item, error) {
	rows, err := db.Query(`SELECT id, name, needed FROM items WHERE user_id = ? ORDER BY updated_at DESC, id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Name, &it.Needed); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

func (db *DB) addItem(userID int64, name string) error {
	_, err := db.Exec(`INSERT INTO items(user_id, name, needed, updated_at) VALUES(?, ?, 1, ?)`, userID, name, time.Now().UnixNano())
	return err
}

// setNeeded と deleteItem は user_id で絞るので、他人のアイテムは対象にならない。
// 対象が見つかったかどうかを返す。
func (db *DB) setNeeded(userID, id int64, needed bool) (bool, error) {
	res, err := db.Exec(`UPDATE items SET needed = ?, updated_at = ? WHERE id = ? AND user_id = ?`, needed, time.Now().UnixNano(), id, userID)
	return affected(res, err)
}

func (db *DB) deleteItem(userID, id int64) (bool, error) {
	res, err := db.Exec(`DELETE FROM items WHERE id = ? AND user_id = ?`, id, userID)
	return affected(res, err)
}

func affected(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
