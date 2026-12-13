package api

import (
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// imageTypes are the evidence files the panel may show in place (screenshots). Only raster
// formats: an SVG can carry script.
var imageTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

func (s *Server) artifacts(w http.ResponseWriter, r *http.Request) {
	var run core.Run
	if err := s.Store.Get("run", r.PathValue("id"), &run); err != nil {
		http.NotFound(w, r)
		return
	} else if !s.runReadable(r, run) {
		http.NotFound(w, r)
		return
	}
	root := filepath.Join(s.Engine.Root, "runs", run.ID, "output")
	type artifact struct {
		Name  string `json:"name"`
		Size  int64  `json:"size"`
		URL   string `json:"url"`
		Image bool   `json:"image,omitempty"` // shown in place with ?inline=1
	}
	out := []artifact{}
	seen := map[string]bool{}
	appendFile := func(rel string) {
		if seen[rel] || len(out) >= 500 {
			return
		}
		file, err := security.SafeFile(root, rel)
		if err != nil {
			return
		}
		info, err := os.Stat(file)
		if err != nil {
			return
		}
		seen[rel] = true
		out = append(out, artifact{Name: rel, Size: info.Size(), URL: "/api/v1/runs/" + run.ID + "/artifacts/" + url.PathEscape(rel), Image: imageTypes[strings.ToLower(filepath.Ext(rel))] != ""})
	}
	// Keep the controller's complete case results reachable even when screenshots
	// from earlier checks exhaust the bounded artifact listing.
	for _, check := range run.Checks {
		if check.CaseResults == nil || check.CaseResults.ReportState != "valid" {
			continue
		}
		for _, rel := range check.CaseResults.Evidence {
			if path.Base(rel) == runner.CaseNormalized {
				appendFile(rel)
			}
		}
	}
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if len(out) >= 500 {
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
		appendFile(rel)
		return nil
	})
	respond(w, 200, out)
}
func (s *Server) artifact(w http.ResponseWriter, r *http.Request) {
	var run core.Run
	if err := s.Store.Get("run", r.PathValue("id"), &run); err != nil {
		http.NotFound(w, r)
		return
	} else if !s.runReadable(r, run) {
		http.NotFound(w, r)
		return
	}
	root := filepath.Join(s.Engine.Root, "runs", run.ID, "output")
	file, err := security.SafeFile(root, r.PathValue("path"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// Everything is a download, except a screenshot asked for in place: its type comes from
	// the extension and the browser does not sniff (nosniff), so nothing else renders.
	disposition, kind := "attachment", "application/octet-stream"
	if image := imageTypes[strings.ToLower(filepath.Ext(file))]; image != "" && r.URL.Query().Get("inline") == "1" {
		disposition, kind = "inline", image
		if run.FinishedAt != "" {
			// The artifacts of a finished run do not change: the page of the demand, redrawn every
			// few seconds, does not download the screens of the proposal again each time.
			w.Header().Set("Cache-Control", "private, max-age=3600")
		}
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": filepath.Base(file)}))
	w.Header().Set("Content-Type", kind)
	http.ServeFile(w, r, file)
}
