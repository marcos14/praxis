package engine

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// The flow over a whole history (decision 88), to tighten the rules of the classes on real
// records without anyone reading them here: it prints only aggregates and, for the classes
// "other" and "unrecorded", the most frequent beginnings of the error texts, with the digits
// masked. Run it on a copy of a database:
//
//	PRAXIS_FLOW_DB=/caminho/da/copia/praxis.db go test -count=1 -v -run TestFlowOfAHistory ./internal/engine/
//
// The database is opened read-only (and query_only): nothing is written to it, and the key of
// the vault is never needed.
func TestFlowOfAHistory(t *testing.T) {
	file := os.Getenv("PRAXIS_FLOW_DB")
	if file == "" {
		t.Skip("set PRAXIS_FLOW_DB to the path of a copy of a praxis.db")
	}
	text, err := flowHistory(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + text)
}

// openReadOnly opens a database file for reading only.
func openReadOnly(file string) (*sql.DB, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	if _, err = os.Stat(abs); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(abs)+"?mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, db.Ping()
}

// errorBeginning is what the history prints of an error: its first 60 characters on one line,
// with the digits masked.
func errorBeginning(r core.Run) string {
	text := strings.Join(strings.Fields(r.Error), " ")
	if text == "" {
		return "(sem texto; status " + r.Status + ")"
	}
	out := []rune{}
	for _, c := range text {
		if len(out) == 60 {
			break
		}
		if unicode.IsDigit(c) {
			c = '#'
		}
		out = append(out, c)
	}
	return string(out)
}

func flowHistory(file string) (string, error) {
	db, err := openReadOnly(file)
	if err != nil {
		return "", err
	}
	defer db.Close()
	in, err := ReadFlow(&store.Store{DB: db})
	if err != nil {
		return "", err
	}
	in.From, in.To = time.Unix(0, 0), time.Now().AddDate(1, 0, 0)
	m := Flow(in)
	var b bytes.Buffer
	value := func(v *float64) string {
		if v == nil {
			return "-"
		}
		return fmt.Sprintf("%.2f", *v)
	}
	figures := func(name string, f FlowFigures) {
		fmt.Fprintf(&b, "%-12s iniciadas %5d  terminadas %5d  em curso %3d  funcionais %5d  consideradas %5d  taxa %s  horas %.1f\n", name, f.Started, f.Finished, f.Running, f.Functional, f.Considered, value(f.FunctionalRate), f.Hours)
	}
	fmt.Fprintf(&b, "Histórico inteiro: %d demandas, %d execuções, %d eventos lidos; %d rodadas de etapa sem início legível\n\n", len(in.Demands), len(in.Runs), len(in.Events), m.Undated)
	figures("total", m.Total)
	for _, s := range core.AgentStages {
		figures(string(s), *m.Stages[s])
	}
	fmt.Fprintf(&b, "\nResultados: %v\n\nRodadas sem resultado, por classe (rodadas, horas):\n", m.Total.Outcomes)
	for _, c := range core.LostClasses {
		l := m.Total.Lost[c.Key]
		fmt.Fprintf(&b, "  %-18s %5d  %8.1f h   %s\n", c.Key, l.Runs, l.Hours, c.Label)
	}
	fmt.Fprintf(&b, "\nSalvas pela fase 1: %+v\n", m.Total.Saved)
	d := m.Demands
	fmt.Fprintf(&b, "Demandas: com execução %d, com PR %d (sem evento %d), horas por PR %s, horas da vida por PR %s, horas até o PR mediana %s máximo %s\n", d.WithRuns, d.WithPR, d.PRWithoutEvent, value(d.HoursPerPR), value(d.HoursPerPRDemand), value(d.LeadHoursMedian), value(d.LeadHoursMax))
	fmt.Fprintf(&b, "Paradas esperando pessoa: %d (abertas %d), mediana %s h, máximo %s h\n", m.Stops.Count, m.Stops.Open, value(m.Stops.MedianHours), value(m.Stops.MaxHours))
	kinds := []string{}
	for k := range m.Stops.ByKind {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		x := m.Stops.ByKind[k]
		fmt.Fprintf(&b, "  %-22s %4d (abertas %d), mediana %s h, máximo %s h\n", k, x.Count, x.Open, value(x.MedianHours), value(x.MaxHours))
	}
	fmt.Fprintln(&b, "Passagens por etapa (demandas, média, máximo):")
	for _, s := range core.AgentStages {
		p := m.Passes[s]
		fmt.Fprintf(&b, "  %-12s %4d  %s  %d\n", s, p.Demands, value(p.Mean), p.Max)
	}
	demands := map[string]bool{}
	for _, x := range in.Demands {
		demands[x.ID] = true
	}
	for _, class := range []string{core.LostOther, core.LostUnrecorded} {
		count := map[string]int{}
		for _, r := range in.Runs {
			if demands[r.DemandID] && core.StageRun(r) && r.Status != "running" && RunLost(r) == class {
				count[errorBeginning(r)]++
			}
		}
		keys := []string{}
		for k := range count {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if count[keys[i]] != count[keys[j]] {
				return count[keys[i]] > count[keys[j]]
			}
			return keys[i] < keys[j]
		})
		fmt.Fprintf(&b, "\nComeços de erro mais frequentes na classe %s (%d textos diferentes):\n", class, len(keys))
		for i, k := range keys {
			if i == 25 {
				break
			}
			fmt.Fprintf(&b, "  %5d  %s\n", count[k], k)
		}
	}
	return b.String(), nil
}

// The hook of the history on a database written by the store: it reads, prints only aggregates
// and masked beginnings of errors, and leaves the file as it was; the connection cannot write.
func TestFlowHistoryReadsWithoutWriting(t *testing.T) {
	file := filepath.Join(t.TempDir(), "praxis.db")
	st, err := store.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	in := flowSample()
	for _, d := range in.Demands {
		st.Put("demand", d.ID, d)
	}
	for _, r := range in.Runs {
		st.Put("run", r.ID, r)
	}
	for _, ev := range in.Events {
		st.Event(ev.DemandID, ev.Kind, "texto do evento")
	}
	secret := core.Run{ID: "r-secret", DemandID: "d2", Stage: core.Testing, AgentID: "a", Status: "failed", StartedAt: at("12", "21:00"), FinishedAt: at("12", "22:00"), Error: "tabela CLIENTES_2026 não encontrada na base 12345 e mais texto que passa de sessenta letras"}
	st.Put("run", secret.ID, secret)
	st.DB.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	st.Close()
	before, _ := os.ReadFile(file)
	text, err := flowHistory(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + text)
	after, _ := os.ReadFile(file)
	if sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("the database changed")
	}
	for _, want := range []string{"refused", "Começos de erro mais frequentes na classe other", "tabela CLIENTES_#### não encontrada na base ##### e mais tex", "(sem texto; status failed)", "Passagens por etapa"} {
		if !strings.Contains(text, want) {
			t.Fatalf("%q missing:\n%s", want, text)
		}
	}
	if strings.Contains(text, "texto do evento") || strings.Contains(text, "12345") {
		t.Fatal("the history printed more than aggregates:\n" + text)
	}
	db, err := openReadOnly(file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("INSERT INTO events(demand_id,kind,message,created) VALUES('x','y','z','w')"); err == nil {
		t.Fatal("the connection of the history can write")
	}
}
