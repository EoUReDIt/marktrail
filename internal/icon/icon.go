// Package icon holds the Marktrail tray icon (multi-size .ico, embedded).
//
// The icon is designed in Elyx at design/icon/icon.elyx and rendered to PNG
// at 16, 32, 48 and 256 px. gen.go (run with: go run gen.go) packs those PNGs
// into a valid .ico (ICONDIR + ICONDIRENTRYs + PNG payloads). The bytes are
// committed via go:embed.
package icon

import _ "embed"

// Data is the raw .ico bytes used by the tray.
//
//go:embed marktrail.ico
var Data []byte
