package runner

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/security"
)

// The workspace goes into a Windows VM and comes back as archives in the share: a large
// repository copied file by file through the share costs a round trip per file.
//
// Way in: creating the files in the VM is what takes time (milliseconds each, tens of
// thousands of them), so the files are split into parts the VM extracts at the same time.
//
// Way out: the VM compares what it has with the list the controller sent and delivers only
// the new and changed files (a zip) and the names of the removed ones. A stage that changed
// three files delivers three files, not the repository. When that fails, the VM delivers
// everything as one tar and the controller mirrors it.
const (
	workspaceParts     = 4
	workspacePart      = "workspace.%d.tar"     // files of the workspace, extracted in the VM
	workspaceList      = "workspace.list"       // size, time and path of every file sent
	workspaceScript    = "workspace.ps1"        // extracts the parts and builds the delivery
	workspaceDelta     = "workspace.out.zip"    // delivery: new and changed files
	workspaceChange    = "workspace.out.list"   // delivery: what changed (C) and what was removed (D)
	workspaceDeltaN    = "workspace.out.%d.zip" // the same, of gate N of a round (gates.go)
	workspaceChangeN   = "workspace.out.%d.list"
	workspaceOut       = "workspace.out.tar" // delivery of everything, when the partial one failed
	workspaceGone      = "workspace.delete"  // files a VM that kept the workspace must remove (pool.go)
	workspaceMark      = "workspace.ready"   // written by the VM once the workspace is in place
	workspaceDone      = "workspace.done"    // written by the VM when the job itself ended
	fileWeight         = 64 << 10            // cost of creating one file, as if it were bytes
	maxDeliveryEntries = 200000
)

// What a VM can make the controller store in one delivery. Variables only so a test can
// reach them without writing gigabytes.
var (
	maxDeliveryBytes = int64(4 << 30)
	maxDeliveryFile  = int64(1 << 30)
)

//go:embed workspace.ps1
var workspacePS1 string

// packWorkspace writes the files and folders of dir to the parts of the archive, in the
// share, with the list of what was sent. Each file goes to the part with the least work so
// far. A link is sent as the file it points to; anything else that is not a regular file
// is left out. had, when not nil, is asked about each file: a file the VM already has is
// left out of the archive and listed with the size and the time it has there.
func packWorkspace(ctx context.Context, dir, share string, had func(name string, size, unix int64) (int64, int64, bool)) error {
	script := filepath.Join(share, workspaceScript)
	if err := os.WriteFile(script, crlf(workspacePS1), 0600); err != nil {
		return fmt.Errorf("empacotar o workspace para a VM: %w", err)
	}
	if _, err := packTree(ctx, dir, share, packing{part: workspacePart, list: workspaceList, links: true, had: had}); err != nil {
		os.Remove(script)
		return fmt.Errorf("empacotar o workspace para a VM: %w", err)
	}
	return nil
}

// crlf is a script for the guest with Windows line ends.
func crlf(script string) []byte {
	return []byte(strings.ReplaceAll(strings.ReplaceAll(script, "\r\n", "\n"), "\n", "\r\n"))
}

// packing says how packTree writes a folder to the share.
type packing struct {
	part  string // name of each of the workspaceParts parts in the share, with %d for its number
	list  string // name of the list of the files sent; empty: no list
	links bool   // a link is sent as the file it points to; false: left out
	had   func(name string, size, unix int64) (int64, int64, bool)
	// pick, when not nil, says which files go (by slash path); folders then go only as the
	// parents tar creates for the files.
	pick func(name string) bool
}

// packed is what packTree put in the archive.
type packed struct {
	files int
	bytes int64
}

// packTree writes the files and folders of dir to workspaceParts tar files in the share, read
// in a stream: nothing of dir is held in memory and nothing is written in it. Each file goes to
// the part with the least work so far, so that the VM extracts the parts at the same time. When
// it fails, nothing it wrote is left in the share.
func packTree(ctx context.Context, dir, share string, p packing) (sent packed, err error) {
	type part struct {
		file   *os.File
		buffer *bufio.Writer
		tar    *tar.Writer
		load   int64
	}
	parts := make([]*part, workspaceParts)
	names := []string{}
	list := bufio.NewWriter(io.Discard)
	closers := []func() error{}
	defer func() {
		for _, p := range parts {
			if p != nil {
				closers = append(closers, p.tar.Close, p.buffer.Flush, p.file.Close)
			}
		}
		for _, step := range closers {
			if e := step(); err == nil {
				err = e
			}
		}
		if err != nil {
			for _, name := range names {
				os.Remove(name)
			}
		}
	}()
	create := func(name string) (*os.File, error) {
		name = filepath.Join(share, name)
		f, err := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err == nil {
			names = append(names, name)
		}
		return f, err
	}
	for i := range parts {
		f, err := create(fmt.Sprintf(p.part, i))
		if err != nil {
			return sent, err
		}
		buffer := bufio.NewWriterSize(f, 1<<20)
		parts[i] = &part{file: f, buffer: buffer, tar: tar.NewWriter(buffer)}
	}
	if p.list != "" {
		f, err := create(p.list)
		if err != nil {
			return sent, err
		}
		list = bufio.NewWriterSize(f, 1<<20)
		closers = append(closers, list.Flush, f.Close)
	}
	had := p.had
	err = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == "." {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			if !p.links {
				return nil
			}
			if info, err = os.Stat(path); err != nil || !info.Mode().IsRegular() {
				return nil
			}
		}
		h := &tar.Header{Name: filepath.ToSlash(rel), ModTime: info.ModTime(), Format: tar.FormatPAX}
		if p.pick != nil && (info.IsDir() || !p.pick(h.Name)) {
			return nil
		}
		switch {
		case info.IsDir():
			// Folders go in one part only: tar creates the parents of a file by itself, and
			// two parts creating the same folder at the same time is avoided.
			h.Typeflag, h.Name, h.Mode = tar.TypeDir, h.Name+"/", 0755
			return parts[0].tar.WriteHeader(h)
		case info.Mode().IsRegular():
			h.Typeflag, h.Mode, h.Size = tar.TypeReg, 0644, info.Size()
		default:
			return nil
		}
		// A name with a tab or a line break cannot be in the list: the VM delivers such a
		// file as new, which only costs its size.
		listed := !strings.ContainsAny(h.Name, "\t\r\n")
		if had != nil && listed {
			if size, unix, skip := had(h.Name, h.Size, h.ModTime.Unix()); skip {
				_, err := fmt.Fprintf(list, "%d\t%d\t%s\n", size, unix, h.Name)
				return err
			}
		}
		if listed {
			fmt.Fprintf(list, "%d\t%d\t%s\n", h.Size, h.ModTime.Unix(), h.Name)
		}
		to := parts[0]
		for _, candidate := range parts[1:] {
			if candidate.load < to.load {
				to = candidate
			}
		}
		to.load += h.Size + fileWeight
		source, err := os.Open(path)
		if err != nil {
			return err
		}
		defer source.Close()
		if err = to.tar.WriteHeader(h); err != nil {
			return err
		}
		// A file that changes size while it is read would corrupt the archive.
		if n, err := io.Copy(to.tar, io.LimitReader(source, h.Size)); err != nil || n != h.Size {
			return fmt.Errorf("arquivo mudou durante o empacotamento: %s", rel)
		}
		sent.files++
		sent.bytes += h.Size
		return nil
	})
	return sent, err
}

// delivery writes what comes from the VM into the workspace. The VM is where the agent
// runs, so its names are not trusted: a name is confined to the workspace, a drive or an
// empty name is refused, and nothing is created or removed through a link.
type delivery struct {
	dir  string
	keep map[string]bool // files and folders delivered, by slash path
	safe map[string]bool // folders checked: real folders, inside the workspace
}

func newDelivery(dir string) *delivery {
	return &delivery{dir: dir, keep: map[string]bool{}, safe: map[string]bool{"": true}}
}

// name returns the slash path of an entry inside the workspace ("" for the workspace itself).
func (d *delivery) name(raw string) (string, error) {
	raw = strings.ReplaceAll(raw, `\`, "/")
	if strings.HasPrefix(raw, "/") || strings.ContainsAny(raw, ":\x00") {
		return "", fmt.Errorf("nome inválido no workspace devolvido pela VM: %q", raw)
	}
	for _, part := range strings.Split(raw, "/") {
		if part == ".." {
			return "", errors.New("caminho fora do workspace devolvido pela VM")
		}
	}
	name := strings.TrimPrefix(path.Clean(raw), "./")
	if name == "." {
		name = ""
	}
	return name, nil
}

// folder reports whether every folder down to rel is a real folder, creating the missing ones.
func (d *delivery) folder(rel string) bool {
	if ok, seen := d.safe[rel]; seen {
		return ok
	}
	ok := d.folder(strings.TrimSuffix(path.Dir(rel), "."))
	if ok {
		full := filepath.Join(d.dir, filepath.FromSlash(rel))
		info, err := os.Lstat(full)
		switch {
		case errors.Is(err, os.ErrNotExist):
			ok = os.Mkdir(full, 0755) == nil
		case err != nil || !info.IsDir():
			// A file or a link where a folder must be: the delivery wins over a file, never over a link.
			ok = err == nil && info.Mode().IsRegular() && os.Remove(full) == nil && os.Mkdir(full, 0755) == nil
		}
	}
	d.safe[rel] = ok
	// A folder that holds a delivered file stays, with or without an entry of its own.
	d.keep[rel] = d.keep[rel] || ok
	return ok
}

// gitPack reports whether name is a pack of the repository, or one of its indexes. Its name
// comes from its content, and git renews its time without changing a byte when an object it
// holds is written again: with the same name and size it is the same file.
func gitPack(name string) bool {
	return strings.HasPrefix(name, ".git/objects/pack/pack-")
}

// same reports whether info is the delivered file: a regular file of this size and time, or
// of this size alone when it is a git pack.
func same(info os.FileInfo, name string, size int64, when time.Time) bool {
	return info.Mode().IsRegular() && info.Size() == size && (gitPack(name) || info.ModTime().Sub(when).Abs() < 2*time.Second)
}

// held reports whether the workspace already has this file, below real folders. Such a file
// is not written again and does not count in the limits of a delivery: the limits bound what
// a VM can make the controller store, and this the controller already stores (the pack of a
// snapshot is the whole product in one file, over the limit of one file by itself). It only
// reads: a delivery is checked before anything changes.
func (d *delivery) held(name string, size int64, when time.Time) bool {
	parts := strings.Split(name, "/")
	full := d.dir
	for i, part := range parts {
		full = filepath.Join(full, part)
		info, err := os.Lstat(full)
		if err != nil {
			return false
		}
		if i == len(parts)-1 {
			return same(info, name, size, when)
		}
		// A link in the way is not a folder of the workspace.
		if !info.IsDir() {
			return false
		}
	}
	return false
}

// file writes one delivered file, unless the workspace already has it (same).
func (d *delivery) file(name string, size int64, when time.Time, content io.Reader) error {
	if size < 0 {
		return errors.New("arquivo devolvido pela VM com tamanho inválido")
	}
	if !d.folder(strings.TrimSuffix(path.Dir(name), ".")) {
		return fmt.Errorf("pasta do workspace não pôde ser criada para %s", name)
	}
	d.keep[name] = true
	full := filepath.Join(d.dir, filepath.FromSlash(name))
	info, err := os.Lstat(full)
	if err == nil && same(info, name, size, when) {
		return nil
	}
	// After the comparison: a file the workspace has is not written, whatever its size.
	if size > maxDeliveryFile {
		return fmt.Errorf("arquivo devolvido pela VM excede limite de 1 GB: %.200q tem %d bytes", name, size)
	}
	if err == nil {
		// A folder or a link in the place of the file goes away first.
		if err = os.RemoveAll(full); err != nil {
			return err
		}
	}
	tmp := full + ".praxis-tmp"
	// A guest cannot redirect the temporary write through a link it returned.
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return err
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, content)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil && n != size {
		err = fmt.Errorf("tamanho diferente do declarado (%d de %d bytes)", n, size)
	}
	if err == nil {
		err = os.Chtimes(tmp, when, when)
	}
	if err == nil {
		err = os.Rename(tmp, full)
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("gravar %s do workspace devolvido pela VM: %w", name, err)
	}
	return nil
}

// remove deletes one file the job removed. A missing file is fine; a folder is left alone.
func (d *delivery) remove(name string) error {
	parent := strings.TrimSuffix(path.Dir(name), ".")
	// Only below real folders: a link in the way would take the removal out of the workspace.
	for rel := parent; rel != ""; rel = strings.TrimSuffix(path.Dir(rel), ".") {
		info, err := os.Lstat(filepath.Join(d.dir, filepath.FromSlash(rel)))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil || !info.IsDir() {
			return fmt.Errorf("remoção fora do workspace recusada: %s", name)
		}
	}
	full := filepath.Join(d.dir, filepath.FromSlash(name))
	if info, err := os.Lstat(full); err != nil || info.IsDir() {
		return nil
	}
	return os.Remove(full)
}

// unpackWorkspace makes dir equal to the tar the VM wrote: files that differ are rewritten,
// files and folders that are not in it are removed. Nothing is removed unless the tar was
// read to its end.
func unpackWorkspace(ctx context.Context, archive, dir string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	// A tar cut at the edge of a block reads as a shorter, valid one, and what it lacks
	// would be removed from the workspace: the end marker (two empty blocks) must be there.
	end := make([]byte, 1024)
	if info, err := f.Stat(); err != nil || info.Size() < int64(len(end)) {
		return errors.New("arquivo do workspace devolvido pela VM está incompleto")
	} else if _, err = f.ReadAt(end, info.Size()-int64(len(end))); err != nil || strings.Trim(string(end), "\x00") != "" {
		return errors.New("arquivo do workspace devolvido pela VM está incompleto")
	}
	d := newDelivery(dir)
	r := tar.NewReader(bufio.NewReaderSize(f, 1<<20))
	var total int64
	entries := 0
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("arquivo do workspace devolvido pela VM está incompleto ou inválido: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		entries++
		if h.Size < 0 || entries > maxDeliveryEntries {
			return errors.New("workspace devolvido pela VM excede limite")
		}
		name, err := d.name(h.Name)
		if err != nil {
			return err
		}
		if name == "" {
			continue
		}
		// The whole workspace comes back in this archive: what the controller already has is
		// neither written nor counted, or a large product would never fit (held).
		if h.Typeflag != tar.TypeReg || !d.held(name, h.Size, h.ModTime) {
			total += h.Size
			if h.Size > maxDeliveryFile {
				return fmt.Errorf("arquivo devolvido pela VM excede limite de 1 GB: %.200q tem %d bytes", name, h.Size)
			}
			if total > maxDeliveryBytes {
				return errors.New("workspace devolvido pela VM excede limite")
			}
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if !d.folder(name) {
				return fmt.Errorf("pasta do workspace não pôde ser criada: %s", name)
			}
		case tar.TypeReg:
			if err = d.file(name, h.Size, h.ModTime, contextReader{ctx, r}); err != nil {
				return err
			}
		default:
			return errors.New("link ou tipo de arquivo não permitido no workspace devolvido pela VM")
		}
	}
	// What the job deleted or never had: whole folders at once.
	var extra []string
	err = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if rel, _ := filepath.Rel(dir, p); rel != "." && !d.keep[filepath.ToSlash(rel)] {
			extra = append(extra, p)
			if info.IsDir() {
				return filepath.SkipDir
			}
		}
		return nil
	})
	for _, p := range extra {
		if e := os.RemoveAll(p); err == nil {
			err = e
		}
	}
	return err
}

// refusedEntry says why an entry of a partial delivery is not accepted ("" when it is): the
// refusal names the entry and the rule, or nobody can tell which file to look at. The name
// comes from the VM, so it goes quoted and cut.
func refusedEntry(f *zip.File, repeated, held bool) string {
	name := fmt.Sprintf("%.200q", f.Name)
	switch {
	case !f.Mode().IsRegular():
		return name + " não é um arquivo comum"
	case f.UncompressedSize64 > uint64(maxDeliveryFile) && !held:
		return fmt.Sprintf("%s tem %d bytes, acima do limite de 1 GB por arquivo", name, f.UncompressedSize64)
	case repeated:
		return name + " aparece mais de uma vez"
	}
	return ""
}

// applyDelta applies a partial delivery: the files in the zip that the list names as changed
// are written, the ones it names as removed are deleted, and the rest of the workspace stays.
// Everything is checked before the first change, so a bad delivery changes nothing.
func applyDelta(ctx context.Context, archive, list, dir string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("entrega do workspace devolvida pela VM está incompleta ou inválida: %w", err)
	}
	defer z.Close()
	entries := map[string]*zip.File{}
	d := newDelivery(dir)
	var total int64
	for _, f := range z.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		// The time of an entry is in the list, read below: here only a git pack the workspace
		// has with this size is taken as held (the script of the VM leaves it out; one that
		// comes anyway is the same file, not a reason to lose the stage).
		held := false
		if name, e := d.name(f.Name); e == nil && gitPack(name) {
			held = d.held(name, int64(f.UncompressedSize64), time.Time{})
		}
		if why := refusedEntry(f, entries[f.Name] != nil, held); why != "" {
			return fmt.Errorf("arquivo inválido no workspace devolvido pela VM (%s)", why)
		}
		if !held {
			total += int64(f.UncompressedSize64)
		}
		if total > maxDeliveryBytes || len(entries) >= maxDeliveryEntries {
			return errors.New("workspace devolvido pela VM excede limite")
		}
		entries[f.Name] = f
	}
	raw, err := gitops.ReadCheckpointFile(filepath.Dir(list), filepath.Base(list), 32<<20)
	if err != nil {
		return err
	}
	type change struct {
		name string
		size int64
		when time.Time
		file *zip.File
	}
	var changes []change
	var removed []string
	for _, line := range strings.Split(strings.TrimPrefix(string(raw), "\xef\xbb\xbf"), "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		f := strings.SplitN(line, "\t", 4)
		invalid := fmt.Errorf("lista do workspace devolvida pela VM é inválida: %q", line)
		switch {
		case f[0] == "D" && len(f) == 2:
			name, err := d.name(f[1])
			if err != nil || name == "" {
				return invalid
			}
			removed = append(removed, name)
		case f[0] == "C" && len(f) == 4:
			size, e1 := strconv.ParseInt(f[1], 10, 64)
			seconds, e2 := strconv.ParseInt(f[2], 10, 64)
			name, e3 := d.name(f[3])
			entry := entries[f[3]]
			if e1 != nil || e2 != nil || e3 != nil || name == "" || size < 0 || entry == nil || int64(entry.UncompressedSize64) != size {
				return invalid
			}
			changes = append(changes, change{name, size, time.Unix(seconds, 0), entry})
		default:
			return invalid
		}
	}
	for _, name := range removed {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := d.remove(name); err != nil {
			return err
		}
	}
	for _, c := range changes {
		if err := ctx.Err(); err != nil {
			return err
		}
		content, err := c.file.Open()
		if err != nil {
			return err
		}
		err = d.file(c.name, c.size, c.when, contextReader{ctx, content})
		content.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// sendWorkspace puts the archive of the workspace in the share of a VM job.
func sendWorkspace(ctx context.Context, control, workspace string) error {
	return packWorkspace(ctx, workspace, control, nil)
}

// returnWorkspace applies what the VM delivered, when the job got to deliver, and frees the
// space of the archives. A job that ended before that leaves the workspace as it was.
func returnWorkspace(control, workspace string) error {
	ctx, cancel := RecoveryContext(context.Background())
	defer cancel()
	return returnWorkspaceContext(ctx, control, workspace)
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func returnWorkspaceContext(ctx context.Context, control, workspace string) error {
	in := func(name string) string { return filepath.Join(control, name) }
	defer func() {
		names := []string{workspaceList, workspaceGone, workspaceScript, workspaceDelta, workspaceDelta + ".tmp", workspaceChange, workspaceOut, workspaceOut + ".tmp", workspaceMark, workspaceDone}
		for i := 0; i < workspaceParts; i++ {
			names = append(names, fmt.Sprintf(workspacePart, i))
		}
		for _, name := range names {
			os.Remove(in(name))
		}
	}()
	// The stage may have been cancelled; what the VM delivered is still applied whole.
	if _, err := os.Lstat(in(workspaceDelta)); err == nil {
		archive, e := security.SafeFile(control, workspaceDelta)
		if e != nil {
			return e
		}
		return applyDelta(ctx, archive, in(workspaceChange), workspace)
	}
	if _, err := os.Lstat(in(workspaceOut)); err == nil {
		archive, e := security.SafeFile(control, workspaceOut)
		if e != nil {
			return e
		}
		return unpackWorkspace(ctx, archive, workspace)
	}
	return nil
}
