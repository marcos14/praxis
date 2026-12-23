package core

import (
	"strings"
	"unicode"
)

// Privacy is the section of the registration of a product that says what its stages may reach
// beyond the registered environment (decision 109). Both options are off by default. They are
// read from the current registration when a stage starts and when its report is evaluated, like
// the catalog of databases; they are not part of any identity of the environment, so turning one
// on or off rotates no revision and drops no proof.
type Privacy struct {
	// OutsideDatabases: the stages may reach a database the request or a person's notes name and
	// that is not in the catalog; it never becomes the database of the demand. The analysis only
	// reads it, to understand the case. Development, testing and review use it to confirm the fix
	// there, after it is proven on the registered database, and may write in it (decision 110: by
	// the owner's premise, a database named in a request is disposable). Automated tests and
	// official checks stay on the registered databases. All of it is a rule given to the agent: the
	// controller blocks no access nor write in that database.
	OutsideDatabases bool `json:"outside_databases"`
	// WebSearch: the stages receive the web search and page fetch tools of the harness (Claude
	// Code only). Off does not block the network of the machine of the stage.
	WebSearch bool `json:"web_search"`
}

// OutsideDatabases says the product lets its stages reach a database outside its catalog.
func (p Product) OutsideDatabases() bool { return p.Privacy != nil && p.Privacy.OutsideDatabases }

// WebSearch says the product gives its stages the web tools of the harness.
func (p Product) WebSearch() bool { return p.Privacy != nil && p.Privacy.WebSearch }

// OutsideDatabaseStage is a stage that may reach a database outside the catalog when the product
// allows it: every stage an agent runs (decision 110; before it, only the analysis and the
// review).
func OutsideDatabaseStage(s Stage) bool {
	return s == Analysis || s == Development || s == Testing || s == Review
}

// OutsideDatabaseWrites says the stage may write in that database: the ones that work with the
// delivery (development, testing and review), to confirm the fix there. The analysis only reads,
// so the scenario someone prepared reaches the development whole.
func OutsideDatabaseWrites(s Stage) bool { return s == Development || s == Testing || s == Review }

// CleanPrivacy drops a section with both options off: the registration stays as it was before
// the section existed.
func CleanPrivacy(p *Product) {
	if p.Privacy != nil && !p.Privacy.OutsideDatabases && !p.Privacy.WebSearch {
		p.Privacy = nil
	}
}

// PrivacyChanges are the options a save turned on or off, for the record of the save.
func PrivacyChanges(old, p Product) []string {
	var out []string
	for _, o := range []struct {
		before, after bool
		name          string
	}{{old.OutsideDatabases(), p.OutsideDatabases(), "acesso a bases fora das cadastradas"}, {old.WebSearch(), p.WebSearch(), "busca na internet"}} {
		if o.before != o.after {
			out = append(out, o.name+map[bool]string{true: " ligada", false: " desligada"}[o.after])
		}
	}
	return out
}

// OutsideDatabaseName is the public name of a database a stage declared outside the catalog, for
// the history and the item of a hold: the reference when it is a plain name, else the first word
// that ends in .FDB (a sentence such as "NAME.FDB (where it is)", or an address ending in the file),
// else the file name at the end of a path; empty when there is none (a sentence without such a word,
// or "host:name", whose parts could be a user and a password). An address, a path, a user or a
// password never goes to the history.
func OutsideDatabaseName(reference string) string {
	reference = strings.TrimSpace(reference)
	if _, err := NormalizeDatabaseAlias(reference); err == nil {
		return reference
	}
	for _, word := range databaseWords(reference) {
		if strings.HasSuffix(strings.ToLower(word), ".fdb") {
			return word
		}
	}
	return pathFileName(reference)
}

// OutsideDatabaseKeys are the strong names of a reference to a database outside the catalog,
// normalized as the catalog compares names: the reference when it is a plain name, every word that
// ends in .FDB, and the file name at the end of a path. A common word of a sentence ("base", "no",
// "chamado") is never one.
func OutsideDatabaseKeys(reference string) []string {
	reference = strings.TrimSpace(reference)
	var keys []string
	add := func(name string) {
		if key, err := NormalizeDatabaseAlias(name); err == nil && !Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	add(reference)
	for _, word := range databaseWords(reference) {
		if strings.HasSuffix(strings.ToLower(word), ".fdb") {
			add(word)
		}
	}
	add(pathFileName(reference))
	return keys
}

// SameOutsideDatabase says two references name the same database outside the catalog: they share a
// strong name, or the strong name of one is a whole word of the other ("base NAME do chamado"). Two
// sentences that share only common words are different databases.
func SameOutsideDatabase(a, b string) bool {
	ka, kb := OutsideDatabaseKeys(a), OutsideDatabaseKeys(b)
	wa, wb := databaseWordKeys(a), databaseWordKeys(b)
	for _, k := range ka {
		if Contains(kb, k) || wb[k] {
			return true
		}
	}
	for _, k := range kb {
		if wa[k] {
			return true
		}
	}
	return false
}

// databaseWords are the words of text that could be a database name, with the spelling in the text.
func databaseWords(text string) []string {
	var out []string
	for _, word := range strings.FieldsFunc(text, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '_' && c != '-' && c != '.'
	}) {
		if word = strings.Trim(word, ".-"); word != "" {
			out = append(out, word)
		}
	}
	return out
}

// databaseWordKeys are the normalized words of text, for a strong name found as a whole word.
func databaseWordKeys(text string) map[string]bool {
	out := map[string]bool{}
	for _, word := range databaseWords(text) {
		if key, err := NormalizeDatabaseAlias(word); err == nil {
			out[key] = true
		}
	}
	return out
}

// pathFileName is the file name at the end of a path (after / or \), when it is a plain name.
func pathFileName(reference string) string {
	i := strings.LastIndexAny(reference, `/\`)
	if i < 0 {
		return ""
	}
	last := strings.TrimSpace(reference[i+1:])
	if _, err := NormalizeDatabaseAlias(last); err != nil {
		return ""
	}
	return last
}
