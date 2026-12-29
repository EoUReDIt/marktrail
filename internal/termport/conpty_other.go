//go:build !windows

// Non-Windows stub for the ConPTY captured-session API (v4.18 A1).
//
// Marktrail is Windows-native (no WSL/Docker), so the ConPTY path only ever
// runs on Windows. This stub keeps the package compiling (and testable) on
// other platforms by returning ErrUnsupported, mirroring how creack/pty and
// charmbracelet/x/conpty both degrade off-Windows.
package termport

import (
	"errors"
	"io"
)

// ErrConptyUnsupported is returned by StartCaptured on non-Windows platforms.
var ErrConptyUnsupported = errors.New("conpty captured sessions are only supported on Windows")

// Session is the non-Windows stub of a captured terminal session. Every
// operation reports ErrConptyUnsupported.
type Session struct{}

// StartCaptured always fails on non-Windows with ErrConptyUnsupported.
func StartCaptured(dir, command string) (*Session, error) {
	return nil, ErrConptyUnsupported
}

// PID returns 0 on the stub (no process was started).
func (s *Session) PID() int { return 0 }

// Output returns a reader that always reports ErrConptyUnsupported.
func (s *Session) Output() *OutputReader { return &OutputReader{} }

// OutputReader is the non-Windows stub reader.
type OutputReader struct{}

// Read always reports ErrConptyUnsupported.
func (r *OutputReader) Read(p []byte) (int, error) { return 0, ErrConptyUnsupported }

// Close is a no-op on the stub.
func (r *OutputReader) Close() error { return nil }

// Write always reports ErrConptyUnsupported.
func (s *Session) Write(b []byte) (int, error) { return 0, ErrConptyUnsupported }

// Resize always reports ErrConptyUnsupported.
func (s *Session) Resize(cols, rows int) error { return ErrConptyUnsupported }

// Done returns a channel that is never closed on the stub.
func (s *Session) Done() <-chan struct{} { return make(chan struct{}) }

// Close is a no-op on the stub.
func (s *Session) Close() error { return nil }

// Kill is a no-op on the stub (no process tree to tear down).
func (s *Session) Kill() error { return nil }

// ensure io is referenced for clarity (the stub satisfies io.Reader/Writer).
var _ io.Reader = (*OutputReader)(nil)
var _ io.Writer = (*Session)(nil)