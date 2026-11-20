package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed index.html app.js app.css
var assets embed.FS

func Handler() http.Handler {
	files, _ := fs.Sub(assets, ".")
	return http.FileServer(http.FS(files))
}
