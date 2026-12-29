// Embedded web assets for the v4.18 terminal-in-UI feature.
//
// The SPA (index.html) is a single self-contained file; the terminal console
// (A3, CHG-043) additionally needs xterm.js and its Attach/Fit addons. Those are
// vendored as prebuilt static UMD bundles under static/ so the whole UI still
// ships inside the single Go binary — no npm, no build step, no network at
// runtime (the single-binary rule). They are served at /static/* by handleStatic.
//
// Vendored assets (all MIT, @xterm scope, xterm.js v6.0.0):
//   static/xterm.js         @xterm/xterm@6.0.0        lib/xterm.js   (global Terminal)
//   static/xterm.css        @xterm/xterm@6.0.0        css/xterm.css
//   static/addon-attach.js  @xterm/addon-attach@0.12.0 lib/addon-attach.js (global AttachAddon)
//   static/addon-fit.js     @xterm/addon-fit@0.11.0   lib/addon-fit.js     (global FitAddon)
package server

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed index.html
var indexHTML string

//go:embed static
var staticFS embed.FS

// handleStatic serves the vendored web assets under /static/. It is mounted on a
// sub-filesystem rooted at static/ so /static/xterm.js maps to the embedded
// file. Content types come from the file extensions (http.ServeFileSniff /
// mime.TypeByExtension), so .js and .css are served with the right headers.
func handleStatic(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	http.FileServer(http.FS(sub)).ServeHTTP(w, r)
}