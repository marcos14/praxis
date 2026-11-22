package attachment

import (
	"archive/zip"
	"bytes"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name string
	body string
	mode os.FileMode // zero: regular file
}

// Zip builds a zip with the given entries (names written as given).
func Zip(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(e.body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func write(t *testing.T, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "material.zip")
	if err := os.WriteFile(p, b, 0600); err != nil {
		t.Fatal(err)
	}
	return p
}

var small = Limits{MaxZip: 1 << 20, MaxUncompressed: 64 << 10, MaxFiles: 5}

func TestInspectDescribesAValidZip(t *testing.T) {
	file := write(t, Zip(t, entry{name: "logs/"}, entry{name: "logs/app.log", body: "erro 500 às 10h\n"}, entry{name: "prints/tela inicial.png", body: "png"}, entry{name: `exemplos\pedido.json`, body: "{}"}))
	a, err := Inspect(file, small)
	if err != nil {
		t.Fatal(err)
	}
	if a.Files != 3 || a.Uncompressed != int64(len("erro 500 às 10h\n")+3+2) || len(a.SHA256) != 64 || a.Size == 0 {
		t.Fatalf("%+v", a)
	}
	names := []string{}
	for _, e := range a.Entries {
		names = append(names, e.Name)
	}
	if strings.Join(names, ",") != "exemplos/pedido.json,logs/app.log,prints/tela inicial.png" {
		t.Fatal(names)
	}
	dest := filepath.Join(t.TempDir(), "anexos")
	if err := Extract(file, dest, a); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "logs", "app.log")); string(b) != "erro 500 às 10h\n" {
		t.Fatal(string(b))
	}
	if _, err := os.Stat(filepath.Join(dest, "exemplos", "pedido.json")); err != nil {
		t.Fatal("backslash path not normalized", err)
	}
}

func TestInspectRefusesUnsafeOrInvalidZips(t *testing.T) {
	zeros := strings.Repeat("0", 200<<10) // compresses to a few hundred bytes
	cases := map[string]struct {
		zip  []byte
		want string
	}{
		"not a zip":         {[]byte("isto não é um zip"), "não é um zip legível"},
		"empty":             {Zip(t), "não tem nenhum arquivo"},
		"only folders":      {Zip(t, entry{name: "a/"}), "não tem nenhum arquivo"},
		"parent dir":        {Zip(t, entry{name: "../fora.txt", body: "x"}), `".."`},
		"nested parent":     {Zip(t, entry{name: "a/../../fora.txt", body: "x"}), `".."`},
		"backslash parent":  {Zip(t, entry{name: `a\..\..\fora.txt`, body: "x"}), `".."`},
		"absolute":          {Zip(t, entry{name: "/etc/passwd", body: "x"}), "caminho absoluto"},
		"drive":             {Zip(t, entry{name: "C:/Windows/x.txt", body: "x"}), "caminho absoluto"},
		"symlink":           {Zip(t, entry{name: "link", body: "/etc/passwd", mode: os.ModeSymlink | 0777}), "link simbólico"},
		"device":            {Zip(t, entry{name: "dev", mode: os.ModeDevice | 0600}), "não é um arquivo comum"},
		"reserved name":     {Zip(t, entry{name: "logs/CON.txt", body: "x"}), "reservado"},
		"invalid char":      {Zip(t, entry{name: "ab:c.txt", body: "x"}), "caracteres não aceitos"},
		"control char":      {Zip(t, entry{name: "a\x01b.txt", body: "x"}), "caracteres não aceitos"},
		"trailing dot":      {Zip(t, entry{name: "pasta./a.txt", body: "x"}), "termina com ponto"},
		"invalid utf8":      {Zip(t, entry{name: "relat\xa2rio.txt", body: "x"}), "codificação inválida"},
		"case duplicate":    {Zip(t, entry{name: "Log.txt", body: "a"}, entry{name: "log.TXT", body: "b"}), "nomes repetidos"},
		"file and folder":   {Zip(t, entry{name: "a", body: "a"}, entry{name: "a/b.txt", body: "b"}), "arquivo e como pasta"},
		"folder then file":  {Zip(t, entry{name: "a/b.txt", body: "b"}, entry{name: "A", body: "a"}), "arquivo e como pasta"},
		"too many files":    {Zip(t, entry{name: "1", body: "x"}, entry{name: "2", body: "x"}, entry{name: "3", body: "x"}, entry{name: "4", body: "x"}, entry{name: "5", body: "x"}, entry{name: "6", body: "x"}), "mais de 5 arquivos"},
		"bomb single file":  {Zip(t, entry{name: "zeros.txt", body: zeros}), "descompactado excede"},
		"bomb many files":   {Zip(t, entry{name: "a", body: zeros[:40<<10]}, entry{name: "b", body: zeros[:40<<10]}), "descompactado excede"},
		"long path":         {Zip(t, entry{name: strings.Repeat("a/", 101) + "x", body: "x"}), "excede 200 caracteres"},
		"encrypted":         {raw(t, "segredo.txt", "x", 1, 0), "protegidos por senha"},
		"lying size":        {raw(t, "mentira.txt", strings.Repeat("y", 4096), 0, 10), "corrompido"},
		"unsupported codec": {raw(t, "bzip.txt", "x", 0, -12), "método de compressão"},
	}
	for name, c := range cases {
		_, err := Inspect(write(t, c.zip), small)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
	big := Zip(t, entry{name: "a", body: "x"})
	if _, err := Inspect(write(t, big), Limits{MaxZip: int64(len(big) - 1), MaxUncompressed: 1 << 20, MaxFiles: 5}); err == nil || !strings.Contains(err.Error(), "excede") {
		t.Fatal("zip above the size limit accepted", err)
	}
}

// raw writes one stored entry with control over the header: flags, a declared size
// different from the data (when declared > 0) or another method (when declared < 0).
func raw(t *testing.T, name, body string, flags uint16, declared int) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	h := &zip.FileHeader{Name: name, Method: zip.Store, Flags: flags, CRC32: crc32.ChecksumIEEE([]byte(body)), CompressedSize64: uint64(len(body)), UncompressedSize64: uint64(len(body))}
	if declared > 0 {
		h.UncompressedSize64 = uint64(declared)
	}
	if declared < 0 {
		h.Method = uint16(-declared)
	}
	f, err := w.CreateRaw(h)
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte(body))
	w.Close()
	return buf.Bytes()
}

func TestExtractRequiresTheValidatedZip(t *testing.T) {
	file := write(t, Zip(t, entry{name: "a.txt", body: "a"}, entry{name: "b.txt", body: "b"}))
	a, err := Inspect(file, small)
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "anexos")
	os.MkdirAll(dest, 0700)
	os.WriteFile(filepath.Join(dest, "velho.txt"), []byte("x"), 0600)
	if err := Extract(file, dest, a); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "velho.txt")); !os.IsNotExist(err) {
		t.Fatal("previous content kept")
	}
	changed := a
	changed.SHA256 = strings.Repeat("0", 64)
	if err := Extract(file, dest, changed); err == nil || !strings.Contains(err.Error(), "não corresponde") {
		t.Fatal("altered zip extracted", err)
	}
	fewer := a
	fewer.Files = 1
	if err := Extract(file, dest, fewer); err == nil {
		t.Fatal("zip with more files than recorded extracted")
	}
	if err := Extract(filepath.Join(t.TempDir(), "sumiu.zip"), dest, a); err == nil || !strings.Contains(err.Error(), "indisponível") {
		t.Fatal("missing zip", err)
	}
}

func TestCleanNameAndLimits(t *testing.T) {
	for in, want := range map[string]string{
		"material.zip":                    "material.zip",
		`C:\Users\ana\Desktop\logs.ZIP`:   "logs.ZIP",
		"/tmp/../prints <v2>.zip":         "prints _v2_.zip",
		" relatório: março.zip ":          "relatório_ março.zip",
		strings.Repeat("x", 200) + ".zip": strings.Repeat("x", 116) + ".zip",
	} {
		if got, err := CleanName(in); err != nil || got != want {
			t.Errorf("%q: got %q %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "material.rar", ".zip", "zip"} {
		if _, err := CleanName(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	t.Setenv("PRAXIS_ATTACHMENT_MAX_MB", "")
	if l := FromEnv(); l.MaxZip != 50<<20 || l.MaxUncompressed != 250<<20 || l.MaxFiles != 500 {
		t.Fatalf("%+v", l)
	}
	t.Setenv("PRAXIS_ATTACHMENT_MAX_MB", "10")
	if l := FromEnv(); l.MaxZip != 10<<20 || l.MaxUncompressed != 50<<20 {
		t.Fatalf("%+v", l)
	}
	if got := FromEnv().Describe(); got != "até 10,0 MB compactado, 50,0 MB descompactado e 500 arquivos" {
		t.Fatal(got)
	}
	t.Setenv("PRAXIS_ATTACHMENT_MAX_MB", "abc")
	if FromEnv().MaxZip != 50<<20 {
		t.Fatal("invalid value not ignored")
	}
}
