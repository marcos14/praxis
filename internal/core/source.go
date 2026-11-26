package core

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Sources of consultation (decision 31). A product lists other registered products as its
// sources: the stages of its demands read them, read-only and outside the workspace, at the
// commit frozen when the demand leaves the backlog. The registration is the allow list: a
// product only sees the products declared as its sources.

// Limits of the registration of sources.
const (
	MaxSlug          = 40
	MaxSources       = 10
	MaxSourcePurpose = 500 // characters; the purpose goes to the prompt
	MaxSourcePaths   = 20
)

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Source is a product that this product consults.
type Source struct {
	ProductID string `json:"product_id"`
	// Branch of the source product to read; empty: the target branch of the source product.
	Branch string `json:"branch,omitempty"`
	// Purpose says, in a short text that goes to the prompt, what the source is consulted for.
	Purpose string `json:"purpose"`
	// Paths limits the copy to the files matching one of the patterns (the syntax of the test
	// patterns). Empty: the whole repository.
	Paths []string `json:"paths,omitempty"`
	// Mode says when a demand receives the source: SourceAlways (empty means it too, the
	// registrations made before the field) or SourceOnDemand, only when the request mentions it
	// (@slug) or a human includes it later.
	Mode string `json:"mode,omitempty"`
}

// Modes of a source (decision 31, phase 2).
const (
	SourceAlways   = "always"
	SourceOnDemand = "on_demand"
)

// OnDemand reports whether the source reaches a demand only when asked for.
func (s Source) OnDemand() bool { return s.Mode == SourceOnDemand }

// UndeliveredSources are the "on demand" sources of the product frozen in the demand that are
// not among its frozen sources: the ones the prompt names only and a human may include.
func UndeliveredSources(d Demand) []Source {
	delivered := map[string]bool{}
	for _, s := range d.Sources {
		delivered[s.ProductID] = true
	}
	var out []Source
	for _, s := range d.Product.Sources {
		if s.OnDemand() && !delivered[s.ProductID] {
			out = append(out, s)
		}
	}
	return out
}

// SourceMention is a source the request of a demand mentions (@slug in the text or the
// structured field). The product ID is what selects the source, so a slug renamed after the
// mention changes nothing; Slug is the identifier as the request wrote it.
type SourceMention struct {
	ProductID string `json:"product_id"`
	Slug      string `json:"slug"`
}

// SourceInclusion is an "on demand" source a human included after the demand left the backlog
// (engine.IncludeSource). It is not part of the request: the mentions are.
type SourceInclusion struct {
	ProductID string `json:"product_id"`
	Slug      string `json:"slug"`
	By        string `json:"by"`
	At        string `json:"at"`
}

// DemandSource is a source frozen in a demand when it left the backlog: what was read from the
// registration of the source product then (URL, branch) and the commit resolved from it. The
// stages use only this; a later edit of the registration does not change the demand.
type DemandSource struct {
	ProductID  string   `json:"product_id"`
	Slug       string   `json:"slug"`
	Name       string   `json:"name"`
	RepoURL    string   `json:"repo_url"`
	Branch     string   `json:"branch"`
	Commit     string   `json:"commit"`
	Purpose    string   `json:"purpose"`
	Paths      []string `json:"paths,omitempty"`
	ResolvedAt string   `json:"resolved_at"`
}

// SourcesSupported is the single point that says whether a product can consult sources.
// Windows products cannot until the sources reach the VMs (decision 31, phase 3).
func SourcesSupported(p Product) error {
	if p.Windows() {
		return errors.New("fontes de consulta ainda não são suportadas em produtos Windows")
	}
	return nil
}

// accents maps the accented letters of Portuguese (and the other Latin-1 ones) to ASCII.
var accents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "å", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ç", "c", "ñ", "n", "ý", "y", "ÿ", "y",
)

// Slugify turns a product name into a slug: lowercase, without accents, words joined by
// hyphens. A name with no letter or digit gives "produto".
func Slugify(name string) string {
	s := accents.Replace(strings.ToLower(name))
	var b strings.Builder
	hyphen := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if hyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			hyphen = false
			continue
		}
		hyphen = true
	}
	slug := b.String()
	if len(slug) > MaxSlug {
		slug = strings.TrimRight(slug[:MaxSlug], "-")
	}
	if slug == "" {
		slug = "produto"
	}
	return slug
}

// UniqueSlug is the slug of name not in taken, with a numeric suffix when needed.
func UniqueSlug(name string, taken map[string]bool) string {
	base := Slugify(name)
	if !taken[base] {
		return base
	}
	for n := 2; ; n++ {
		suffix := "-" + strconv.Itoa(n)
		slug := base
		if len(slug)+len(suffix) > MaxSlug {
			slug = strings.TrimRight(slug[:MaxSlug-len(suffix)], "-")
		}
		if !taken[slug+suffix] {
			return slug + suffix
		}
	}
}

// ValidateSlug checks the format of a slug; uniqueness is checked against the registration
// (CheckSources).
func ValidateSlug(slug string) error {
	if len(slug) > MaxSlug || !slugPattern.MatchString(slug) {
		return fmt.Errorf("identificador curto (slug) inválido: use minúsculas, números e hífen, até %d caracteres", MaxSlug)
	}
	return nil
}

// ValidPattern reports whether a file pattern (test patterns, gate paths, source paths) stays
// inside the repository.
func ValidPattern(pattern string) bool {
	return !strings.Contains(pattern, "..") && !strings.HasPrefix(pattern, "/") && !strings.Contains(pattern, "\\")
}

// validateSources normalizes and checks the sources of a product on their own; CheckSources
// checks them against the other products.
func validateSources(p *Product) error {
	if len(p.Sources) == 0 {
		p.Sources = nil
		return nil
	}
	if err := SourcesSupported(*p); err != nil {
		return err
	}
	if len(p.Sources) > MaxSources {
		return fmt.Errorf("cadastre até %d fontes de consulta", MaxSources)
	}
	seen := map[string]bool{}
	for i := range p.Sources {
		s := &p.Sources[i]
		s.ProductID = strings.TrimSpace(s.ProductID)
		s.Branch = strings.TrimSpace(s.Branch)
		s.Purpose = strings.TrimSpace(s.Purpose)
		switch s.Mode = strings.TrimSpace(s.Mode); s.Mode {
		case "":
			s.Mode = SourceAlways
		case SourceAlways, SourceOnDemand:
		default:
			return errors.New("modo inválido numa fonte de consulta: use always (sempre) ou on_demand (quando pedida)")
		}
		if s.ProductID == "" {
			return errors.New("escolha o produto de cada fonte de consulta")
		}
		if s.ProductID == p.ID {
			return errors.New("um produto não pode ser fonte de consulta dele mesmo")
		}
		if seen[s.ProductID] {
			return errors.New("o mesmo produto aparece mais de uma vez nas fontes de consulta")
		}
		seen[s.ProductID] = true
		if s.Branch != "" && (strings.HasPrefix(s.Branch, "-") || strings.ContainsAny(s.Branch, " \t\r\n~^:?*[\\")) {
			return errors.New("branch inválida numa fonte de consulta")
		}
		if s.Purpose == "" || utf8.RuneCountInString(s.Purpose) > MaxSourcePurpose {
			return fmt.Errorf("descreva a finalidade de cada fonte de consulta (até %d caracteres)", MaxSourcePurpose)
		}
		paths := []string{}
		for _, pattern := range s.Paths {
			if pattern = strings.TrimSpace(pattern); pattern == "" {
				continue
			}
			if !ValidPattern(pattern) {
				return errors.New("pasta inválida numa fonte de consulta: " + pattern)
			}
			paths = append(paths, pattern)
		}
		if len(paths) > MaxSourcePaths {
			return fmt.Errorf("cada fonte de consulta aceita até %d pastas", MaxSourcePaths)
		}
		s.Paths = paths
		if len(paths) == 0 {
			s.Paths = nil
		}
	}
	return nil
}

// CheckSources checks a product against the registration (all the products, the product
// itself included or not): its slug is not taken by another product and each source is
// another registered product.
func CheckSources(p Product, products []Product) error {
	byID := map[string]Product{}
	for _, other := range products {
		if other.ID == p.ID {
			continue
		}
		byID[other.ID] = other
		if other.Slug == p.Slug {
			return fmt.Errorf("o identificador curto %q já é usado pelo produto %s", p.Slug, other.Name)
		}
	}
	for _, s := range p.Sources {
		if _, ok := byID[s.ProductID]; !ok {
			return errors.New("fonte de consulta aponta para um produto que não está cadastrado")
		}
	}
	return nil
}
