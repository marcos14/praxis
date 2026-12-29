package api

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/marcos14/praxis/internal/attachment"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/security"
)

// The files of a card at its import (decision 118). A card imported by a person or by the
// automatic import brings the files attached to it and the images of its texts: they become the
// attachment of the demand (the same zip of support material a person sends), so every stage
// finds them in the folder of the attachment and the panel shows, downloads and removes them as
// any other. The limits are the ones of an attachment. A file that does not come (too large,
// refused by the provider, an address outside the organization, the time over) never stops the
// import: the demand is created with what came, and the event of its creation names the rest.

const (
	// cardFilesTime bounds the files of all the cards of one import asked by a person, whose
	// answer has to leave while the browser and a proxy still wait for it.
	cardFilesTime = 40 * time.Second
	// autoCardFilesTime bounds the files of one card of the automatic import. Nobody waits for
	// its answer, but the reading of the board it is part of has two minutes for all its cards:
	// the cards the time does not reach are imported by the next reading.
	autoCardFilesTime = time.Minute
	// cardFilesAtOnce is how many cards of one import have their files read at the same time.
	cardFilesAtOnce = 4
	// cardFilesNamed is how many files left out the event of the creation names.
	cardFilesNamed = 5
)

// cardFiles is what the import brought of the files of one card: the zip ready to become the
// attachment (nil when nothing came) and what the event of the creation says about them ("" when
// the card has no files).
type cardFiles struct {
	up   *upload
	note string
}

// cardFileReason says, in the words of an event, why a file of a card did not come.
func cardFileReason(err error, secrets []string) string {
	switch {
	case errors.Is(err, forge.ErrCardFileOutside):
		return "o endereço não é um anexo da organização do produto"
	case errors.Is(err, forge.ErrCardFileTooLarge):
		return "não cabe no anexo"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "o tempo da importação acabou"
	}
	return cutBytes(security.Redact(err.Error(), secrets...), 160, "…")
}

// cardFileLabel names a file of a card in an event.
func cardFileLabel(f forge.CardFile) string {
	if f.Image > 0 {
		return fmt.Sprintf("imagem %d", f.Image)
	}
	return cutBytes(attachment.CleanFileName(f.Name, "arquivo sem nome"), 80, "…")
}

// cardFileKey identifies the file an address of a card points to (the ID of the attachment), so
// that an image of a text that is also attached to the card comes once.
func cardFileKey(address string) string {
	if u, err := url.Parse(strings.TrimSpace(address)); err == nil && u.Path != "" {
		return strings.ToLower(path.Base(u.Path))
	}
	return address
}

// cardFileName is the name a file of a card has inside the attachment. An image of a text is
// imagem-N, N being the number of its mark in the request, with the extension of its real type
// (its first bytes) or, when it is not a raster image, the one the card gives it.
func cardFileName(f forge.CardFile, head []byte) string {
	if f.Image == 0 {
		return attachment.CleanFileName(f.Name, "arquivo")
	}
	ext := attachment.ImageExt(head)
	if ext == "" {
		ext = strings.ToLower(path.Ext(attachment.CleanFileName(f.Name, "")))
	}
	return fmt.Sprintf("imagem-%d%s", f.Image, ext)
}

// uniqueEntry answers name, or name with a number before its extension when the attachment
// already has it (Windows file systems ignore case), and records it in used.
func uniqueEntry(name string, used map[string]bool) string {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	out := name
	for n := 2; used[strings.ToLower(out)]; n++ {
		out = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
	used[strings.ToLower(out)] = true
	return out
}

// cardFilesNote is what the event of the creation of a demand says of the files of its card:
// how many came and which ones did not, with the reason of each.
func cardFilesNote(count int, size int64, left []string) string {
	parts := []string{}
	if count > 0 {
		parts = append(parts, fmt.Sprintf("com %d arquivo(s) do card em anexo (%s)", count, attachment.Size(size)))
	}
	if len(left) > 0 {
		more := ""
		if len(left) > cardFilesNamed {
			more = fmt.Sprintf("; e mais %d", len(left)-cardFilesNamed)
			left = left[:cardFilesNamed]
		}
		parts = append(parts, "sem trazer do card: "+strings.Join(left, "; ")+more)
	}
	return strings.Join(parts, ", ")
}

// cardFiles brings the files of a card into a zip in the temporary folder of the attachments:
// the images of its texts, in the order of their marks, then the files attached to it. Nothing
// here fails the import.
func (s *Server) cardFiles(ctx context.Context, p core.Product, token string, card forge.Card) cardFiles {
	client := s.cardClient()
	secrets := security.CredentialValues(token)
	left := []string{}
	files := append([]forge.CardFile{}, card.Images...)
	attached, err := client.CardAttachments(ctx, p, token, card.ID)
	if err != nil {
		left = append(left, "os arquivos anexados ao card ("+cardFileReason(err, secrets)+")")
	}
	seen := map[string]bool{}
	for _, f := range files {
		seen[cardFileKey(f.URL)] = true
	}
	for _, f := range attached {
		if key := cardFileKey(f.URL); !seen[key] {
			seen[key] = true
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return cardFiles{note: cardFilesNote(0, 0, left)}
	}
	failed := func(err error) cardFiles {
		return cardFiles{note: cardFilesNote(0, 0, append(left, "os arquivos do card ("+cardFileReason(err, secrets)+")"))}
	}
	lim := attachment.FromEnv()
	dir := filepath.Join(s.Engine.Root, "attachments", ".upload")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return failed(errors.New("a pasta dos anexos não pôde ser criada"))
	}
	tmp, err := os.CreateTemp(dir, "*.zip")
	if err != nil {
		return failed(errors.New("o anexo não pôde ser criado"))
	}
	up := &upload{tmp: tmp.Name()}
	zw := zip.NewWriter(tmp)
	// What is already compressed (images, PDFs) does not shrink in the zip: the files together
	// stay under its limit with room for the headers.
	room := lim.MaxZip - lim.MaxZip/10
	used := map[string]bool{}
	count := 0
	for _, f := range files {
		label := cardFileLabel(f)
		switch {
		case ctx.Err() != nil:
			left = append(left, label+" (o tempo da importação acabou)")
			continue
		case count >= lim.MaxFiles:
			left = append(left, fmt.Sprintf("%s (o anexo aceita até %d arquivos)", label, lim.MaxFiles))
			continue
		case f.Size > room:
			left = append(left, fmt.Sprintf("%s (não cabe no anexo: %s)", label, attachment.Size(f.Size)))
			continue
		}
		n, err := s.cardFileEntry(ctx, client, p, token, f, dir, zw, room, used)
		if errors.Is(err, errCardZip) {
			// The zip may hold a piece of the file: nothing of it is used.
			zw.Close()
			tmp.Close()
			up.discard()
			return failed(err)
		}
		if err != nil {
			left = append(left, label+" ("+cardFileReason(err, secrets)+")")
			continue
		}
		room -= n
		count++
	}
	err = zw.Close()
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		up.discard()
		return failed(errors.New("o anexo não pôde ser gravado"))
	}
	if count == 0 {
		up.discard()
		return cardFiles{note: cardFilesNote(0, 0, left)}
	}
	meta, err := attachment.Inspect(up.tmp, lim)
	if err != nil {
		up.discard()
		return failed(err)
	}
	meta.Name = fmt.Sprintf("card-%d-anexos.zip", card.ID)
	up.meta = meta
	return cardFiles{up: up, note: cardFilesNote(count, meta.Uncompressed, left)}
}

// cardFileEntry downloads one file of a card, at most max bytes, and adds it to the zip under a
// name the attachment does not have yet; it answers the bytes of the file. The file is whole in
// the temporary folder before the zip receives it: a download that fails leaves no entry.
func (s *Server) cardFileEntry(ctx context.Context, client *forge.Client, p core.Product, token string, f forge.CardFile, dir string, zw *zip.Writer, max int64, used map[string]bool) (int64, error) {
	part, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		return 0, errors.New("o arquivo não pôde ser gravado")
	}
	defer os.Remove(part.Name())
	defer part.Close()
	n, err := client.DownloadCardFile(ctx, p, token, f, part, max)
	if err != nil {
		return 0, err
	}
	head := make([]byte, 16)
	read, _ := part.ReadAt(head, 0)
	if _, err := part.Seek(0, io.SeekStart); err != nil {
		return 0, errors.New("o arquivo não pôde ser lido")
	}
	entry, err := zw.CreateHeader(&zip.FileHeader{Name: uniqueEntry(cardFileName(f, head[:read]), used), Method: zip.Deflate, Modified: time.Now()})
	if err != nil {
		return 0, errCardZip
	}
	if _, err := io.Copy(entry, part); err != nil {
		return 0, errCardZip
	}
	return n, nil
}

// errCardZip: the zip of the files of a card could not be written (the disk of the controller).
var errCardZip = errors.New("o anexo não pôde ser gravado")

// cardsFiles brings the files of several cards, a few at a time, each as cardFiles does; the
// result is by the ID of the card.
func (s *Server) cardsFiles(ctx context.Context, p core.Product, token string, cards []forge.Card) map[int]cardFiles {
	out := map[int]cardFiles{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, cardFilesAtOnce)
	for _, card := range cards {
		wg.Add(1)
		slots <- struct{}{}
		go func(card forge.Card) {
			defer wg.Done()
			defer func() { <-slots }()
			got := s.cardFiles(ctx, p, token, card)
			mu.Lock()
			out[card.ID] = got
			mu.Unlock()
		}(card)
	}
	wg.Wait()
	return out
}
