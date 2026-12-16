package runner

import (
	"archive/tar"
	"archive/zip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, root, name, content string) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0666); err != nil {
		t.Fatal(err)
	}
}

type entry struct {
	name, content string
	kind          byte
	when          time.Time
}

func archive(t *testing.T, file string, entries []entry) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := tar.NewWriter(f)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.kind, Mode: 0644, Size: int64(len(e.content)), ModTime: e.when, Format: tar.FormatPAX}
		if e.kind != tar.TypeReg {
			h.Size = 0
		}
		if e.kind == tar.TypeSymlink {
			h.Linkname = e.content
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if e.kind == tar.TypeReg {
			w.Write([]byte(e.content))
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

// The archive sent to the VM has every file and folder with its time, so the copy in the VM
// is identical; a link goes as the file it points to.
func TestPackWorkspace(t *testing.T) {
	ws := t.TempDir()
	put(t, ws, "src/módulo/unit.pas", "unit U;\r\n")
	put(t, ws, ".git/HEAD", "ref: refs/heads/main\n")
	put(t, ws, "vazio.txt", "")
	if err := os.MkdirAll(filepath.Join(ws, "pasta-vazia"), 0777); err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	os.Chtimes(filepath.Join(ws, "src/módulo/unit.pas"), when, when)
	linked := os.Symlink(filepath.Join(ws, "vazio.txt"), filepath.Join(ws, "atalho.txt")) == nil
	share := t.TempDir()
	if err := packWorkspace(context.Background(), ws, share, nil); err != nil {
		t.Fatal(err)
	}
	got := map[string]*tar.Header{}
	used := 0
	for i := 0; i < workspaceParts; i++ {
		f, err := os.Open(filepath.Join(share, fmt.Sprintf(workspacePart, i)))
		if err != nil {
			t.Fatal(err)
		}
		n := len(got)
		for r := tar.NewReader(f); ; {
			h, err := r.Next()
			if err != nil {
				break
			}
			if got[h.Name] != nil {
				t.Fatal("entry in two parts:", h.Name)
			}
			got[h.Name] = h
		}
		f.Close()
		if len(got) > n {
			used++
		}
	}
	// The files are spread over the parts, which the VM extracts at the same time.
	if used < 2 {
		t.Fatal("files not spread over the parts:", used)
	}
	if script, err := os.ReadFile(filepath.Join(share, workspaceScript)); err != nil || !strings.Contains(string(script), "WaitForExit()") {
		t.Fatal("extraction script missing:", err)
	}
	for _, name := range []string{"src/", "src/módulo/", "src/módulo/unit.pas", ".git/HEAD", "vazio.txt", "pasta-vazia/"} {
		if got[name] == nil {
			t.Fatalf("%s missing from the archive: %v", name, got)
		}
	}
	if h := got["src/módulo/unit.pas"]; h.Size != 9 || !h.ModTime.Equal(when) || h.Typeflag != tar.TypeReg {
		t.Fatalf("file header = %+v", h)
	}
	if linked && (got["atalho.txt"] == nil || got["atalho.txt"].Typeflag != tar.TypeReg) {
		t.Fatal("link not sent as a file")
	}
	// A cancelled stage leaves no half archive.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := packWorkspace(ctx, ws, share, nil); err == nil {
		t.Fatal("cancelled packing succeeded")
	}
	if left, _ := filepath.Glob(filepath.Join(share, "workspace.*.tar")); len(left) != 0 {
		t.Fatal("half archive left behind:", left)
	}
}

// What the VM delivers replaces the workspace: changed and new files are written, deleted ones
// go away, and an equal file is not touched.
func TestUnpackWorkspaceMirrorsTheDelivery(t *testing.T) {
	ws := t.TempDir()
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	put(t, ws, "igual.pas", "unit Igual;")
	put(t, ws, "muda.pas", "antes")
	put(t, ws, "apagado/velho.pas", "x")
	put(t, ws, "vira-pasta", "era arquivo")
	put(t, ws, "vira-arquivo/dentro.txt", "era pasta")
	os.Chtimes(filepath.Join(ws, "igual.pas"), when, when)
	inode, _ := os.Stat(filepath.Join(ws, "igual.pas"))
	file := filepath.Join(t.TempDir(), workspaceOut)
	// Names as the tar of Windows writes them: relative to ".", some with backslashes.
	archive(t, file, []entry{
		{"./", "", tar.TypeDir, when},
		{"./igual.pas", "unit Igual;", tar.TypeReg, when},
		{"./muda.pas", "depois", tar.TypeReg, when},
		{`.\novo\sub\novo.pas`, "unit Novo;", tar.TypeReg, when},
		{"./vira-pasta/", "", tar.TypeDir, when},
		{"./vira-pasta/a.txt", "a", tar.TypeReg, when},
		{"./vira-arquivo", "agora arquivo", tar.TypeReg, when},
		{"./vazia/", "", tar.TypeDir, when},
	})
	if err := unpackWorkspace(context.Background(), file, ws); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"igual.pas": "unit Igual;", "muda.pas": "depois", "novo/sub/novo.pas": "unit Novo;", "vira-pasta/a.txt": "a", "vira-arquivo": "agora arquivo"} {
		got, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q (%v), want %q", name, got, err, want)
		}
	}
	if info, err := os.Stat(filepath.Join(ws, "muda.pas")); err != nil || !info.ModTime().Equal(when) {
		t.Fatal("time of the delivered file not kept")
	}
	if info, _ := os.Stat(filepath.Join(ws, "igual.pas")); !os.SameFile(inode, info) {
		t.Fatal("equal file was rewritten")
	}
	for _, gone := range []string{"apagado", "apagado/velho.pas", "atalho"} {
		if _, err := os.Lstat(filepath.Join(ws, filepath.FromSlash(gone))); err == nil {
			t.Fatalf("%s still in the workspace", gone)
		}
	}
	if info, err := os.Stat(filepath.Join(ws, "vazia")); err != nil || !info.IsDir() {
		t.Fatal("empty folder not delivered")
	}
	left, _ := filepath.Glob(filepath.Join(ws, "*.praxis-tmp"))
	if len(left) != 0 {
		t.Fatal("temporary files left:", left)
	}
}

// The archive comes from the VM: a name cannot leave the workspace, nothing is written through
// a link, and a cut archive removes nothing.
func TestUnpackWorkspaceDistrustsTheArchive(t *testing.T) {
	when := time.Now()
	outside := t.TempDir()
	put(t, outside, "alvo.txt", "intacto")
	ws := filepath.Join(t.TempDir(), "ws")
	put(t, ws, "fica.txt", "fica")
	file := filepath.Join(t.TempDir(), workspaceOut)
	// Traversal and absolute names are refused, not normalized into another file.
	archive(t, file, []entry{{"../../fora.txt", "x", tar.TypeReg, when}, {"/abs/y.txt", "y", tar.TypeReg, when}, {"fica.txt", "fica", tar.TypeReg, when}})
	if err := unpackWorkspace(context.Background(), file, ws); err == nil {
		t.Fatal("traversal accepted")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(ws), "fora.txt")); err == nil {
		t.Fatal("file written outside the workspace")
	}
	if _, err := os.Stat(filepath.Join(ws, "fora.txt")); !os.IsNotExist(err) {
		t.Fatal("traversal was normalized into a file")
	}
	if os.Symlink(outside, filepath.Join(ws, "link")) == nil {
		archive(t, file, []entry{{"link/alvo.txt", "trocado", tar.TypeReg, when}})
		if err := unpackWorkspace(context.Background(), file, ws); err == nil {
			t.Fatal("wrote through a link")
		}
		if got, _ := os.ReadFile(filepath.Join(outside, "alvo.txt")); string(got) != "intacto" {
			t.Fatal("file outside the workspace changed")
		}
		os.Remove(filepath.Join(ws, "link"))
	}
	archive(t, file, []entry{{"C:/x.txt", "x", tar.TypeReg, when}})
	if err := unpackWorkspace(context.Background(), file, ws); err == nil || !strings.Contains(err.Error(), "nome inválido") {
		t.Fatal("drive name accepted:", err)
	}
	archive(t, file, []entry{{"atalho", "outside", tar.TypeSymlink, when}})
	if err := unpackWorkspace(context.Background(), file, ws); err == nil {
		t.Fatal("link entry accepted")
	}
	// A cut archive is an error and deletes nothing.
	put(t, ws, "fica.txt", "fica")
	archive(t, file, []entry{{"outro.txt", strings.Repeat("z", 4096), tar.TypeReg, when}})
	whole, _ := os.ReadFile(file)
	os.WriteFile(file, whole[:1024], 0666)
	if err := unpackWorkspace(context.Background(), file, ws); err == nil {
		t.Fatal("cut archive accepted")
	}
	if _, err := os.Stat(filepath.Join(ws, "fica.txt")); err != nil {
		t.Fatal("cut archive removed a file")
	}
}

// Without the archive of the VM (job cancelled or hung) the workspace stays as it was, and
// the archives are removed from the share either way.
func TestReturnWorkspace(t *testing.T) {
	control, ws := t.TempDir(), t.TempDir()
	put(t, ws, "a.txt", "a")
	if err := sendWorkspace(context.Background(), control, ws); err != nil {
		t.Fatal(err)
	}
	put(t, control, workspaceOut+".tmp", "meio")
	if err := returnWorkspace(control, ws); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "a.txt")); string(got) != "a" {
		t.Fatal("workspace changed without a delivery")
	}
	archive(t, filepath.Join(control, workspaceOut), []entry{{"./b.txt", "b", tar.TypeReg, time.Now()}})
	if err := returnWorkspace(control, ws); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws, "a.txt")); err == nil {
		t.Fatal("file deleted in the VM still in the workspace")
	}
	if got, _ := os.ReadFile(filepath.Join(ws, "b.txt")); string(got) != "b" {
		t.Fatal("delivery not applied")
	}
	if left, _ := os.ReadDir(control); len(left) != 0 {
		t.Fatal("archives left in the share:", left)
	}
}

func delta(t *testing.T, control string, files map[string]string, list string) {
	t.Helper()
	f, err := os.Create(filepath.Join(control, workspaceDelta))
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for name, content := range files {
		e, _ := w.Create(name)
		e.Write([]byte(content))
	}
	if err = w.Close(); err == nil {
		err = f.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(control, workspaceChange), []byte(list), 0666); err != nil {
		t.Fatal(err)
	}
}

// The list sent to the VM has every file with its size and time; the partial delivery writes
// the changed files with their time, removes the deleted ones and leaves the rest alone.
func TestPartialDelivery(t *testing.T) {
	control, ws := t.TempDir(), t.TempDir()
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	put(t, ws, "fica/igual.pas", "unit Igual;")
	put(t, ws, "muda.pas", "antes")
	put(t, ws, "some/velho.pas", "x")
	os.Chtimes(filepath.Join(ws, "fica/igual.pas"), when, when)
	if err := sendWorkspace(context.Background(), control, ws); err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile(filepath.Join(control, workspaceList))
	if err != nil || !strings.Contains(string(list), "11\t1767323045\tfica/igual.pas\n") || strings.Count(string(list), "\n") != 3 {
		t.Fatalf("list sent to the VM = %q (%v)", list, err)
	}
	delta(t, control, map[string]string{"muda.pas": "depois", "novo/n.pas": "unit N;"},
		"C\t6\t1767323045\tmuda.pas\r\nC\t7\t1767323045\tnovo/n.pas\r\nD\tsome/velho.pas\r\nD\tnunca/existiu.pas\r\n")
	if err := returnWorkspace(control, ws); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"fica/igual.pas": "unit Igual;", "muda.pas": "depois", "novo/n.pas": "unit N;"} {
		if got, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(name))); err != nil || string(got) != want {
			t.Fatalf("%s = %q (%v), want %q", name, got, err, want)
		}
	}
	if info, err := os.Stat(filepath.Join(ws, "muda.pas")); err != nil || !info.ModTime().Equal(when) {
		t.Fatal("time of the delivered file not kept")
	}
	if _, err := os.Stat(filepath.Join(ws, "some/velho.pas")); err == nil {
		t.Fatal("removed file still in the workspace")
	}
	if left, _ := os.ReadDir(control); len(left) != 0 {
		t.Fatal("archives left in the share:", left)
	}
}

// A partial delivery is not trusted either: names stay inside the workspace, nothing goes
// through a link, and a list that does not match the zip changes nothing.
func TestPartialDeliveryDistrustsTheVM(t *testing.T) {
	outside := t.TempDir()
	put(t, outside, "alvo.txt", "intacto")
	ws := filepath.Join(t.TempDir(), "ws")
	put(t, ws, "fica.txt", "fica")
	apply := func(files map[string]string, list string) error {
		control := t.TempDir()
		delta(t, control, files, list)
		return returnWorkspace(control, ws)
	}
	if err := apply(map[string]string{"../../fora.txt": "x"}, "C\t1\t1\t../../fora.txt\n"); err == nil {
		t.Fatal("traversal accepted")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(ws), "fora.txt")); err == nil {
		t.Fatal("file written outside the workspace")
	}
	// Removal that would climb out is refused too.
	if err := apply(nil, "D\t../../"+filepath.Base(outside)+"/alvo.txt\n"); err == nil {
		t.Fatal("removal traversal accepted")
	}
	if os.Symlink(outside, filepath.Join(ws, "link")) == nil {
		if err := apply(map[string]string{"link/alvo.txt": "trocado"}, "C\t7\t1\tlink/alvo.txt\n"); err == nil {
			t.Fatal("wrote through a link")
		}
		if err := apply(nil, "D\tlink/alvo.txt\n"); err == nil {
			t.Fatal("removed through a link")
		}
		os.Remove(filepath.Join(ws, "link"))
	}
	if got, _ := os.ReadFile(filepath.Join(outside, "alvo.txt")); string(got) != "intacto" {
		t.Fatal("file outside the workspace changed")
	}
	for _, bad := range []struct {
		files map[string]string
		list  string
	}{
		{nil, "C\t1\t1\tsem-conteudo.txt\nD\tfica.txt\n"},                    // not in the zip
		{map[string]string{"a.txt": "abc"}, "C\t9\t1\ta.txt\nD\tfica.txt\n"}, // size differs
		{nil, "X\tfica.txt\nD\tfica.txt\n"},                                  // unknown line
		{map[string]string{"C:/a.txt": "a"}, "C\t1\t1\tC:/a.txt\nD\tfica.txt\n"},
	} {
		if err := apply(bad.files, bad.list); err == nil {
			t.Fatalf("bad delivery accepted: %q", bad.list)
		}
		if _, err := os.Stat(filepath.Join(ws, "fica.txt")); err != nil {
			t.Fatalf("bad delivery changed the workspace: %q", bad.list)
		}
	}
	// A cut zip is refused whole.
	control := t.TempDir()
	delta(t, control, map[string]string{"a.txt": strings.Repeat("z", 5000)}, "C\t5000\t1\ta.txt\nD\tfica.txt\n")
	whole, _ := os.ReadFile(filepath.Join(control, workspaceDelta))
	os.WriteFile(filepath.Join(control, workspaceDelta), whole[:len(whole)/2], 0666)
	if err := returnWorkspace(control, ws); err == nil {
		t.Fatal("cut zip accepted")
	}
	if _, err := os.Stat(filepath.Join(ws, "fica.txt")); err != nil {
		t.Fatal("cut zip changed the workspace")
	}
}

// A refused entry is named with the rule it broke: in production the refusal said only
// "arquivo inválido" and the cause (a git pack of 2 GB whose time git add had renewed) took
// 19 lost stages to find.
func TestPartialDeliveryNamesTheRefusedEntry(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "ws")
	put(t, ws, "fica.txt", "fica")
	apply := func(headers ...zip.FileHeader) error {
		control := t.TempDir()
		f, err := os.Create(filepath.Join(control, workspaceDelta))
		if err != nil {
			t.Fatal(err)
		}
		w := zip.NewWriter(f)
		for i := range headers {
			// Raw: the header says the size, no content of that size is written.
			if _, err = w.CreateRaw(&headers[i]); err != nil {
				t.Fatal(err)
			}
		}
		if err = w.Close(); err == nil {
			err = f.Close()
		}
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(control, workspaceChange), []byte("D\tfica.txt\n"), 0666)
		return returnWorkspace(control, ws)
	}
	pack := ".git/objects/pack/pack-0123456789abcdef0123456789abcdef01234567.pack"
	folder := zip.FileHeader{Name: "pasta"}
	folder.SetMode(os.ModeDir | 0755)
	for _, c := range []struct {
		headers []zip.FileHeader
		want    []string
	}{
		{[]zip.FileHeader{{Name: "ok.txt"}, {Name: pack, UncompressedSize64: 2 << 30}}, []string{pack, "2147483648 bytes", "limite de 1 GB"}},
		{[]zip.FileHeader{{Name: "a/b.txt"}, {Name: "a/b.txt"}}, []string{`"a/b.txt"`, "mais de uma vez"}},
		{[]zip.FileHeader{folder}, []string{`"pasta"`, "não é um arquivo comum"}},
	} {
		err := apply(c.headers...)
		if err == nil {
			t.Fatalf("delivery accepted: %v", c.want)
		}
		for _, want := range append(c.want, "arquivo inválido no workspace devolvido pela VM") {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("refusal %q does not say %q", err, want)
			}
		}
		if _, err := os.Stat(filepath.Join(ws, "fica.txt")); err != nil {
			t.Fatal("refused delivery changed the workspace")
		}
	}
	// A name of the VM is cut: the refusal goes to the history of the demand.
	if err := apply(zip.FileHeader{Name: strings.Repeat("n", 5000), UncompressedSize64: 2 << 30}); err == nil || len(err.Error()) > 500 {
		t.Fatalf("long name not cut: %d", len(fmt.Sprint(err)))
	}
}

// The delivery script of the VM leaves out a git pack that only changed its time: git renews
// the time of a pack when an object it holds is written again, as the save command of the
// development stage does (git add -A -N writes the empty blob). The pack of a snapshot is one
// file with the whole product, so delivering it broke the limit of 1 GB per file.
func TestDeliveryScriptLeavesOutAPackThatOnlyChangedItsTime(t *testing.T) {
	rule := `if ([long]$p[0] -eq $file.Length -and $rel.StartsWith('.git/objects/pack/pack-', [StringComparison]::Ordinal)) { continue }`
	at := strings.Index(workspacePS1, rule)
	if at < 0 {
		t.Fatal("workspace.ps1 delivers a pack whose time changed")
	}
	// Inside the comparison with the list of the controller, before the file is taken as changed.
	if known, changed := strings.Index(workspacePS1, "$known.TryGetValue($rel, [ref]$before)"), strings.Index(workspacePS1, "$changed.Add($rel)"); known < 0 || known > at || changed < at {
		t.Fatal("the rule of the pack is outside the comparison with the list")
	}
	for i, r := range workspacePS1 {
		if r > 127 {
			t.Fatalf("workspace.ps1 must be ASCII (Windows PowerShell reads it as ANSI): %q at %d", r, i)
		}
	}
}
