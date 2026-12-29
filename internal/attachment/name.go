package attachment

import (
	"path"
	"strings"
	"unicode/utf8"
)

const (
	maxFileName      = 100 // characters of a name made by CleanFileName
	maxFileNameBytes = 200 // and its bytes: checkName refuses more than 255
)

// CleanFileName makes, from the name a file has somewhere else (a card of a board), a name it
// can have inside an attachment: the base name, with the characters a Windows guest refuses
// replaced, without spaces or dots at the ends, at most 100 characters with the extension kept.
// A name with nothing left becomes fallback. checkName accepts the result when it accepts
// fallback.
func CleanFileName(name, fallback string) string {
	name = path.Base(strings.ReplaceAll(strings.ToValidUTF8(name, "_"), `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.Trim(name, ". ")
	ext := path.Ext(name)
	if utf8.RuneCountInString(ext) > 20 {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)
	for utf8.RuneCountInString(stem)+utf8.RuneCountInString(ext) > maxFileName || len(stem)+len(ext) > maxFileNameBytes {
		_, size := utf8.DecodeLastRuneInString(stem)
		if size == 0 {
			break
		}
		stem = stem[:len(stem)-size]
	}
	stem = strings.TrimRight(stem, ". ")
	if stem == "" {
		return fallback
	}
	if name = stem + ext; reserved.MatchString(name) {
		name = "_" + name
	}
	return name
}
