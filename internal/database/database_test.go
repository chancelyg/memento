package database

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenPreservesExistingDatabase(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE otp SET step=123"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	if duplicate, err := Open(dir, true); err == nil {
		duplicate.Close()
		t.Fatal("overwrote existing database")
	}
	db, err = Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var step int
	if err = db.QueryRow("SELECT step FROM otp").Scan(&step); err != nil || step != 123 {
		t.Fatal("lost OTP state")
	}
	if _, err = db.Exec("PRAGMA user_version=201"); err != nil {
		t.Fatal(err)
	}
	if future, err := Open(dir, false); err == nil {
		future.Close()
		t.Fatal("opened unsupported schema")
	}
}

func TestMigrateBacksUpFirst(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE otp SET step=7"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	defer func() { migrations = nil }()

	// A failing step rolls back and leaves version 1 in place.
	migrations = []string{"ALTER TABLE otp ADD COLUMN note TEXT; SELECT * FROM missing"}
	if db, err = Open(dir, false); err == nil {
		db.Close()
		t.Fatal("broken migration accepted")
	}
	migrations = nil
	db, err = Open(dir, false)
	if err != nil {
		t.Fatal("original not intact:", err)
	}
	db.Close()

	migrations = []string{"ALTER TABLE otp ADD COLUMN note TEXT NOT NULL DEFAULT 'x'"}
	db, err = Open(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	var note string
	var version int
	if err = db.QueryRow("SELECT note FROM otp").Scan(&note); err != nil || note != "x" {
		t.Fatal("migration not applied", err)
	}
	db.QueryRow("PRAGMA user_version").Scan(&version)
	db.Close()
	if version != 2 {
		t.Fatalf("version %d", version)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, File+".v1-*.bak"))
	if len(backups) != 1 {
		t.Fatalf("backups: %v", backups)
	}
	for _, b := range backups {
		info, err := os.Stat(b)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("backup permissions", err)
		}
	}
	old, err := sql.Open("sqlite", "file:"+backups[len(backups)-1]+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	var step int
	if err = old.QueryRow("SELECT step FROM otp").Scan(&step); err != nil || step != 7 {
		t.Fatal("backup is not the pre-migration database", err)
	}
	if err = old.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Fatal("backup version", version)
	}

	// The older program refuses the upgraded database.
	migrations = nil
	if db, err = Open(dir, false); err == nil {
		db.Close()
		t.Fatal("older program opened newer database")
	}
}
