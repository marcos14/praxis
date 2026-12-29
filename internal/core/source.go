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
// commit frozen when the demand leaves the backlog, on both platforms (a container mounts them,
// a Windows VM receives a copy: runner/vmsources.go). The registration is the allow list: a
// product only sees the products declared as its sources. A source of compilation (phase 4) is
// always delivered, also to the gates, at the path the project expects beside the workspace.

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
	// Use says what the source is for: SourceConsult (empty means it too) or SourceBuild, a
	// source the project needs to compile, delivered also to the gates at Path.
	Use string `json:"use,omitempty"`
	// Path is where the project expects a source of compilation, relative to the workspace and
	// outside it (BuildPath: "../lib-comum"). Empty for a source of consultation.
	Path string `json:"path,omitempty"`
}

// Modes of a source (decision 31, phase 2).
const (
	SourceAlways   = "always"
	SourceOnDemand = "on_demand"
)

// Uses of a source (decision 31, phase 4).
const (
	SourceConsult = "consult"
	SourceBuild   = "build"
)

// OnDemand reports whether the source reaches a demand only when asked for.
func (s Source) OnDemand() bool { return s.Mode == SourceOnDemand }

// Build reports whether the project compiles with the source: it goes also to the gates, at Path.
func (s Source) Build() bool { return s.Use == SourceBuild }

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
	ProductID string   `json:"product_id"`
	Slug      string   `json:"slug"`
	Name      string   `json:"name"`
	RepoURL   string   `json:"repo_url"`
	Branch    string   `json:"branch"`
	Commit    string   `json:"commit"`
	Purpose   string   `json:"purpose"`
	Paths     []string `json:"paths,omitempty"`
	// Use and Path as in the registration of the product frozen in the demand (Source).
	Use        string `json:"use,omitempty"`
	Path       string `json:"path,omitempty"`
	ResolvedAt string `json:"resolved_at"`
}

// Build reports whether the frozen source is one of compilation.
func (s DemandSource) Build() bool { return s.Use == SourceBuild }

// MaxBuildPath bounds the path of a source of compilation.
const MaxBuildPath = 120

// buildSegment is one folder of the path of a source of compilation: letters, digits, dot,
// hyphen and underscore, not starting with a dot or a hyphen. A name both a container and
// Windows create the same way, which neither the shell nor cmd reads as something else.
var buildSegment = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// reservedBuild are the folders beside the workspace that a source of compilation can neither be
// nor be inside: the ones of the platform in a container (/<name>) and in a Windows VM
// (C:\w\<name>), the system folders of a container and the scratch folders the prompts suggest.
// Compared without case: Windows does not tell them apart.
var reservedBuild = map[string]bool{
	"workspace": true, "workspace.out.zip": true, "input": true, "out": true, "output": true, "auth": true,
	"progress": true, "fontes": true, "fontes.estado": true, "robo": true, "navegador": true, "claude": true,
	"alive.cmd": true, "rascunho": true, "prototipo": true, "atual": true, "homologacao": true,
	"bin": true, "boot": true, "dev": true, "etc": true, "home": true, "lib": true, "lib32": true, "lib64": true,
	"libx32": true, "media": true, "mnt": true, "opt": true, "proc": true, "root": true, "run": true, "sbin": true,
	"srv": true, "sys": true, "tmp": true, "usr": true, "var": true,
	"windows": true, "users": true, "programdata": true,
}

// windowsDevice matches the names Windows reserves for devices, with or without an extension.
var windowsDevice = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)

// BuildPath normalizes and checks where the project expects a source of compilation: a path
// relative to the workspace that leaves it by one level ("../lib-comum", "../libs/comum"; a
// backslash is read as a slash), resolved by its text, never by following a link. It is beside
// the workspace (in the folder that holds it: the root of a container, C:\w of a VM), never
// above it, and never one of the folders of the platform or inside one (reservedBuild).
func BuildPath(raw string) (string, error) {
	p := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/"), "/")
	invalid := func(why string) (string, error) {
		return "", fmt.Errorf("caminho inválido numa fonte de compilação (%s): %s", raw, why)
	}
	if p == "" {
		return invalid("informe o caminho relativo ao workspace, como ../lib-comum")
	}
	if len(p) > MaxBuildPath {
		return invalid(fmt.Sprintf("até %d caracteres", MaxBuildPath))
	}
	rest, ok := strings.CutPrefix(p, "../")
	if !ok {
		return invalid("deve começar com ../: a fonte fica fora do workspace, ao lado dele")
	}
	for i, part := range strings.Split(rest, "/") {
		switch {
		case part == "..":
			return invalid("só um nível acima do workspace: ../pasta")
		case !buildSegment.MatchString(part) || strings.HasSuffix(part, "."):
			return invalid("use letras, números, ponto, hífen e sublinhado em cada pasta, sem espaço e sem começar com ponto")
		case windowsDevice.MatchString(part):
			return invalid("nome reservado do Windows: " + part)
		case i == 0 && reservedBuild[strings.ToLower(part)]:
			return invalid("pasta da plataforma ou do sistema: " + part)
		}
	}
	return p, nil
}

// CheckBuildPaths checks that no two sources of compilation are at the same folder or one inside
// the other (without case, as Windows compares). The paths are already normalized (BuildPath).
func CheckBuildPaths(paths []string) error {
	for i, a := range paths {
		for _, b := range paths[i+1:] {
			x, y := strings.ToLower(a), strings.ToLower(b)
			if x == y || strings.HasPrefix(x, y+"/") || strings.HasPrefix(y, x+"/") {
				return fmt.Errorf("duas fontes de compilação no mesmo caminho ou uma dentro da outra: %s e %s", a, b)
			}
		}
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

// Fold is s as a search compares it: lowercase and without accents.
func Fold(s string) string { return accents.Replace(strings.ToLower(s)) }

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
	if len(p.Sources) > MaxSources {
		return fmt.Errorf("cadastre até %d fontes de consulta", MaxSources)
	}
	seen := map[string]bool{}
	var builds []string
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
		switch s.Use = strings.TrimSpace(s.Use); s.Use {
		case "":
			s.Use = SourceConsult
			fallthrough
		case SourceConsult:
			if strings.TrimSpace(s.Path) != "" {
				return errors.New("o caminho no projeto só vale para uma fonte de compilação; uma fonte de consulta fica na pasta das fontes")
			}
			s.Path = ""
		case SourceBuild:
			// The gates need it in every demand: "on demand" would leave a build without it.
			if s.OnDemand() {
				return errors.New("uma fonte de compilação é sempre entregue: use o modo always (sempre)")
			}
			path, err := BuildPath(s.Path)
			if err != nil {
				return err
			}
			s.Path = path
			builds = append(builds, path)
		default:
			return errors.New("uso inválido numa fonte: use consult (consulta) ou build (compilação)")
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
	return CheckBuildPaths(builds)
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
