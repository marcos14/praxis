package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

func factStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "praxis.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err = s.Put("demand", "d", core.Demand{ID: "d", ProductID: "p", Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	if err = s.Event("d", "error", "limite de tempo da etapa esgotado"); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFactOutboxIsAtomicAndKeepsRepeatedTransitions(t *testing.T) {
	s := factStore(t)
	p := core.Product{ID: "p", StageTimeoutMinutes: 5}
	if err := s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("CREATE TRIGGER fail_fact BEFORE INSERT ON documents WHEN NEW.kind='reevaluation' BEGIN SELECT RAISE(FAIL,'injected'); END"); err != nil {
		t.Fatal(err)
	}
	p.StageTimeoutMinutes = 10
	if err := s.PutWithSecrets("product", p.ID, p, map[string][]byte{"env": {1, 2, 3}}); err == nil {
		t.Fatal("source committed without fact")
	}
	var got core.Product
	_ = s.Get("product", p.ID, &got)
	if got.StageTimeoutMinutes != 5 {
		t.Fatal(got)
	}
	var secrets int
	_ = s.DB.QueryRow("SELECT COUNT(*) FROM secrets").Scan(&secrets)
	if secrets != 0 {
		t.Fatal("secret escaped rollback")
	}
	_, _ = s.DB.Exec("DROP TRIGGER fail_fact")
	for _, minutes := range []int{10, 5, 10} {
		p.StageTimeoutMinutes = minutes
		if err := s.Put("product", p.ID, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	facts, err := s.Reevaluations("")
	if err != nil || len(facts) != 3 {
		t.Fatalf("%+v %v", facts, err)
	}
	ids, versions := map[string]bool{}, map[string]int{}
	current := 0
	for _, fact := range facts {
		if ids[fact.ID] {
			t.Fatal("ABA transition reused its generation")
		}
		ids[fact.ID] = true
		versions[fact.SourceVersion]++
		if s.ReevaluationSourceMatches(fact) {
			current++
		}
	}
	if len(versions) != 2 || current != 1 {
		t.Fatalf("ABA must preserve two semantic versions and only one current generation: versions=%v current=%d", versions, current)
	}
}

func TestFutureAccountFactSurvivesNoCardsAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "praxis.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a := core.Agent{ID: "a", Enabled: true, CredentialID: "secret-reference", Roles: []core.Stage{core.Coordination}, CooldownUntil: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)}
	if err = s.Put("agent", a.ID, a); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	facts, _ := s.Reevaluations("")
	if len(facts) != 1 || facts[0].Boundary != 0 || facts[0].NotBefore != a.CooldownUntil {
		t.Fatalf("%+v", facts)
	}
	if _, err = s.NextReevaluation(time.Now()); err == nil {
		t.Fatal("cooldown woke early")
	}
	if _, err = s.NextReevaluation(time.Now().Add(2 * time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func TestFactClaimCASAndCursorRollback(t *testing.T) {
	s := factStore(t)
	d := core.Demand{ID: "d", ProductID: "p", Status: "failed", CandidateSHA: "sha"}
	if err := s.Put("demand", d.ID, d); err != nil {
		t.Fatal(err)
	}
	c := core.CoordinationDoc{ID: "c", DemandID: "d", StopEventID: 1, Status: core.CoordDone, CreatedAt: core.Now(), CandidateSHA: "sha"}
	if err := s.Put(core.CoordinationKind, c.ID, c); err != nil {
		t.Fatal(err)
	}
	_, boundary, err := s.FactsAfterCoordination(c, core.Demand{ID: "d", ProductID: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.EnqueueReevaluation(core.Reevaluation{Event: core.ReevalPlatform}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimCoordination(c, boundary); err != ErrFactClaim {
		t.Fatalf("fact raced past claim: %v", err)
	}
	_, boundary, _ = s.FactsAfterCoordination(c, core.Demand{ID: "d", ProductID: "p"})
	claim, err := s.ClaimCoordination(c, boundary)
	if err != nil || claim == "" {
		t.Fatal(claim, err)
	}
	if _, err = s.ClaimCoordination(c, boundary); err != ErrFactClaim {
		t.Fatal("duplicate claim", err)
	}
	if err = s.RecoverCoordinationClaims(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimCoordination(c, boundary); err != ErrFactClaim {
		t.Fatal("replayed after recovery", err)
	}
	facts, _ := s.Reevaluations("")
	r := facts[0]
	r.Cursor = r.Boundary
	r.Opened = 1
	fresh := core.CoordinationDoc{ID: "fresh", DemandID: "d", Status: core.CoordQueued, Reevaluation: r.ID, CreatedAt: core.Now()}
	_, err = s.DB.Exec("CREATE TRIGGER fail_cursor BEFORE UPDATE ON documents WHEN NEW.kind='reevaluation' BEGIN SELECT RAISE(FAIL,'injected'); END")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.CommitReevaluation(r, []core.CoordinationDoc{c}, &fresh); err == nil {
		t.Fatal("cursor failure ignored")
	}
	var saved core.CoordinationDoc
	_ = s.Get(core.CoordinationKind, c.ID, &saved)
	if saved.InvalidatedBy != "" || saved.ActionClaim != claim {
		t.Fatalf("partial invalidation: %+v", saved)
	}
	if err = s.Get(core.CoordinationKind, fresh.ID, &saved); err == nil {
		t.Fatal("partial fresh analysis")
	}
}

func TestFactClaimRejectsChangedDemandWithinTransaction(t *testing.T) {
	for _, change := range []string{"candidate", "stop", "running"} {
		t.Run(change, func(t *testing.T) {
			s := factStore(t)
			d := core.Demand{ID: "d", ProductID: "p", Status: "failed", CandidateSHA: "sha"}
			_ = s.Put("demand", d.ID, d)
			c := core.CoordinationDoc{ID: "c", DemandID: d.ID, StopEventID: 1, Status: core.CoordDone, CandidateSHA: d.CandidateSHA, CreatedAt: core.Now()}
			_ = s.Put(core.CoordinationKind, c.ID, c)
			_, boundary, err := s.FactsAfterCoordination(c, d)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "candidate":
				d.CandidateSHA = "new"
				_ = s.Put("demand", d.ID, d)
			case "stop":
				_ = s.Event(d.ID, "error", "another stop")
			case "running":
				d.Status = "running"
				_ = s.Put("demand", d.ID, d)
			}
			if _, err = s.ClaimCoordination(c, boundary); err != ErrFactClaim {
				t.Fatal("stale demand was admitted", change, err)
			}
		})
	}
}
