package database

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

type Scanner interface{ Scan(...any) error }

func Stamp() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

// File is the database name inside the data directory.
const File = "memento.db"

// Exists reports whether dir already holds a database.
func Exists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, File))
	return err == nil
}

func Open(dir string, create bool) (*sql.DB, error) {
	p, err := filepath.Abs(filepath.Join(dir, File))
	if err != nil {
		return nil, err
	}
	if create {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		f, e := os.OpenFile(p, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, e
		}
		f.Close()
	}
	u := url.URL{Scheme: "file", Path: p}
	db, err := sql.Open("sqlite", u.String()+"?mode=rw&_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(6)
	if create {
		_, err = db.Exec("BEGIN IMMEDIATE;" + schema + "COMMIT;")
	}
	var version int
	if err == nil {
		err = db.QueryRow("PRAGMA user_version").Scan(&version)
	}
	if err == nil && version != 1 {
		err = fmt.Errorf("%s: unsupported database version %d", p, version)
	}
	if err == nil && !create {
		err = verify(db)
	}
	if err == nil {
		_, err = db.Exec("PRAGMA journal_mode=WAL")
	}

	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// verify refuses a damaged database instead of serving partial data.
func verify(db *sql.DB) error {
	var result string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("database integrity check failed: " + result)
	}
	rows, err := db.Query("PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("database foreign key check failed")
	}
	return rows.Err()
}
