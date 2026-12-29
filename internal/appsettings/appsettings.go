// Package appsettings is the Marktrail v4.0 per-user app settings store.
//
// The tray app keeps its login password hash here, never inside a ledger
// (ledgers stay TS-compatible and human-owned):
//
//	%APPDATA%\marktrail\appsettings.json   (Windows)
//	~/.config/marktrail/appsettings.json   (elsewhere)
//
// MARKTRAIL_HOME overrides the base dir (same convention as the project
// registry). The file is written with 0600 permissions on POSIX-like
// systems; on Windows the ACL is inherited from %APPDATA%.
package appsettings

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Settings is the on-disk appsettings.json content.
type Settings struct {
	Version        int    `json:"version"`
	PasswordHash   string `json:"passwordHash,omitempty"`
	PasswordSalt   string `json:"passwordSalt,omitempty"`
	TrayEnabled    bool   `json:"trayEnabled"`
	LoginDisabled  bool   `json:"loginDisabled,omitempty"`
	Port           int    `json:"port"`
	LastProject    string `json:"lastProject,omitempty"`
	// ShortcutVersion records which Marktrail version last registered the
	// Desktop / Start Menu shortcuts (v4.7: the cmd.exe /c wrapping). The
	// tray re-registers when this differs from its own version, so a first
	// deployment always ends with working shortcuts.
	ShortcutVersion string `json:"shortcutVersion,omitempty"`
}

const settingsVersion = 1

// DefaultPort is the fallback localhost port when appsettings has none.
const DefaultPort = 8730

func baseDir() (string, error) {
	if v := os.Getenv("MARKTRAIL_HOME"); v != "" {
		return v, nil
	}
	if v := os.Getenv("APPDATA"); v != "" {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}

// Path returns the appsettings.json location.
func Path() (string, error) {
	base, err := baseDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "marktrail", "appsettings.json"), nil
}

// Load reads the settings, returning defaults when the file is missing.
func Load() (*Settings, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return &Settings{Version: settingsVersion, TrayEnabled: true, Port: DefaultPort}, nil
		}
		return nil, err
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("corrupt appsettings %s: %w", p, err)
	}
	if s.Version == 0 {
		s.Version = settingsVersion
	}
	if s.Port == 0 {
		s.Port = DefaultPort
	}
	return &s, nil
}

// Save writes the settings atomically.
func Save(s *Settings) error {
	p, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	s.Version = settingsVersion
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// HashPassword returns (hash, salt) hex strings for a password.
func HashPassword(password string) (hash, salt string, err error) {
	if password == "" {
		return "", "", fmt.Errorf("password cannot be empty")
	}
	sb := make([]byte, 16)
	if _, err := rand.Read(sb); err != nil {
		return "", "", err
	}
	salt = hex.EncodeToString(sb)
	sum := sha256.Sum256([]byte(salt + ":" + password))
	return hex.EncodeToString(sum[:]), salt, nil
}

// VerifyPassword reports whether the password matches the stored hash.
func VerifyPassword(s *Settings, password string) bool {
	if s.PasswordHash == "" || s.PasswordSalt == "" {
		return false
	}
	sum := sha256.Sum256([]byte(s.PasswordSalt + ":" + password))
	got := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.PasswordHash)) == 1
}

// HasPassword reports whether a login password is configured.
func (s *Settings) HasPassword() bool {
	return strings.TrimSpace(s.PasswordHash) != "" && strings.TrimSpace(s.PasswordSalt) != ""
}