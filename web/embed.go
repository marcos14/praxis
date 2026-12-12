package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed index.html app.js app.css sw.js manifest.json img/*.png
var assets embed.FS

func Handler() http.Handler {
	files, _ := fs.Sub(assets, ".")
	static := http.FileServer(http.FS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		// The service worker and the manifest are checked again on each visit: a new version of the
		// controller reaches the installed app without waiting for a cache to expire.
		case "/sw.js":
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		case "/manifest.json":
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		static.ServeHTTP(w, r)
	})
}
