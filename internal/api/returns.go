package api

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/attachment"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/security"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A returned proposal is JSON {"text", "visual_proposal"} or, with images (screenshots that show
// what the human wants different), multipart/form-data with the fields text, visual_proposal and
// images (repeated). The images are kept in data/attachments/<demand>/devolucoes/<return ID>,
// stored before the return is recorded: no analysis starts without them.

// returnImage is an image of a return, received and validated, still in the temporary folder.
type returnUpload struct {
	tmp  string
	meta core.ReturnImage
}

func discardImages(images []returnUpload) {
	for _, img := range images {
		if img.tmp != "" {
			os.Remove(img.tmp)
		}
	}
}

// returnLimits states the limits of the images of a return, for errors and the panel.
func returnLimits() string {
	return fmt.Sprintf("até %d imagens PNG, JPG, WebP ou GIF, de até %s cada e %s no total", core.MaxReturnImages, attachment.Size(core.MaxReturnImage), attachment.Size(core.MaxReturnImageSize))
}

// returnProposal sends the proposal of an improvement back to the analysis with what was missing.
func (s *Server) returnProposal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Text   string `json:"text"`
		Visual bool   `json:"visual_proposal"` // ask for a visual proposal from the next analysis on
	}
	var images []returnUpload
	if multipartRequest(r) {
		// Refuse before reading a large body; the decisive check runs under the engine lock.
		var current core.Demand
		if err := s.Store.Get("demand", id, &current); err != nil {
			problem(w, 404, errors.New("demanda não encontrada"))
			return
		}
		if current.Status != core.AwaitingApproval {
			problem(w, 409, engine.ErrNoProposal)
			return
		}
		var ok bool
		if in.Text, in.Visual, images, ok = s.receiveReturn(w, r); !ok {
			return
		}
		defer discardImages(images)
	} else if !decode(w, r, &in) {
		return
	}
	text, err := core.CleanReturn(in.Text)
	if err != nil {
		problem(w, 400, err)
		return
	}
	ret := core.ProposalReturn{Text: text, By: who(r).Name}
	dir := ""
	if len(images) > 0 {
		ret.ID = core.ID()
		dir = filepath.Join(core.ReturnImagesDir(s.Engine.Root, id), ret.ID)
		if err = os.MkdirAll(dir, 0700); err != nil {
			problem(w, 500, err)
			return
		}
		for i, img := range images {
			if err = os.Rename(img.tmp, filepath.Join(dir, img.meta.Name)); err != nil {
				os.RemoveAll(dir)
				problem(w, 500, err)
				return
			}
			images[i].tmp = ""
			ret.Images = append(ret.Images, img.meta)
		}
	}
	var d core.Demand
	err = s.decideAround(r, core.ActReturnProposal, func() (err error) {
		d, err = s.Engine.ReturnProposal(id, ret, in.Visual)
		return err
	})
	if err != nil && dir != "" {
		os.RemoveAll(dir) // the return was not recorded
	}
	proposalResult(w, d, err)
}

// receiveReturn reads a multipart return: the text, the visual proposal option and up to
// core.MaxReturnImages true raster images (by their first bytes), within the size limits.
func (s *Server) receiveReturn(w http.ResponseWriter, r *http.Request) (string, bool, []returnUpload, bool) {
	max := int64(core.MaxReturnImageSize) + 1<<20 // text and multipart framing
	tooLarge := fmt.Errorf("as imagens excedem o limite (%s)", returnLimits())
	if r.ContentLength > max {
		problem(w, http.StatusRequestEntityTooLarge, tooLarge)
		return "", false, nil, false
	}
	// Only authenticated uploads get here: several screenshots on a slow link may need more than
	// the server's ReadTimeout.
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(transferTime(max)))
	rc.SetWriteDeadline(time.Now().Add(transferTime(max) + time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, max)
	mr, err := r.MultipartReader()
	if err != nil {
		problem(w, 400, errors.New("envie multipart/form-data com os campos text, visual_proposal e images"))
		return "", false, nil, false
	}
	var text, visual *string
	images := []returnUpload{}
	total := int64(0)
	fail := func(status int, err error) (string, bool, []returnUpload, bool) {
		discardImages(images)
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			status, err = http.StatusRequestEntityTooLarge, tooLarge
		}
		problem(w, status, err)
		return "", false, nil, false
	}
	field := func(part io.Reader, limit int64) (*string, error) {
		b, err := io.ReadAll(io.LimitReader(part, limit+1))
		if err == nil && int64(len(b)) > limit {
			err = errors.New("campo de texto grande demais")
		}
		v := string(b)
		return &v, err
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
		case name == "text" && text == nil:
			if text, err = field(part, 64<<10); err != nil {
				return fail(400, err)
			}
		case name == "visual_proposal" && visual == nil:
			if visual, err = field(part, 16); err != nil {
				return fail(400, err)
			}
		case name == "images":
			if len(images) == core.MaxReturnImages {
				return fail(400, fmt.Errorf("envie no máximo %d imagens", core.MaxReturnImages))
			}
			img, status, err := s.saveImage(part, len(images)+1)
			if err != nil {
				return fail(status, err)
			}
			images = append(images, img)
			if total += img.meta.Size; total > core.MaxReturnImageSize {
				return fail(http.StatusRequestEntityTooLarge, tooLarge)
			}
		default:
			return fail(400, fmt.Errorf("campo inesperado no envio: %q (use text, visual_proposal e images)", name))
		}
	}
	if text == nil {
		return fail(400, errors.New("inclua o texto da devolução no campo text"))
	}
	on := visual != nil && core.Contains([]string{"true", "1", "on"}, strings.ToLower(strings.TrimSpace(*visual)))
	return *text, on, images, true
}

// saveImage writes one uploaded image into the temporary folder of the attachments, after checking
// by its first bytes that it is a PNG, JPEG, GIF or WebP. The stored name has its number, the cleaned
// name and the extension of the real type.
func (s *Server) saveImage(part io.Reader, n int) (returnUpload, int, error) {
	head := make([]byte, 16)
	got, err := io.ReadFull(part, head)
	var big *http.MaxBytesError
	if errors.As(err, &big) {
		return returnUpload{}, 0, err
	}
	filename := ""
	if p, ok := part.(interface{ FileName() string }); ok {
		filename = p.FileName()
	}
	ext := attachment.ImageExt(head[:got])
	if ext == "" {
		return returnUpload{}, 400, fmt.Errorf("o arquivo %q não é uma imagem PNG, JPG, WebP ou GIF", filename)
	}
	dir := filepath.Join(s.Engine.Root, "attachments", ".upload")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return returnUpload{}, 500, err
	}
	f, err := os.CreateTemp(dir, "*"+ext)
	if err != nil {
		return returnUpload{}, 500, err
	}
	img := returnUpload{tmp: f.Name(), meta: core.ReturnImage{Name: fmt.Sprintf("%02d-%s", n, attachment.CleanImageName(filename, ext))}}
	size, err := io.Copy(f, io.LimitReader(io.MultiReader(bytes.NewReader(head[:got]), part), core.MaxReturnImage+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	img.meta.Size = size
	switch {
	case errors.As(err, &big):
		os.Remove(img.tmp)
		return returnUpload{}, 0, err
	case err != nil:
		os.Remove(img.tmp)
		return returnUpload{}, 400, errors.New("o envio das imagens foi interrompido; tente novamente")
	case size > core.MaxReturnImage:
		os.Remove(img.tmp)
		return returnUpload{}, http.StatusRequestEntityTooLarge, fmt.Errorf("a imagem %q excede %s", filename, attachment.Size(core.MaxReturnImage))
	}
	return img, 0, nil
}

// returnImage shows an image of a return in place to whoever can read the demand. Only images
// listed in the return are served, with the type of their (validated) extension.
func (s *Server) returnImage(w http.ResponseWriter, r *http.Request) {
	var d core.Demand
	if err := s.Store.Get("demand", r.PathValue("id"), &d); err != nil {
		problem(w, 404, errors.New("demanda não encontrada"))
		return
	}
	rid, name := r.PathValue("rid"), r.PathValue("name")
	listed := false
	for _, ret := range d.ProposalReturns {
		for _, img := range ret.Images {
			listed = listed || (ret.ID != "" && ret.ID == rid && img.Name == name)
		}
	}
	kind := imageTypes[strings.ToLower(filepath.Ext(name))]
	file, err := security.SafeFile(core.ReturnImagesDir(s.Engine.Root, d.ID), rid+"/"+name)
	if !listed || kind == "" || err != nil {
		problem(w, 404, errors.New("imagem da devolução indisponível"))
		return
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name}))
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "private, max-age=3600") // never changes: one folder per return
	http.ServeFile(w, r, file)
}
