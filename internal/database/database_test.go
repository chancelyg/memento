package database

import "testing"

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
