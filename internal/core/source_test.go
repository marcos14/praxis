package core

import (
	"strings"
	"testing"
)

func TestSlugify(t *testing.T) {
	for name, want := range map[string]string{
		"ERP Desktop":                   "erp-desktop",
		"Integração & Ações (Produção)": "integracao-acoes-producao",
		"  --Chat--  ":                  "chat",
		"Ünïcode çãõ 2":                 "unicode-cao-2",
		"???":                           "produto",
		strings.Repeat("a", 60):         strings.Repeat("a", MaxSlug),
	} {
		if got := Slugify(name); got != want || ValidateSlug(got) != nil {
			t.Fatalf("%q: %q, want %q", name, got, want)
		}
	}
	taken := map[string]bool{"erp": true, "erp-2": true}
	if got := UniqueSlug("ERP", taken); got != "erp-3" {
		t.Fatal(got)
	}
	long := strings.Repeat("b", MaxSlug)
	if got := UniqueSlug(long, map[string]bool{long: true}); got != strings.Repeat("b", MaxSlug-2)+"-2" || ValidateSlug(got) != nil {
		t.Fatal(got)
	}
	for _, bad := range []string{"ERP", "erp_web", "-erp", "erp-", "erp--web", "erp web", strings.Repeat("a", MaxSlug+1)} {
		if ValidateSlug(bad) == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func sourceProduct() Product {
	return Product{ID: "web", Name: "ERP Web", Slug: "erp-web", RepoURL: "https://example.com/web.git", BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "org/web", Checks: []Check{{Name: "unit", Kind: "unit", Command: "npm test"}}}
}

func TestValidateSources(t *testing.T) {
	p := sourceProduct()
	p.Sources = []Source{{ProductID: " erp ", Branch: " release ", Purpose: "  Regras de cálculo do ERP  ", Paths: []string{" src/** ", "", "docs/*.md"}}}
	if err := ValidateProduct(&p); err != nil {
		t.Fatal(err)
	}
	if s := p.Sources[0]; s.ProductID != "erp" || s.Branch != "release" || s.Purpose != "Regras de cálculo do ERP" || strings.Join(s.Paths, ",") != "src/**,docs/*.md" || s.Mode != SourceAlways || s.OnDemand() {
		t.Fatalf("%+v", s)
	}
	// Empty mode is "always" (registrations made before the field); "on_demand" is kept.
	p.Sources = []Source{{ProductID: "erp", Purpose: "x", Mode: " on_demand "}, {ProductID: "api", Purpose: "y", Mode: "always"}}
	if err := ValidateProduct(&p); err != nil || !p.Sources[0].OnDemand() || p.Sources[1].OnDemand() {
		t.Fatal(err, p.Sources)
	}
	if (Source{}).OnDemand() {
		t.Fatal("empty mode is on demand")
	}
	cases := map[string]func(*Product){
		"dele mesmo": func(p *Product) { p.Sources = []Source{{ProductID: "web", Purpose: "x"}} },
		"mais de uma vez": func(p *Product) {
			p.Sources = []Source{{ProductID: "erp", Purpose: "x"}, {ProductID: "erp", Purpose: "y"}}
		},
		"finalidade": func(p *Product) { p.Sources = []Source{{ProductID: "erp"}} },
		"finalidade longa": func(p *Product) {
			p.Sources = []Source{{ProductID: "erp", Purpose: strings.Repeat("x", MaxSourcePurpose+1)}}
		},
		"pasta ..": func(p *Product) {
			p.Sources = []Source{{ProductID: "erp", Purpose: "x", Paths: []string{"../fora/**"}}}
		},
		"pasta absoluta":   func(p *Product) { p.Sources = []Source{{ProductID: "erp", Purpose: "x", Paths: []string{"/etc/**"}}} },
		"barra invertida":  func(p *Product) { p.Sources = []Source{{ProductID: "erp", Purpose: "x", Paths: []string{`src\**`}}} },
		"branch":           func(p *Product) { p.Sources = []Source{{ProductID: "erp", Purpose: "x", Branch: "-x"}} },
		"modo":             func(p *Product) { p.Sources = []Source{{ProductID: "erp", Purpose: "x", Mode: "sometimes"}} },
		"sem produto":      func(p *Product) { p.Sources = []Source{{Purpose: "x"}} },
		"slug":             func(p *Product) { p.Slug = "ERP Web" },
		"sem verificações": func(p *Product) { p.Checks = nil },
	}
	for name, change := range cases {
		p := sourceProduct()
		p.Sources = []Source{{ProductID: "erp", Purpose: "consulta"}}
		change(&p)
		if err := ValidateProduct(&p); err == nil {
			t.Fatal("accepted:", name)
		}
	}
	// A Windows product consults sources too (decision 31, phase 3), and is valid without them.
	w := sourceProduct()
	w.Platform, w.VMImage = "windows", "win11"
	if err := ValidateProduct(&w); err != nil {
		t.Fatal(err)
	}
	w.Sources = []Source{{ProductID: "erp", Purpose: "consulta", Mode: SourceOnDemand, Paths: []string{"src/**"}}}
	if err := ValidateProduct(&w); err != nil || len(w.Sources) != 1 || w.Sources[0].Mode != SourceOnDemand {
		t.Fatal(w.Sources, err)
	}
}

// Phase 4: a source of compilation is always delivered and sits where the project expects it,
// one level above the workspace, never at a folder of the platform, of the system or of another
// source of compilation; a source of consultation has no path.
func TestValidateBuildSources(t *testing.T) {
	p := sourceProduct()
	p.Sources = []Source{{ProductID: "lib", Purpose: "componentes", Use: " build ", Path: ` ..\Libs\Comum\ `}, {ProductID: "erp", Purpose: "consulta"}}
	if err := ValidateProduct(&p); err != nil {
		t.Fatal(err)
	}
	if s := p.Sources[0]; !s.Build() || s.Path != "../Libs/Comum" || s.Mode != SourceAlways {
		t.Fatalf("%+v", s)
	}
	if s := p.Sources[1]; s.Build() || s.Use != SourceConsult || s.Path != "" {
		t.Fatalf("%+v", s)
	}
	for _, good := range []string{"../lib-comum", "../lib_comum/v1.2", "../workspace2", "../Componentes/Terceiros/x"} {
		if got, err := BuildPath(good); err != nil || got != good {
			t.Fatal(good, got, err)
		}
	}
	for bad, why := range map[string]string{
		"":                 "informe o caminho",
		"lib-comum":        "deve começar com ../",
		"./lib":            "deve começar com ../",
		"/lib-comum":       "deve começar com ../",
		"C:/w/lib":         "deve começar com ../",
		"..":               "deve começar com ../",
		"../":              "deve começar com ../",
		"../../lib":        "só um nível",
		"../libs/../x":     "só um nível",
		"../libs/./x":      "letras, números",
		"../lib comum":     "letras, números",
		"../.oculta":       "letras, números",
		"../-x":            "letras, números",
		"../lib.":          "letras, números",
		"../libs//x":       "letras, números",
		"../lib:x":         "letras, números",
		"../NUL":           "reservado do Windows",
		"../libs/com1.txt": "reservado do Windows",
		"../workspace":     "da plataforma",
		"../Workspace/x":   "da plataforma",
		"../fontes":        "da plataforma",
		"../Fontes/erp":    "da plataforma",
		"../input":         "da plataforma",
		"../out":           "da plataforma",
		"../auth":          "da plataforma",
		"../progress":      "da plataforma",
		"../robo":          "da plataforma",
		"../fontes.estado": "da plataforma",
		"../usr":           "do sistema",
		"../lib":           "do sistema",
		"../tmp/x":         "do sistema",
		"../Windows":       "do sistema",
		"../" + strings.Repeat("a", MaxBuildPath): "caracteres",
	} {
		if _, err := BuildPath(bad); err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("%q: %v (want %q)", bad, err, why)
		}
	}
	if err := CheckBuildPaths([]string{"../libs/a", "../libs/b", "../libsx"}); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][]string{{"../comum", "../comum"}, {"../comum", "../COMUM"}, {"../libs", "../libs/comum"}, {"../Libs/Comum/x", "../libs/comum"}} {
		if CheckBuildPaths(pair) == nil {
			t.Fatal("overlap accepted:", pair)
		}
	}
	cases := map[string][]Source{
		"quando pedida":       {{ProductID: "lib", Purpose: "x", Use: SourceBuild, Mode: SourceOnDemand, Path: "../comum"}},
		"sem caminho":         {{ProductID: "lib", Purpose: "x", Use: SourceBuild}},
		"caminho inválido":    {{ProductID: "lib", Purpose: "x", Use: SourceBuild, Path: "../../comum"}},
		"caminho na consulta": {{ProductID: "lib", Purpose: "x", Path: "../comum"}},
		"uso":                 {{ProductID: "lib", Purpose: "x", Use: "compilar", Path: "../comum"}},
		"mesmo caminho":       {{ProductID: "lib", Purpose: "x", Use: SourceBuild, Path: "../comum"}, {ProductID: "erp", Purpose: "y", Use: SourceBuild, Path: `..\COMUM`}},
		"uma dentro da outra": {{ProductID: "lib", Purpose: "x", Use: SourceBuild, Path: "../libs"}, {ProductID: "erp", Purpose: "y", Use: SourceBuild, Path: "../libs/erp"}},
	}
	for name, sources := range cases {
		p := sourceProduct()
		p.Sources = sources
		if err := ValidateProduct(&p); err == nil {
			t.Fatal("accepted:", name)
		}
	}
}

// A reference-only product needs no checks; the rest of the registration stays required,
// because the controller clones it.
func TestReferenceOnlyProduct(t *testing.T) {
	p := sourceProduct()
	p.ReferenceOnly, p.Checks = true, nil
	if err := ValidateProduct(&p); err != nil {
		t.Fatal(err)
	}
	p.RepoURL = ""
	if ValidateProduct(&p) == nil {
		t.Fatal("reference-only product without repository")
	}
}

func TestCheckSources(t *testing.T) {
	erp := Product{ID: "erp", Name: "ERP", Slug: "erp"}
	web := sourceProduct()
	web.Sources = []Source{{ProductID: "erp", Purpose: "x"}}
	if err := CheckSources(web, []Product{erp, web}); err != nil {
		t.Fatal(err)
	}
	web.Sources = []Source{{ProductID: "removido", Purpose: "x"}}
	if CheckSources(web, []Product{erp, web}) == nil {
		t.Fatal("source of a product that is not registered")
	}
	web.Sources = nil
	web.Slug = "erp"
	if err := CheckSources(web, []Product{erp, web}); err == nil || !strings.Contains(err.Error(), "já é usado") {
		t.Fatal(err)
	}
}
