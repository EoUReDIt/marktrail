package appsettings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHashAndVerifyPassword(t *testing.T) {
	hash, salt, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	s := &Settings{PasswordHash: hash, PasswordSalt: salt}
	if !VerifyPassword(s, "correct horse battery staple") {
		t.Error("VerifyPassword rejected the correct password")
	}
	if VerifyPassword(s, "wrong password") {
		t.Error("VerifyPassword accepted a wrong password")
	}
}

func TestHashPasswordEmpty(t *testing.T) {
	if _, _, err := HashPassword(""); err == nil {
		t.Error("HashPassword accepted an empty password")
	}
}

func TestHasPassword(t *testing.T) {
	s := &Settings{}
	if s.HasPassword() {
		t.Error("empty settings should not have a password")
	}
	s.PasswordHash = "abc"
	s.PasswordSalt = "def"
	if !s.HasPassword() {
		t.Error("settings with hash+salt should have a password")
	}
}

func TestLoadSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", dir)

	s := &Settings{Port: 9100, TrayEnabled: true, LastProject: "demo"}
	if err := Save(s); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Port != 9100 || got.LastProject != "demo" {
		t.Errorf("round-trip mismatch: %+v", got)
	}

	// File should exist under MARKTRAIL_HOME/marktrail/appsettings.json.
	p, _ := Path()
	if filepath.Base(p) != "appsettings.json" {
		t.Errorf("unexpected settings path: %s", p)
	}
	if _, err := os.Stat(p); err != nil {
		t.Errorf("settings file not written: %v", err)
	}
}