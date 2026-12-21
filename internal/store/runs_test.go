package store

import (
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// filtered is what Runs and RunsWithStatus answered before they had their own queries: every run
// of the store, in the order of List, without the ones the condition leaves out.
func filtered(t *testing.T, s *Store, keep func(core.Run) bool) []core.Run {
	t.Helper()
	all, err := List[core.Run](s, "run")
	if err != nil {
		t.Fatal(err)
	}
	out := []core.Run{}
	for _, r := range all {
		if keep(r) {
			out = append(out, r)
		}
	}
	return out
}

func TestRunsReadOnlyWhatWasAskedInTheOrderOfList(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	statuses := []string{"passed", "running", "failed", "changes_requested"}
	for i := 0; i < 24; i++ {
		r := core.Run{ID: fmt.Sprintf("r%02d", i), DemandID: fmt.Sprintf("d%d", i%3), AgentID: fmt.Sprintf("a%d", i%4),
			Stage: core.Development, Status: statuses[i%len(statuses)], StartedAt: core.Now()}
		if err = s.Put("run", r.ID, r); err != nil {
			t.Fatal(err)
		}
	}
	// A document of another kind with the same fields is never a run.
	if err = s.Put("reevaluation", "x", map[string]string{"demand_id": "d0", "status": "running"}); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		for _, id := range []string{"d0", "d1", "d2", "nenhuma"} {
			got, err := s.Runs(id)
			if err != nil {
				t.Fatal(err)
			}
			if want := filtered(t, s, func(r core.Run) bool { return r.DemandID == id }); !reflect.DeepEqual(got, want) {
				t.Fatalf("Runs(%s): %d execuções, esperava %d na mesma ordem", id, len(got), len(want))
			}
		}
		for _, st := range append(statuses, "nenhum") {
			got, err := s.RunsWithStatus(st)
			if err != nil {
				t.Fatal(err)
			}
			if want := filtered(t, s, func(r core.Run) bool { return r.Status == st }); !reflect.DeepEqual(got, want) {
				t.Fatalf("RunsWithStatus(%s): %d execuções, esperava %d na mesma ordem", st, len(got), len(want))
			}
		}
		got, err := s.RunsShared()
		if err != nil {
			t.Fatal(err)
		}
		if want := filtered(t, s, func(core.Run) bool { return true }); !reflect.DeepEqual(got, want) {
			t.Fatalf("RunsShared: %d execuções, esperava as %d de List na mesma ordem", len(got), len(want))
		}
	}
	check()
	// A run that changed, one that is new and one that was removed, by the ways the store writes:
	// the shared reading follows the stored text, whatever wrote it.
	var r core.Run
	if err = s.Get("run", "r01", &r); err != nil {
		t.Fatal(err)
	}
	r.Status, r.FinishedAt = "passed", core.Now()
	if err = s.Put("run", r.ID, r); err != nil {
		t.Fatal(err)
	}
	check()
	if err = s.Put("run", "novo", core.Run{ID: "novo", DemandID: "d1", Status: "running", StartedAt: core.Now()}); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err = s.DB.Exec("UPDATE documents SET body=json_set(body,'$.status','failed') WHERE kind='run' AND id='r05'"); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err = s.DB.Exec("DELETE FROM documents WHERE kind='run' AND json_extract(body,'$.demand_id')='d2'"); err != nil {
		t.Fatal(err)
	}
	check()
	// The caller may reorder what it got: the next call still answers in the order of List.
	got, err := s.RunsShared()
	if err != nil {
		t.Fatal(err)
	}
	for i, j := 0, len(got)-1; i < j; i, j = i+1, j-1 {
		got[i], got[j] = got[j], got[i]
	}
	check()
	// The generation counts every way a run is written, and nothing else.
	gen := func() (n int64) {
		t.Helper()
		if err := s.DB.QueryRow("SELECT n FROM generations WHERE kind='run'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := gen()
	if err = s.Put("reevaluation", "y", map[string]string{"status": "running"}); err != nil {
		t.Fatal(err)
	}
	if err = s.Event("d0", "note", "um evento não é uma execução"); err != nil {
		t.Fatal(err)
	}
	if gen() != before {
		t.Fatalf("a geração das execuções andou (%d -> %d) sem nenhuma execução gravada", before, gen())
	}
	if err = s.Put("run", "r00", core.Run{ID: "r00", DemandID: "d0", Status: "passed"}); err != nil { // an upsert over an existing run
		t.Fatal(err)
	}
	if gen() != before+1 {
		t.Fatalf("regravar uma execução levou a geração de %d a %d, esperava um passo", before, gen())
	}
	check()
	if len(s.runCache) != len(filtered(t, s, func(core.Run) bool { return true })) {
		t.Fatalf("o que RunsShared guarda (%d) não acompanha as execuções que existem", len(s.runCache))
	}
}

// The two queries must use their indexes: without them each one reads every run again.
func TestRunsQueriesUseTheirIndexes(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for where, index := range map[string]string{"json_extract(body,'$.demand_id')=?": "run_demand", "json_extract(body,'$.status')=?": "run_status"} {
		rows, err := s.DB.Query("EXPLAIN QUERY PLAN SELECT body FROM documents WHERE kind='run' AND "+where+" ORDER BY created DESC,id", "x")
		if err != nil {
			t.Fatal(err)
		}
		plan := ""
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan += detail + "; "
		}
		rows.Close()
		if !strings.Contains(plan, index) {
			t.Fatalf("a consulta por %s não usa o índice %s: %s", where, index, plan)
		}
	}
}

// The reason of the indexes, measured: with the runs of a used installation, the runs of one
// demand and the runs in progress must not cost what reading every run costs.
func TestRunsOfADemandDoNotCostEveryRun(t *testing.T) {
	if testing.Short() {
		t.Skip("mede tempos")
	}
	s, err := Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	report := strings.Repeat("evidência da etapa, texto do parecer e saída das verificações. ", 400) // ~25 KB
	tx, err := s.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1500; i++ {
		r := core.Run{ID: fmt.Sprintf("r%04d", i), DemandID: fmt.Sprintf("d%03d", i%250), AgentID: "a", Stage: core.Testing, Status: "passed", StartedAt: core.Now(), Error: report}
		if i%300 == 0 {
			r.Status = "running"
		}
		if _, err = tx.Exec("INSERT INTO documents(kind,id,body,created) VALUES('run',?,?,?)", r.ID, core.JSON(r), core.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	timed := func(f func()) time.Duration {
		best := time.Hour
		for i := 0; i < 3; i++ {
			start := time.Now()
			f()
			if d := time.Since(start); d < best {
				best = d
			}
		}
		return best
	}
	all := timed(func() { List[core.Run](s, "run") })
	one := timed(func() { s.Runs("d007") })
	running := timed(func() { s.RunsWithStatus("running") })
	s.RunsShared()
	shared := timed(func() { s.RunsShared() })
	// One run written: the next shared reading reads the texts again and decodes only that run.
	start := time.Now()
	if err = s.Put("run", "r0001", core.Run{ID: "r0001", DemandID: "d001", Status: "failed", Error: report}); err != nil {
		t.Fatal(err)
	}
	wrote := time.Since(start)
	start = time.Now()
	got, err := s.RunsShared()
	after := time.Since(start)
	if err != nil || len(got) != 1500 {
		t.Fatalf("leitura compartilhada depois de uma gravação: %d execuções, %v", len(got), err)
	}
	t.Logf("1500 execuções de ~25 KB: todas %v; as de uma demanda %v; as em andamento %v; compartilhada sem gravação %v; gravar uma %v; compartilhada depois da gravação %v", all, one, running, shared, wrote, after)
	if one*10 > all || running*10 > all || shared*10 > all {
		t.Fatalf("as execuções de uma demanda (%v), as em andamento (%v) e a leitura compartilhada sem gravação (%v) custam perto de ler todas (%v)", one, running, shared, all)
	}
	if after > all {
		t.Fatalf("a leitura compartilhada depois de uma gravação (%v) custa mais que decodificar todas (%v)", after, all)
	}
}
