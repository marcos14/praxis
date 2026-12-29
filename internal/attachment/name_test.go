package attachment

import (
	"strings"
	"testing"
)

// A name that comes from elsewhere becomes one a file can have inside an attachment: the base
// name, without what a Windows guest refuses, short enough, with its extension.
func TestCleanFileName(t *testing.T) {
	for name, want := range map[string]string{
		"conta 12.pdf":          "conta 12.pdf",
		`C:\Users\ana\tela.png`: "tela.png",
		"pasta/sub/nota.xml":    "nota.xml",
		`a<b>c:d"e|f?g*h.txt`:   "a_b_c_d_e_f_g_h.txt",
		"  relatório final .  ": "relatório final",
		"con.txt":               "_con.txt",
		"NUL":                   "_NUL",
		"LPT1.log":              "_LPT1.log",
		".env":                  "env",
		"linha\nquebrada\t.txt": "linha_quebrada_.txt",
		"inv\xff\xfelido.bin":   "inv_lido.bin",
		"":                      "arquivo",
		"...":                   "arquivo",
		" . ":                   "arquivo",
		"/":                     "_",
		"sem.extensao.muito.longa.aaaaaaaaaaaaaaaaaaaaaaaaaa": "sem.extensao.muito.longa.aaaaaaaaaaaaaaaaaaaaaaaaaa",
	} {
		got := CleanFileName(name, "arquivo")
		if got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
		if err := checkName(got); err != nil {
			t.Errorf("%q: %q refused: %v", name, got, err)
		}
	}
	// A long name is cut with its extension kept, in characters and in bytes.
	long := CleanFileName(strings.Repeat("a", 300)+".pdf", "arquivo")
	if len([]rune(long)) != maxFileName || !strings.HasSuffix(long, ".pdf") || checkName(long) != nil {
		t.Fatal(long)
	}
	wide := CleanFileName(strings.Repeat("語", 150)+".png", "arquivo")
	if len(wide) > maxFileNameBytes || !strings.HasSuffix(wide, ".png") || !strings.HasPrefix(wide, "語") || checkName(wide) != nil {
		t.Fatal(len(wide), wide)
	}
	if got := CleanFileName("", ""); got != "" {
		t.Fatal(got)
	}
}
