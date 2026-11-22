package attachment

import "testing"

// The type of an image comes from its first bytes, never from its name; SVG and text are not images.
func TestImageExtAndCleanImageName(t *testing.T) {
	for head, want := range map[string]string{
		"\x89PNG\r\n\x1a\nrest":        ".png",
		"\xff\xd8\xff\xe0rest":         ".jpg",
		"GIF87arest":                   ".gif",
		"GIF89arest":                   ".gif",
		"RIFF\x00\x00\x00\x00WEBPVP8 ": ".webp",
		"RIFF\x00\x00\x00\x00WAVEfmt ": "",
		"<svg xmlns=":                  "",
		"\x89PNG":                      "",
		"":                             "",
	} {
		if got := ImageExt([]byte(head)); got != want {
			t.Errorf("%q: %q, want %q", head, got, want)
		}
	}
	for name, want := range map[string]string{
		"image.png":                     "image.png",
		`C:\Users\ana\tela <nova>.jpeg`: "tela _nova_.png",
		"../../etc/passwd.png":          "passwd.png",
		"CON.png":                       "imagem.png",
		"...png":                        "imagem.png",
		"":                              "imagem.png",
		"a%2Fb#c&d.png":                 "a_2Fb_c_d.png",
	} {
		if got := CleanImageName(name, ".png"); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}
