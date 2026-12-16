package core

import "testing"

func TestDatabaseProfilesMatchOnlyExactPublicAliases(t *testing.T) {
	p := Product{DatabaseProfiles: []DatabaseProfile{{ID: "erp", Name: "ERP_HOMOLOGACAO.FDB", Aliases: []string{"Base_N3"}, Env: []string{"DB_PASSWORD"}, EnvID: "private-handle"}}}
	for _, name := range []string{"erp_homologacao", "ERP_HOMOLOGACAO.fdb", "base_n3", "BASE_N3.FDB"} {
		if got, ok := p.DatabaseProfileForAlias(name); !ok || got.ID != "erp" {
			t.Fatalf("exact alias did not resolve: %q", name)
		}
	}
	for _, name := range []string{"ERP", "ERP_HOMOLOGACAO_COPY", "ERP_HOMOLOGACAO.FDB.FDB", " ERP_HOMOLOGACAO", `C:\data\ERP_HOMOLOGACAO.FDB`, "server:ERP_HOMOLOGACAO", "https://ERP_HOMOLOGACAO", "db@server", "db?password=x"} {
		if _, ok := p.DatabaseProfileForAlias(name); ok {
			t.Fatalf("resolved unregistered input: %q", name)
		}
	}
	public := PublicDatabaseProfiles(p.DatabaseProfiles)
	public[0].Aliases[0], public[0].Env[0] = "changed", "OTHER"
	if public[0].EnvID != "" || p.DatabaseProfiles[0].EnvID == "" || p.DatabaseProfiles[0].Aliases[0] != "Base_N3" || p.DatabaseProfiles[0].Env[0] != "DB_PASSWORD" {
		t.Fatal("public copy exposed the vault or mutated the source")
	}
}

func TestDatabaseProfilesRejectAmbiguityAndUnsafeMetadata(t *testing.T) {
	for _, profiles := range [][]DatabaseProfile{
		{{ID: "erp", Name: "ERP.FDB", Aliases: []string{"erp"}}},
		{{ID: "a", Name: "ERP"}, {ID: "b", Name: "OTHER", Aliases: []string{"erp.fdb"}}},
		{{ID: "erp", Name: "ERP"}, {ID: "erp", Name: "OTHER"}},
		{{ID: "bad/id", Name: "ERP"}},
		{{ID: "erp", Name: "10.0.0.1"}},
		{{ID: "erp", Name: "ERP", Aliases: []string{"db.example.com"}}},
		{{ID: "erp", Name: "ERP", Env: []string{"PATH"}}},
		{{ID: "erp", Name: "ERP", Env: []string{"DB", "DB"}}},
	} {
		if ValidateDatabaseProfiles(profiles) == nil {
			t.Fatalf("accepted invalid catalog: %+v", profiles)
		}
		if _, ok := (Product{DatabaseProfiles: profiles}).DatabaseProfileForAlias("ERP"); ok {
			t.Fatal("invalid catalog resolved a base")
		}
	}
}

func TestDatabaseCatalogDisablesHermeticReuse(t *testing.T) {
	p := Product{Platform: "linux", GateReuse: &GateReusePolicy{Hermetic: true, EnvironmentVersion: "v1"}, Checks: []Check{{Name: "unit", Kind: "unit", Command: "test"}}}
	if GateReuseIneligible(p) != "" {
		t.Fatal("fixture was not reusable")
	}
	p.DatabaseProfiles = []DatabaseProfile{{ID: "erp", Name: "ERP"}}
	if GateReuseIneligible(p) == "" {
		t.Fatal("catalog allowed reuse")
	}
}

func TestDatabaseProfilesAcceptOneDefaultOutsideTheIdentity(t *testing.T) {
	one := []DatabaseProfile{{ID: "cenario", Name: "CENARIO50", Default: true}, {ID: "outra", Name: "OUTRA"}}
	if err := ValidateDatabaseProfiles(one); err != nil {
		t.Fatal(err)
	}
	if got, ok := (Product{DatabaseProfiles: one}).DefaultDatabaseProfile(); !ok || got.ID != "cenario" {
		t.Fatal("default profile not found", got)
	}
	if _, ok := (Product{DatabaseProfiles: one[1:]}).DefaultDatabaseProfile(); ok {
		t.Fatal("default found without a mark")
	}
	two := []DatabaseProfile{{ID: "cenario", Name: "CENARIO50", Default: true}, {ID: "outra", Name: "OUTRA", Default: true}}
	if err := ValidateDatabaseProfiles(two); err == nil || err.Error() != "marque no máximo uma base padrão por produto" {
		t.Fatal("two defaults accepted", err)
	}
	unmarked := []DatabaseProfile{{ID: "cenario", Name: "CENARIO50"}, {ID: "outra", Name: "OUTRA"}}
	if JSON(DatabaseCatalogIdentity(one)) != JSON(DatabaseCatalogIdentity(unmarked)) || JSON(PublicDatabaseProfiles(one)) == JSON(PublicDatabaseProfiles(unmarked)) {
		t.Fatal("default mark is part of the identity or missing from the public catalog")
	}
	if !one[0].Default {
		t.Fatal("identity changed the stored catalog")
	}
}

func TestDatabaseSelectionOriginIsAutomaticOnlyForTheController(t *testing.T) {
	var none *DatabaseSelection
	if none.Automatic() || (&DatabaseSelection{}).Automatic() || !(&DatabaseSelection{Origin: SelectionFromRequest}).Automatic() || !(&DatabaseSelection{Origin: SelectionFromDefault}).Automatic() {
		t.Fatal("origin misread")
	}
}
