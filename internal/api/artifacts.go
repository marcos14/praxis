package api

import (
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
)

func (s *Server) artifacts(w http.ResponseWriter, r *http.Request) {
	var run core.Run
	if err := s.Store.Get("run", r.PathValue("id"), &run); err != nil {
		http.NotFound(w, r)
		return
	}
	root := filepath.Join(s.Engine.Root, "runs", run.ID, "output")
	type artifact struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		URL  string `json:"url"`
	}
	out := []artifact{}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if len(out) >= 100 {
			return fs.SkipAll
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if _, err = security.SafeFile(root, rel); err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		out = append(out, artifact{Name: rel, Size: info.Size(), URL: "/api/v1/runs/" + run.ID + "/artifacts/" + url.PathEscape(rel)})
		return nil
	})
	respond(w, 200, out)
}
func (s *Server) artifact(w http.ResponseWriter, r *http.Request) {
	var run core.Run
	if err := s.Store.Get("run", r.PathValue("id"), &run); err != nil {
		http.NotFound(w, r)
		return
	}
	root := filepath.Join(s.Engine.Root, "runs", run.ID, "output")
	file, err := security.SafeFile(root, r.PathValue("path"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(file)}))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, file)
}
