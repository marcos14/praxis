package api

import (
	"database/sql"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/attachment"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/engine"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The attachment of a demand is a zip kept in data/attachments/<demand>/<id>.zip.
// It arrives as multipart/form-data: on creation with the fields "demand" (the same
// JSON as POST /demands) and "attachment" (the file); on replacement with the
// field "attachment" only. Like the request, it changes only in the backlog.

// upload is a received and validated zip, still in the temporary folder.
type upload struct {
	tmp  string
	meta core.Attachment
}

func (u *upload) discard() {
	if u != nil && u.tmp != "" {
		os.Remove(u.tmp)
	}
}

// commit moves the zip to its final place.
func (u *upload) commit(dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	if err := os.Rename(u.tmp, dest); err != nil {
		return err
	}
	u.tmp = ""
	return nil
}

func multipartRequest(r *http.Request) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return media == "multipart/form-data"
}

// transferTime is how long an upload or download of n bytes may take: at least
// 64 KiB/s. The server's ReadTimeout and WriteTimeout (30 s) stay for other routes.
func transferTime(n int64) time.Duration {
	return time.Minute + time.Duration(n/(64<<10))*time.Second
}

// receive reads a multipart upload with the zip and, when demand is true, the JSON
// of the demand. The zip is validated before anything is stored for good.
func (s *Server) receive(w http.ResponseWriter, r *http.Request, demand bool) (*upload, []byte, bool) {
	lim := attachment.FromEnv()
	max := lim.MaxZip + 2<<20 // demand JSON and multipart framing
	tooLarge := fmt.Errorf("o anexo excede o limite (%s)", lim.Describe())
	if r.ContentLength > max {
		problem(w, http.StatusRequestEntityTooLarge, tooLarge)
		return nil, nil, false
	}
	// Only authenticated uploads get here: a large zip on a slow link may need more
	// than the server's ReadTimeout.
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(transferTime(max)))
	rc.SetWriteDeadline(time.Now().Add(transferTime(max) + time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, max)
	mr, err := r.MultipartReader()
	if err != nil {
		problem(w, 400, errors.New("envie multipart/form-data com o arquivo .zip no campo attachment"))
		return nil, nil, false
	}
	var up *upload
	var body []byte
	fail := func(status int, err error) (*upload, []byte, bool) {
		up.discard()
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			status, err = http.StatusRequestEntityTooLarge, tooLarge
		}
		problem(w, status, err)
		return nil, nil, false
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
		switch name := part.FormName(); {
		case name == "demand" && demand && body == nil:
			body, err = io.ReadAll(io.LimitReader(part, 1<<20+1))
			if err != nil {
				return fail(400, err)
			}
			if len(body) > 1<<20 {
				return fail(400, errors.New("os dados da demanda excedem 1 MB"))
			}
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
		default:
			return fail(400, fmt.Errorf("campo inesperado no envio: %q (use demand e attachment, uma vez cada)", name))
		}
	}
	if up == nil {
		return fail(400, errors.New("inclua o arquivo .zip no campo attachment"))
	}
	if demand && body == nil {
		return fail(400, errors.New("inclua os dados da demanda (JSON) no campo demand"))
	}
	meta, err := attachment.Inspect(up.tmp, lim)
	if err != nil {
		return fail(400, errors.New("anexo recusado: "+err.Error()))
	}
	meta.Name = up.meta.Name
	up.meta = meta
	return up, body, true
}

var errTooLarge = errors.New("anexo grande demais")

// save writes the uploaded file into the temporary folder of the attachments.
func (s *Server) save(src io.Reader, up *upload, lim attachment.Limits) error {
	dir := filepath.Join(s.Engine.Root, "attachments", ".upload")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "*.zip")
	if err != nil {
		return err
	}
	up.tmp = f.Name()
	n, err := io.Copy(f, io.LimitReader(src, lim.MaxZip+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	var big *http.MaxBytesError
	switch {
	case n > lim.MaxZip || errors.As(err, &big):
		return errTooLarge
	case err != nil:
		return errors.New("o envio do anexo foi interrompido; tente novamente")
	}
	return nil
}

// attach stores the received zip as the attachment of d.
func (s *Server) attach(d *core.Demand, up *upload, by string) error {
	meta := up.meta
	meta.ID, meta.By, meta.At = core.ID(), by, core.Now()
	next := *d
	next.Attachment = &meta
	if err := up.commit(core.AttachmentPath(s.Engine.Root, next)); err != nil {
		return err
	}
	d.Attachment = &meta
	return nil
}

var errNoAttachment = errors.New("a demanda não tem anexo")

// replaceAttachment includes or swaps the attachment while the demand is in the backlog.
func (s *Server) replaceAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// Refuse before reading a large body; the decisive check runs under the engine lock.
	var current core.Demand
	if err := s.Store.Get("demand", id, &current); err != nil {
		problem(w, 404, errors.New("demanda não encontrada"))
		return
	}
	if !core.InBacklog(current) {
		problem(w, 409, engine.ErrNotBacklog)
		return
	}
	up, _, ok := s.receive(w, r, false)
	if !ok {
		return
	}
	defer up.discard()
	var old core.Demand
	added := ""
	d, err := s.Engine.EditBacklog(id, who(r).Name, func(d *core.Demand) ([]string, error) {
		old = *d
		if err := s.attach(d, up, who(r).Name); err != nil {
			return nil, err
		}
		added = core.AttachmentPath(s.Engine.Root, *d)
		if old.Attachment == nil {
			return []string{"anexo incluído (" + d.Attachment.Name + ")"}, nil
		}
		return []string{"anexo trocado (de " + old.Attachment.Name + " para " + d.Attachment.Name + ")"}, nil
	})
	s.settle(id, core.AttachmentPath(s.Engine.Root, old), added)
	s.attachmentResult(w, d, err)
}

// removeAttachment drops the attachment while the demand is in the backlog.
func (s *Server) removeAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var old core.Demand
	d, err := s.Engine.EditBacklog(id, who(r).Name, func(d *core.Demand) ([]string, error) {
		old = *d
		if d.Attachment == nil {
			return nil, errNoAttachment
		}
		name := d.Attachment.Name
		d.Attachment = nil
		return []string{"anexo removido (" + name + ")"}, nil
	})
	s.settle(id, core.AttachmentPath(s.Engine.Root, old), "")
	s.attachmentResult(w, d, err)
}

// settle deletes the zips of an edit that the stored demand no longer references:
// the previous one after a change, or the new one when the change was not saved.
// The file of the current attachment is never touched.
func (s *Server) settle(id string, files ...string) {
	var d core.Demand
	if s.Store.Get("demand", id, &d) != nil {
		return
	}
	keep := core.AttachmentPath(s.Engine.Root, d)
	for _, f := range files {
		if f != "" && f != keep {
			os.Remove(f)
		}
	}
}

func (s *Server) attachmentResult(w http.ResponseWriter, d core.Demand, err error) {
	switch {
	case err == nil:
		respond(w, 200, d)
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("demanda não encontrada"))
	case errors.Is(err, errNoAttachment):
		problem(w, 404, err)
	case errors.Is(err, engine.ErrNotBacklog):
		problem(w, 409, err)
	default:
		problem(w, 500, err)
	}
}

// limits tells the panel and integrations the limits in force: the attachment and the images of a
// returned proposal.
func (s *Server) limits(w http.ResponseWriter, r *http.Request) {
	l := attachment.FromEnv()
	respond(w, 200, map[string]any{
		"attachment":    map[string]any{"max_zip": l.MaxZip, "max_uncompressed": l.MaxUncompressed, "max_files": l.MaxFiles, "text": l.Describe()},
		"return_images": map[string]any{"max_files": core.MaxReturnImages, "max_file": core.MaxReturnImage, "max_total": core.MaxReturnImageSize, "types": []string{"png", "jpg", "webp", "gif"}, "text": returnLimits()},
	})
}

// downloadAttachment serves the zip to whoever can read the demand.
func (s *Server) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	var d core.Demand
	if err := s.Store.Get("demand", r.PathValue("id"), &d); err != nil {
		problem(w, 404, errors.New("demanda não encontrada"))
		return
	}
	if d.Attachment == nil {
		problem(w, 404, errNoAttachment)
		return
	}
	root := filepath.Join(s.Engine.Root, "attachments")
	rel, err := filepath.Rel(root, core.AttachmentPath(s.Engine.Root, d))
	if err == nil {
		rel, err = security.SafeFile(root, filepath.ToSlash(rel))
	}
	f, ferr := os.Open(rel)
	if err != nil || ferr != nil {
		problem(w, 404, errors.New("arquivo do anexo indisponível no controlador"))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		problem(w, 500, err)
		return
	}
	http.NewResponseController(w).SetWriteDeadline(time.Now().Add(transferTime(info.Size())))
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": strings.ReplaceAll(d.Attachment.Name, `"`, "_")})
	if disposition == "" {
		disposition = `attachment; filename="anexo.zip"`
	}
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Type", "application/zip")
	http.ServeContent(w, r, "", info.ModTime(), f)
}
