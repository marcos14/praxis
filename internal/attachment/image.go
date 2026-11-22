package attachment

import (
	"bytes"
	"io"
	"os"
	"path"
	"strings"
)

// ImageExt tells the raster type of an image by its first bytes, never by its name: ".png",
// ".jpg", ".gif", ".webp" or "" for anything else (SVG included: it can carry script).
func ImageExt(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		return ".png"
	case bytes.HasPrefix(head, []byte{0xff, 0xd8, 0xff}):
		return ".jpg"
	case bytes.HasPrefix(head, []byte("GIF87a")), bytes.HasPrefix(head, []byte("GIF89a")):
		return ".gif"
	case len(head) >= 12 && bytes.Equal(head[:4], []byte("RIFF")) && bytes.Equal(head[8:12], []byte("WEBP")):
		return ".webp"
	}
	return ""
}

// FileImageExt reads the first bytes of a file and tells its raster type (ImageExt).
func FileImageExt(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 16)
	n, _ := io.ReadFull(f, head)
	return ImageExt(head[:n])
}

// CleanImageName keeps the base name of an uploaded image without its extension, replacing
// characters that are not valid in file names, and adds ext (the real type). A pasted
// screenshot usually arrives as "image.png".
func CleanImageName(name, ext string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.TrimSuffix(name, path.Ext(name))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*%#&`, r) {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(name, "_"))
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	name = strings.Trim(name, ". ")
	if name == "" || reserved.MatchString(name) {
		name = "imagem"
	}
	return name + ext
}
