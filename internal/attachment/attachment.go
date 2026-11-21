// Package attachment validates and extracts the support zip of a demand. The zip is
// requester data: it is checked for safety (zip slip, zip bomb, links, names that
// break on Windows) but its content is neither masked nor inspected.
package attachment

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits bound one attachment.
type Limits struct {
	MaxZip          int64 // bytes of the uploaded zip
	MaxUncompressed int64 // bytes of all files once extracted
	MaxFiles        int   // regular files inside
}

const (
	defaultMaxMB = 50
	maxFiles     = 500
	// uncompressedFactor bounds the extracted size relative to the zip limit.
	uncompressedFactor = 5
	maxPath            = 200 // characters of a relative path (Windows MAX_PATH under C:\w\input\anexos)
)

// FromEnv reads ORCH_ATTACHMENT_MAX_MB (zip size in MiB, default 50). The extracted
// size may reach five times that; a zip holds up to 500 files.
func FromEnv() Limits {
	mb := int64(defaultMaxMB)
	if n, err := strconv.ParseInt(os.Getenv("ORCH_ATTACHMENT_MAX_MB"), 10, 64); err == nil && n > 0 && n <= 4096 {
		mb = n
	}
	return Limits{MaxZip: mb << 20, MaxUncompressed: uncompressedFactor * mb << 20, MaxFiles: maxFiles}
}

// Describe states the limits in Portuguese, for error messages and the panel.
func (l Limits) Describe() string {
	return fmt.Sprintf("até %s compactado, %s descompactado e %d arquivos", Size(l.MaxZip), Size(l.MaxUncompressed), l.MaxFiles)
}

// Size formats bytes the way the panel and the prompt show them.
func Size(n int64) string {
	switch {
	case n >= 1<<30:
		return strings.Replace(strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64), ".", ",", 1) + " GB"
	case n >= 1<<20:
		return strings.Replace(strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64), ".", ",", 1) + " MB"
	case n >= 1<<10:
		return strings.Replace(strconv.FormatFloat(float64(n)/(1<<10), 'f', 1, 64), ".", ",", 1) + " KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// CleanName keeps the base name of the uploaded file, replacing characters that are
// not valid in file names. The name must end in .zip.
func CleanName(name string) (string, error) {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(strings.ToValidUTF8(name, "_")))
	if !strings.HasSuffix(strings.ToLower(name), ".zip") || len(name) <= len(".zip") {
		return "", errors.New("envie o material de apoio como um arquivo .zip")
	}
	if r := []rune(name); len(r) > 120 {
		name = string(r[:116]) + ".zip"
	}
	return name, nil
}

var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|conin\$|conout\$|com[0-9¹²³]|lpt[0-9¹²³])(\..*)?$`)

// checkName refuses paths that could escape the destination (zip slip) or that a
// Windows guest could not create. name uses "/" and has no trailing "/".
func checkName(name string) error {
	if !utf8.ValidString(name) {
		return errors.New("há nome de arquivo com codificação inválida; recompacte o material com nomes em UTF-8 (o 7-Zip e o compactador do Windows 11 fazem isso)")
	}
	quoted := strconv.Quote(name)
	if name == "" || strings.HasPrefix(name, "/") || (len(name) > 1 && name[1] == ':') {
		return fmt.Errorf("o arquivo %s tem caminho absoluto; o zip só pode ter caminhos relativos", quoted)
	}
	if utf8.RuneCountInString(name) > maxPath {
		return fmt.Errorf("o caminho %s excede %d caracteres", quoted, maxPath)
	}
	for _, part := range strings.Split(name, "/") {
		switch {
		case part == "" || part == "." || part == "..":
			return fmt.Errorf("o caminho %s tem trechos vazios, \".\" ou \"..\"; o zip não pode apontar para fora da pasta", quoted)
		case strings.IndexFunc(part, func(r rune) bool { return r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"|?*`, r) }) >= 0:
			return fmt.Errorf("o nome %s tem caracteres não aceitos (< > : \" | ? * ou de controle)", quoted)
		case strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || strings.HasPrefix(part, " "):
			return fmt.Errorf("o nome %s começa com espaço ou termina com ponto ou espaço, o que o Windows não aceita", quoted)
		case reserved.MatchString(part):
			return fmt.Errorf("o nome %s é reservado no Windows (CON, NUL, COM1, LPT1…)", quoted)
		case len(part) > 255:
			return fmt.Errorf("o nome %s é longo demais", quoted)
		}
	}
	return nil
}

// walk validates every entry of the zip and calls file for each regular file, in
// order. Declared sizes are checked before anything is decompressed; file must not
// read more than the declared size (archive/zip also refuses it).
func walk(zr *zip.Reader, lim Limits, file func(f *zip.File, name string) error) ([]core.AttachmentFile, int64, error) {
	if len(zr.File) > 2*lim.MaxFiles+100 {
		return nil, 0, fmt.Errorf("o zip tem entradas demais; o limite é de %d arquivos", lim.MaxFiles)
	}
	entries := []core.AttachmentFile{}
	var total int64
	seen := map[string]bool{} // lower case: Windows file systems ignore case
	dirs := map[string]bool{}
	files := map[string]bool{}
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		dir := strings.HasSuffix(name, "/") || f.Mode().IsDir()
		name = strings.TrimSuffix(name, "/")
		if err := checkName(name); err != nil {
			return nil, 0, err
		}
		mode := f.Mode()
		switch {
		case mode&os.ModeSymlink != 0:
			return nil, 0, fmt.Errorf("o zip contém um link simbólico (%q); links não são aceitos", name)
		case !dir && !mode.IsRegular():
			return nil, 0, fmt.Errorf("o zip contém %q, que não é um arquivo comum", name)
		case f.Flags&0x1 != 0:
			return nil, 0, errors.New("o zip tem arquivos protegidos por senha; envie sem senha")
		case !dir && f.Method != zip.Store && f.Method != zip.Deflate:
			return nil, 0, fmt.Errorf("o arquivo %q usa um método de compressão não suportado; recompacte com o padrão (deflate)", name)
		}
		key := strings.ToLower(name)
		if seen[key] && !(dir && dirs[key]) {
			return nil, 0, fmt.Errorf("o zip tem nomes repetidos (ignorando maiúsculas e minúsculas): %q", name)
		}
		seen[key] = true
		// A file may not also be a folder of another entry.
		for p := path.Dir(key); p != "."; p = path.Dir(p) {
			if files[p] {
				return nil, 0, fmt.Errorf("o zip usa %q ao mesmo tempo como arquivo e como pasta", p)
			}
			dirs[p] = true
		}
		if dir {
			if files[key] {
				return nil, 0, fmt.Errorf("o zip usa %q ao mesmo tempo como arquivo e como pasta", name)
			}
			dirs[key] = true
			continue
		}
		if dirs[key] {
			return nil, 0, fmt.Errorf("o zip usa %q ao mesmo tempo como arquivo e como pasta", name)
		}
		files[key] = true
		if len(entries) == lim.MaxFiles {
			return nil, 0, fmt.Errorf("o zip tem mais de %d arquivos", lim.MaxFiles)
		}
		if f.UncompressedSize64 > uint64(lim.MaxUncompressed) || total+int64(f.UncompressedSize64) > lim.MaxUncompressed {
			return nil, 0, fmt.Errorf("o conteúdo descompactado excede %s", Size(lim.MaxUncompressed))
		}
		total += int64(f.UncompressedSize64)
		entries = append(entries, core.AttachmentFile{Name: name, Size: int64(f.UncompressedSize64)})
	}
	if len(entries) == 0 {
		return nil, 0, errors.New("o zip não tem nenhum arquivo")
	}
	for _, f := range zr.File {
		name := strings.TrimSuffix(strings.ReplaceAll(f.Name, `\`, "/"), "/")
		if strings.HasSuffix(f.Name, "/") || f.Mode().IsDir() {
			continue
		}
		if err := file(f, name); err != nil {
			return nil, 0, err
		}
	}
	return entries, total, nil
}

// copyEntry decompresses one entry into w, checking its size and checksum.
func copyEntry(f *zip.File, name string, w io.Writer) error {
	rc, err := f.Open()
	if err != nil {
		return fmt.Errorf("não foi possível ler %q do zip: %v", name, err)
	}
	defer rc.Close()
	n, err := io.Copy(w, io.LimitReader(rc, int64(f.UncompressedSize64)+1))
	if err != nil {
		return fmt.Errorf("o arquivo %q está corrompido no zip: %v", name, err)
	}
	if n != int64(f.UncompressedSize64) {
		return fmt.Errorf("o tamanho de %q não corresponde ao declarado no zip", name)
	}
	return nil
}

func openZip(file string) (*os.File, *zip.Reader, int64, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, nil, 0, err
	}
	info, err := f.Stat()
	if err == nil {
		var zr *zip.Reader
		if zr, err = zip.NewReader(f, info.Size()); err == nil {
			return f, zr, info.Size(), nil
		}
	}
	f.Close()
	return nil, nil, 0, errors.New("o arquivo enviado não é um zip legível")
}

// Inspect validates the zip at file against the limits, decompressing every entry
// once to verify it, and describes its content. Name, ID, author and date are left
// to the caller.
func Inspect(file string, lim Limits) (core.Attachment, error) {
	f, zr, size, err := openZip(file)
	if err != nil {
		return core.Attachment{}, err
	}
	defer f.Close()
	if size > lim.MaxZip {
		return core.Attachment{}, fmt.Errorf("o anexo excede %s", Size(lim.MaxZip))
	}
	entries, total, err := walk(zr, lim, func(z *zip.File, name string) error { return copyEntry(z, name, io.Discard) })
	if err != nil {
		return core.Attachment{}, err
	}
	// Listed by name: the panel and the prompt show the same, stable order.
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	sum, err := digest(f)
	if err != nil {
		return core.Attachment{}, err
	}
	return core.Attachment{Size: size, Files: len(entries), Uncompressed: total, SHA256: sum, Entries: entries}, nil
}

func digest(f *os.File) (string, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Extract writes the files of the zip at file into dest (replaced if it exists).
// The zip must be the one described by want, validated at upload: same digest,
// and no more files or bytes than recorded then.
func Extract(file, dest string, want core.Attachment) error {
	f, zr, size, err := openZip(file)
	if err != nil {
		return fmt.Errorf("arquivo do anexo indisponível no controlador: %w", err)
	}
	defer f.Close()
	if sum, err := digest(f); err != nil || sum != want.SHA256 {
		return errors.New("o arquivo do anexo no controlador não corresponde ao enviado")
	}
	if err = os.RemoveAll(dest); err != nil {
		return err
	}
	if err = os.MkdirAll(dest, 0700); err != nil {
		return err
	}
	lim := Limits{MaxZip: size, MaxUncompressed: want.Uncompressed, MaxFiles: want.Files}
	_, _, err = walk(zr, lim, func(z *zip.File, name string) error {
		target := filepath.Join(dest, filepath.FromSlash(name))
		if rel, err := filepath.Rel(dest, target); err != nil || !filepath.IsLocal(rel) {
			return fmt.Errorf("caminho fora da pasta do anexo: %q", name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		err = copyEntry(z, name, out)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		return err
	})
	return err
}
