package database

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"log"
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

// migrations[i] upgrades a database from version i+1 to i+2. Append a step
// whenever schema.sql changes, and raise its user_version to match. Steps run
// in one transaction with foreign keys on, so they cannot toggle that pragma.
var migrations = []string{
	// 2: API keys move to their own table, several per site, each with an
	// optional expiry. Keys from version 1 are not carried over.
	`CREATE TABLE api_keys(id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, prefix TEXT NOT NULL, digest TEXT NOT NULL UNIQUE, created INTEGER NOT NULL, expires INTEGER);
UPDATE config SET security=json_remove(security,'$.Keys');`,
	// 3: the site icon can be uploaded, like the homepage banner.
	`CREATE TABLE site_icon(id INTEGER PRIMARY KEY CHECK(id=1), revision TEXT NOT NULL, image BLOB NOT NULL);`,
	// 4: visitors may leave a website and a private email address.
	`ALTER TABLE comments ADD COLUMN site TEXT NOT NULL DEFAULT '';
ALTER TABLE comments ADD COLUMN email TEXT NOT NULL DEFAULT '';`,
	// 5: phrases, short excerpts and thoughts.
	`CREATE TABLE phrases(id INTEGER PRIMARY KEY AUTOINCREMENT, body TEXT NOT NULL, source TEXT NOT NULL, private INTEGER NOT NULL CHECK(private IN (0,1)), created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE INDEX phrase_date ON phrases(created_at DESC,id DESC);`,
}

// Version is the schema version this program reads and writes.
func Version() int { return 1 + len(migrations) }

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
	switch {
	case err != nil:
	case create && version != Version():
		err = fmt.Errorf("schema.sql is version %d, program expects %d", version, Version())
	case version > Version():
		err = fmt.Errorf("%s is schema version %d, newer than this program (%d): run a newer release, or restore the backup taken before the upgrade", p, version, Version())
	case version < 1:
		err = fmt.Errorf("%s: not a Memento database (version %d)", p, version)
	}
	if err == nil && !create {
		err = verify(db)
	}
	if err == nil && version < Version() {
		err = migrate(db, p, version)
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

// migrate copies the database next to itself, then upgrades it in one
// transaction. A failed step leaves the original untouched; a finished one
// can only be undone by restoring the copy.
func migrate(db *sql.DB, p string, from int) (err error) {
	backup := fmt.Sprintf("%s.v%d-%s.bak", p, from, time.Now().UTC().Format("20060102T150405.000Z"))
	f, err := os.OpenFile(backup, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	f.Close()
	defer func() {
		// Nothing changed, so the copy is redundant.
		if err != nil {
			os.Remove(backup)
		}
	}()
	if _, err = db.Exec("VACUUM INTO ?", backup); err != nil {
		return fmt.Errorf("backup before migration: %w", err)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for v := from; v < Version(); v++ {
		if _, err = tx.Exec(migrations[v-1]); err != nil {
			return fmt.Errorf("migrate to version %d: %w", v+1, err)
		}
	}
	if _, err = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", Version())); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	log.Printf("database upgraded from version %d to %d; previous copy: %s", from, Version(), backup)
	return nil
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
