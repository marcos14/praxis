package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/attachment"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/security"
)

func prerequisiteProblem(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, http.StatusNotFound, errors.New("demanda não encontrada"))
	case errors.Is(err, engine.ErrForbidden):
		problem(w, http.StatusForbidden, errors.New("sem permissão para esta ação"))
	case errors.Is(err, engine.ErrPrerequisiteItem):
		problem(w, http.StatusBadRequest, err)
	case errors.Is(err, engine.ErrNoPrerequisites), errors.Is(err, engine.ErrPrerequisiteRevision), errors.Is(err, engine.ErrPrerequisiteInUse), errors.Is(err, engine.ErrPrerequisiteNotReady):
		problem(w, http.StatusConflict, err)
	default:
		problem(w, http.StatusInternalServerError, err)
	}
}

func (s *Server) prerequisites(w http.ResponseWriter, r *http.Request) {
	v, err := s.Engine.PrerequisiteContext(r.PathValue("id"))
	if err != nil {
		prerequisiteProblem(w, err)
		return
	}
	respond(w, http.StatusOK, v)
}

// A supplement answers explicit missing-file items. The original request attachment
// stays unchanged; only the engine can append this validated ZIP under its lock.
func (s *Server) appendPrerequisiteSupplement(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var current core.Demand
	if err := s.Store.Get("demand", id, &current); err != nil {
		prerequisiteProblem(w, err)
		return
	}
	if current.Status != core.PrerequisitesPending || current.Prerequisites == nil || current.Prerequisites.State != "pending" {
		prerequisiteProblem(w, engine.ErrNoPrerequisites)
		return
	}
	up, revision, itemIDs, ok := s.receivePrerequisiteSupplement(w, r)
	if !ok {
		return
	}
	defer up.discard()
	d, err := s.Engine.AppendPrerequisiteSupplement(id, revision, itemIDs, up.meta, actor(r), up.commit)
	if err != nil {
		prerequisiteProblem(w, err)
		return
	}
	respond(w, http.StatusOK, d)
}

func (s *Server) receivePrerequisiteSupplement(w http.ResponseWriter, r *http.Request) (*upload, int64, []string, bool) {
	lim := attachment.FromEnv()
	max := lim.MaxZip + 128<<10
	tooLarge := fmt.Errorf("o suplemento excede o limite (%s)", lim.Describe())
	if r.ContentLength > max {
		problem(w, http.StatusRequestEntityTooLarge, tooLarge)
		return nil, 0, nil, false
	}
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(transferTime(max)))
	rc.SetWriteDeadline(time.Now().Add(transferTime(max) + time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, max)
	mr, err := r.MultipartReader()
	if err != nil {
		problem(w, 400, errors.New("envie multipart/form-data com attachment (ZIP), revision e item_ids (lista JSON)"))
		return nil, 0, nil, false
	}
	var up *upload
	fields := map[string]string{}
	fail := func(status int, err error) (*upload, int64, []string, bool) {
		up.discard()
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			status, err = http.StatusRequestEntityTooLarge, tooLarge
		}
		problem(w, status, err)
		return nil, 0, nil, false
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			var big *http.MaxBytesError
			if errors.As(err, &big) {
				return fail(0, err)
			}
			return fail(400, errors.New("envio multipart inválido ou interrompido"))
		}
		name := part.FormName()
		_, duplicate := fields[name]
		switch {
		case name == "attachment" && up == nil:
			filename, err := attachment.CleanName(part.FileName())
			if err != nil {
				return fail(400, err)
			}
			up = &upload{meta: core.Attachment{Name: filename}}
			if err = s.save(part, up, lim); err != nil {
				if errors.Is(err, errTooLarge) {
					return fail(http.StatusRequestEntityTooLarge, tooLarge)
				}
				return fail(400, err)
			}
		case (name == "revision" || name == "item_ids") && !duplicate && part.FileName() == "":
			limit := int64(64 << 10)
			if name == "revision" {
				limit = 32
			}
			b, err := io.ReadAll(io.LimitReader(part, limit+1))
			if err != nil {
				return fail(400, err)
			}
			if int64(len(b)) > limit {
				return fail(400, errors.New("campo de texto grande demais"))
			}
			fields[name] = string(b)
		default:
			return fail(400, fmt.Errorf("campo inesperado ou repetido: %q (use attachment, revision e item_ids, uma vez cada)", name))
		}
	}
	if up == nil {
		return fail(400, errors.New("envie um ZIP com os arquivos solicitados no campo attachment"))
	}
	revision, err := strconv.ParseInt(strings.TrimSpace(fields["revision"]), 10, 64)
	if err != nil || revision <= 0 {
		return fail(400, errors.New("informe a revisão atual da pendência em revision"))
	}
	var itemIDs []string
	if err = json.Unmarshal([]byte(fields["item_ids"]), &itemIDs); err != nil || len(itemIDs) == 0 {
		return fail(400, errors.New("item_ids deve ser uma lista JSON com os itens de arquivo atendidos"))
	}
	meta, err := attachment.Inspect(up.tmp, lim)
	if err != nil {
		return fail(400, errors.New("suplemento recusado: "+err.Error()))
	}
	meta.Name = up.meta.Name
	up.meta = meta
	return up, revision, itemIDs, true
}

func (s *Server) recheckPrerequisites(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision int64  `json:"revision"`
		Text     string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Revision <= 0 {
		problem(w, 400, errors.New("informe a revisão atual da pendência"))
		return
	}
	text, err := core.CleanDecisionText(in.Text, false)
	if err != nil {
		problem(w, 400, err)
		return
	}
	d, err := s.Engine.Execute(r.Context(), engine.Action{Kind: core.ActRecheckPrerequisites, Demand: r.PathValue("id"), Revision: in.Revision, Text: text}, actor(r))
	if err != nil {
		prerequisiteProblem(w, err)
		return
	}
	respond(w, http.StatusOK, d)
}

// dismissPrerequisites: a person decides that items nobody can provide stop being
// asked for. The text is required; the coordinator never reaches this route.
func (s *Server) dismissPrerequisites(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision int64    `json:"revision"`
		ItemIDs  []string `json:"item_ids"`
		Text     string   `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Revision <= 0 {
		problem(w, 400, errors.New("informe a revisão atual da pendência"))
		return
	}
	if len(in.ItemIDs) == 0 {
		problem(w, 400, errors.New("informe em item_ids os itens dispensados"))
		return
	}
	text, err := core.CleanDecisionText(in.Text, true)
	if err != nil {
		problem(w, 400, err)
		return
	}
	d, err := s.Engine.DismissPrerequisites(r.PathValue("id"), in.Revision, in.ItemIDs, text, actor(r))
	if err != nil {
		prerequisiteProblem(w, err)
		return
	}
	respond(w, http.StatusOK, d)
}

func (s *Server) downloadPrerequisiteSupplement(w http.ResponseWriter, r *http.Request) {
	var d core.Demand
	if err := s.Store.Get("demand", r.PathValue("id"), &d); err != nil {
		prerequisiteProblem(w, err)
		return
	}
	var supplement *core.PrerequisiteSupplement
	for i := range d.Supplements {
		if d.Supplements[i].Attachment.ID == r.PathValue("supplementID") {
			supplement = &d.Supplements[i]
			break
		}
	}
	if supplement == nil {
		problem(w, 404, errors.New("suplemento não encontrado nesta demanda"))
		return
	}
	root := filepath.Join(s.Engine.Root, "attachments")
	rel, err := filepath.Rel(root, core.PrerequisiteSupplementPath(s.Engine.Root, d.ID, *supplement))
	if err == nil {
		rel, err = security.SafeFile(root, filepath.ToSlash(rel))
	}
	if err != nil {
		problem(w, 404, errors.New("arquivo do suplemento indisponível no controlador"))
		return
	}
	f, err := os.Open(rel)
	if err != nil {
		problem(w, 404, errors.New("arquivo do suplemento indisponível no controlador"))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		problem(w, 404, errors.New("arquivo do suplemento indisponível no controlador"))
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(transferTime(info.Size())))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": supplement.Attachment.Name}))
	w.Header().Set("Content-Type", "application/zip")
	http.ServeContent(w, r, "", info.ModTime(), f)
}
