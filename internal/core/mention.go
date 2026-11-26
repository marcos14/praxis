package core

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Mentions of sources in the request (decision 31, phase 2). A request names the sources of its
// product it needs with @slug, in the text (title, description, acceptance criteria) or in the
// structured field of the demand. The registration of the product is the allow list: a mention
// of another registered product is refused, never ignored.

// MentionError refuses a request that mentions a source outside the list of its product.
type MentionError struct{ msg string }

func (e *MentionError) Error() string { return e.msg }

// mentionGlue are the characters that, right before "@", make it part of a word: an e-mail
// (algo@dominio), a path or URL (/@x), another mention (@@x).
func mentionGlue(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_.-+@/\\=&%#~", r)
}

func slugByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-'
}

// ExtractMentions finds the @slug candidates of the texts, lowercase, each once, in order of
// appearance. A candidate is "@" at the start of the text or after a character that does not
// glue it to a word, followed by letters, digits and hyphens (a final hyphen is punctuation),
// and ending the word: "@erp," and "@erp." are mentions, "user@erp", "@erp.com" and "@erp_x" are
// not. Whether a candidate is a product is up to ResolveMentions.
func ExtractMentions(texts ...string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, text := range texts {
		for i := 0; i < len(text); i++ {
			if text[i] != '@' {
				continue
			}
			if r, _ := utf8.DecodeLastRuneInString(text[:i]); i > 0 && mentionGlue(r) {
				continue
			}
			j := i + 1
			for j < len(text) && slugByte(text[j]) {
				j++
			}
			end := j
			for end > i+1 && text[end-1] == '-' {
				end--
			}
			if end == i+1 || end-i-1 > MaxSlug {
				continue
			}
			if j < len(text) {
				r, _ := utf8.DecodeRuneInString(text[j:])
				if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '@' {
					continue
				}
				// "@dominio.com" is a domain; "@erp." ends a sentence.
				if r == '.' && j+1 < len(text) && slugByte(text[j+1]) && text[j+1] != '-' {
					continue
				}
			}
			slug := strings.ToLower(text[i+1 : end])
			if !seen[slug] {
				seen[slug] = true
				out = append(out, slug)
			}
		}
	}
	return out
}

// ResolveMentions checks the mentions of a request against the sources of its product (p, as
// frozen in the demand) and translates each slug to a product with the current registration
// (products). explicit is the structured field; texts are the title, the description and the
// acceptance criteria. previous are the mentions the demand already had: a slug renamed after
// it was mentioned still points to the same product while no other product takes it.
//
// Refused, with the slug in the message: a mention of a registered product that is not a source
// of p, and a slug of the structured field that is no product at all (or p itself). In the text,
// @word that is no product slug is not a mention (an e-mail, a user, a note), nor is the slug of
// p itself. The result follows the order of the sources of p.
func ResolveMentions(p Product, explicit []string, previous []SourceMention, products []Product, texts ...string) ([]SourceMention, error) {
	bySlug, byID := map[string]Product{}, map[string]Product{}
	for _, other := range products {
		byID[other.ID] = other
		if other.Slug != "" {
			bySlug[other.Slug] = other
		}
	}
	renamed := map[string]string{}
	for _, m := range previous {
		if _, taken := bySlug[m.Slug]; !taken && m.Slug != "" {
			renamed[m.Slug] = m.ProductID
		}
	}
	listed := map[string]bool{}
	for _, s := range p.Sources {
		listed[s.ProductID] = true
	}
	chosen := map[string]string{}
	check := func(slug string, field bool) error {
		slug = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(slug), "@"))
		if slug == "" {
			return nil
		}
		id := renamed[slug]
		if other, ok := bySlug[slug]; ok {
			id = other.ID
		}
		switch {
		case id == "" && field:
			return &MentionError{fmt.Sprintf("@%s não é o identificador curto de nenhum produto cadastrado", slug)}
		case id == "":
			return nil
		case id == p.ID && field:
			return &MentionError{fmt.Sprintf("@%s é o próprio produto da demanda, não uma fonte de consulta dele", slug)}
		case id == p.ID:
			return nil
		case !listed[id]:
			return &MentionError{fmt.Sprintf("o pedido menciona @%s (%s), que não é fonte de consulta do produto %s; %s", slug, byID[id].Name, p.Name, sourceSlugs(p, byID))}
		}
		if _, ok := chosen[id]; !ok {
			chosen[id] = slug
		}
		return nil
	}
	for _, slug := range explicit {
		if err := check(slug, true); err != nil {
			return nil, err
		}
	}
	for _, slug := range ExtractMentions(texts...) {
		if err := check(slug, false); err != nil {
			return nil, err
		}
	}
	var out []SourceMention
	for _, s := range p.Sources {
		if slug, ok := chosen[s.ProductID]; ok {
			out = append(out, SourceMention{ProductID: s.ProductID, Slug: slug})
		}
	}
	return out, nil
}

// sourceSlugs lists the sources of p for an error message.
func sourceSlugs(p Product, byID map[string]Product) string {
	if len(p.Sources) == 0 {
		return "ele não tem fontes de consulta"
	}
	slugs := []string{}
	for _, s := range p.Sources {
		if other, ok := byID[s.ProductID]; ok && other.Slug != "" {
			slugs = append(slugs, "@"+other.Slug)
		}
	}
	return "as fontes dele são " + strings.Join(slugs, ", ")
}

// SameMentions reports whether two lists mention the same products.
func SameMentions(a, b []SourceMention) bool {
	if len(a) != len(b) {
		return false
	}
	ids := map[string]bool{}
	for _, m := range a {
		ids[m.ProductID] = true
	}
	for _, m := range b {
		if !ids[m.ProductID] {
			return false
		}
	}
	return true
}

// MentionList describes mentions for events: "@a, @b" or "nenhuma".
func MentionList(list []SourceMention) string {
	if len(list) == 0 {
		return "nenhuma"
	}
	parts := []string{}
	for _, m := range list {
		parts = append(parts, "@"+m.Slug)
	}
	return strings.Join(parts, ", ")
}
