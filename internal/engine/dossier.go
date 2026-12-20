package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// Dossier of a demand (decision 41; docs/COORDENADOR.md 6.1): the whole picture of a demand, built
// by the controller and masked, that the coordinator reads (input/dossie) and that the route
// GET /demands/{id}/dossier shows. It never holds the folder auth of a run, a credential, the
// values of the test environment nor the webhook URL: the documents leave out the ids of the
// vault, and every file passes through security.Redact with the secrets of the product again.

// Limits of the dossier (docs/COORDENADOR.md 6.1).
const (
	dossierEvents   = 500
	dossierRuns     = 10       // runs whose log and activity go
	dossierTail     = 64 << 10 // bytes of the end of each log and activity
	dossierPatchMax = 512 << 10
)

// Dossier is the dossier of one demand: its files by their path under input/dossie, the change
// of the demand (change.patch), whether that change was cut at its limit, and the stops before.
type Dossier struct {
	Files    map[string][]byte
	Patch    []byte
	PatchCut bool
	Stops    []DossierStop
}

// DossierStop is one stop of the demand (paradas.json): when, which situation, what the event
// said, how long it lasted and what ended it ("" while it lasts).
type DossierStop struct {
	EventID   int64          `json:"event_id"`
	Kind      string         `json:"kind"`
	Situation core.Situation `json:"situation"`
	At        string         `json:"at"`
	Message   string         `json:"message"`
	Minutes   int            `json:"minutes,omitempty"`
	EndedBy   string         `json:"ended_by,omitempty"`
}

// The events that end a stop: a person deciding, or the demand moving on.
var stopEnders = []string{"guided", "moved", "control", "cycles", "limits", "sources", "source_included", "proposal_approved", "proposal_returned", "rule_accepted", "converted", "link_created", "link_skipped", "preexisting_decided", "unverifiable_decided", "contract_answered", "auto_retry_resumed", "stage_started"}

// Dossier builds the dossier of the demand id. It reads the store and the files of the runs; it
// takes the lock of the engine only briefly (accounts and resources in use), so it is never
// called under it.
func (e *Engine) Dossier(ctx context.Context, id string) (Dossier, error) {
	var d core.Demand
	if err := e.Store.Get("demand", id, &d); err != nil {
		return Dossier{}, err
	}
	secrets := escapedToo(e.dossierSecrets(&d))
	mask := func(b []byte) []byte {
		return []byte(security.Redact(strings.ToValidUTF8(string(b), "�"), secrets...))
	}
	out := Dossier{Files: map[string][]byte{}}
	put := func(name string, v any) {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			b = []byte("{}")
		}
		out.Files[name] = mask(b)
	}

	var p core.Product
	e.Store.Get("product", d.ProductID, &p)
	put("demanda.json", dossierDemand(d))

	events, err := e.Store.LastEvents(id, dossierEvents)
	if err != nil {
		return out, err
	}
	// Masked before anything cuts them: the summary of the stops (stopsSummary, in the prompt) cuts
	// the event that ended each one.
	for i := range events {
		events[i].Message = string(mask([]byte(events[i].Message)))
	}
	var lines bytes.Buffer
	for _, ev := range events {
		b, _ := json.Marshal(map[string]any{"id": ev.ID, "kind": ev.Kind, "message": ev.Message, "at": ev.CreatedAt})
		lines.Write(b)
		lines.WriteByte('\n')
	}
	out.Files["eventos.jsonl"] = mask(lines.Bytes())

	agents, _ := store.List[core.Agent](e.Store, "agent")
	names := map[string]string{}
	for _, a := range agents {
		names[a.ID] = a.Name
	}
	runs, err := e.Store.Runs(id)
	if err != nil {
		return out, err
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].StartedAt < runs[j].StartedAt })
	lines.Reset()
	for _, r := range runs {
		b, _ := json.Marshal(dossierRun(r, names[r.AgentID]))
		lines.Write(b)
		lines.WriteByte('\n')
	}
	out.Files["execucoes.jsonl"] = mask(lines.Bytes())
	recent := runs
	if len(recent) > dossierRuns {
		recent = recent[len(recent)-dossierRuns:]
	}
	for _, r := range recent {
		dir := filepath.Join(e.Root, "runs", r.ID)
		for file, name := range map[string]string{"run.log": "log.txt", "activity.jsonl": "atividade.jsonl"} {
			if b, err := tailFile(filepath.Join(dir, file), dossierTail, secrets); err == nil && len(b) > 0 {
				out.Files["runs/"+r.ID+"/"+name] = mask(b)
			}
		}
		// The summary of each gate the run kept (robo and navegar write resumo.txt).
		for _, pattern := range []string{filepath.Join(dir, "gates", "*", "resumo.txt"), filepath.Join(dir, "output", "gates", "*", "resumo.txt")} {
			found, _ := filepath.Glob(pattern)
			for _, f := range found {
				if b, err := os.ReadFile(f); err == nil {
					out.Files["runs/"+r.ID+"/gates/"+filepath.Base(filepath.Dir(f))+"/resumo.txt"] = mask(b)
				}
			}
		}
	}

	out.Stops = dossierStops(events)
	put("paradas.json", out.Stops)
	put("incidentes.json", e.incidentSummaries(d, e.currentStop(d.ID)))
	put("contas.json", e.dossierAccounts(agents))
	put("fila.json", e.dossierQueue())
	put("produto.json", dossierProduct(p))
	// The authorizations of the coordinator in force, in words (policy.go).
	put("politicas.json", e.PolicyWords())

	if e.Git != nil {
		if core.Prepared(d) {
			if scope, err := e.Git.Scope(ctx, d); err == nil {
				d.ChangeScope = scope
				put("proveniencia.json", map[string]any{"scope": scope, "controller": d.GitProvenance, "decisions": d.ScopeDecisions})
				out.Files["escopo.txt"] = mask([]byte(core.ScopeSummary(d)))
			}
		}
		patch, cut, err := e.Git.Diff(ctx, d, dossierPatchMax)
		if err != nil && d.ScopeHold {
			return out, fmt.Errorf("não foi possível ler a diferença para a decisão de escopo: %w", err)
		}
		if err == nil {
			out.Patch, out.PatchCut = mask(patch), cut
			if cut {
				// The change was cut at its limit, on a whole line: its end may still hold the start of
				// a secret that spans lines.
				s := string(out.Patch)
				body := strings.TrimRight(s, "\n")
				out.Patch = []byte(maskCut(body, secrets, false, true) + s[len(body):])
			}
		}
	}
	return out, nil
}

// dossierSecrets are the values masked in every file: the test environment of the product, its
// webhook, the default webhook and the credential of its repository.
func (e *Engine) dossierSecrets(d *core.Demand) []string {
	secrets := []string{}
	if env, err := e.testEnv(d); err == nil {
		secrets = append(secrets, env.Values()...)
	}
	var p core.Product
	if e.Store.Get("product", d.ProductID, &p) != nil {
		p = d.Product
	}
	if hook, _, err := e.webhook(p); err == nil && hook != "" {
		secrets = append(secrets, hook)
	}
	if e.NotifyDefault != "" {
		secrets = append(secrets, e.NotifyDefault)
	}
	if e.Vault != nil && p.CredentialID != "" {
		if token, err := e.Vault.Get(p.CredentialID); err == nil {
			secrets = append(secrets, security.CredentialValues(token)...)
		}
	}
	return secrets
}

// dossierDemand is the demand without the ids of the vault and the place of its files.
func dossierDemand(d core.Demand) core.Demand {
	d.Product = dossierProduct(d.Product)
	d.Workspace = ""
	return d
}

// dossierProduct is the registration of a product without the ids of the vault (credential, test
// environment, webhook): the names of the variables of the test environment stay, never values.
func dossierProduct(p core.Product) core.Product {
	p.CredentialID, p.TestEnvID, p.NotifyWebhookID = "", "", ""
	p.DatabaseProfiles = core.PublicDatabaseProfiles(p.DatabaseProfiles)
	return p
}

// dossierRun is one line of execucoes.jsonl.
func dossierRun(r core.Run, agent string) map[string]any {
	minutes := 0.0
	if s, err := time.Parse(time.RFC3339Nano, r.StartedAt); err == nil {
		if f, err := time.Parse(time.RFC3339Nano, r.FinishedAt); err == nil {
			minutes = float64(int(f.Sub(s).Minutes()*10)) / 10
		}
	}
	checks := []map[string]any{}
	for _, c := range r.Checks {
		checks = append(checks, map[string]any{"name": c.Name, "kind": c.Kind, "passed": c.Passed, "skipped": c.Skipped, "waived": c.Waived, "seconds": c.DurationMS / 1000})
	}
	return map[string]any{"id": r.ID, "stage": r.Stage, "iteration": r.Iteration, "agent": agent, "harness": r.Harness, "status": r.Status,
		"started_at": r.StartedAt, "finished_at": r.FinishedAt, "minutes": minutes, "input_sha": r.InputSHA, "output_sha": r.OutputSHA,
		"error": r.Error, "checks": checks, "report": r.Report}
}

// dossierStops derives the stops of the demand from its events: each stop event, its situation,
// how long it lasted and the event that ended it.
func dossierStops(events []core.Event) []DossierStop {
	stops := []DossierStop{}
	for i, ev := range events {
		if !core.Contains(core.StopKinds, ev.Kind) {
			continue
		}
		s := DossierStop{EventID: ev.ID, Kind: ev.Kind, Situation: stopSituation(ev.Kind, ev.Message), At: ev.CreatedAt, Message: ev.Message}
		for _, next := range events[i+1:] {
			if core.Contains(stopEnders, next.Kind) {
				s.EndedBy = next.Kind + ": " + next.Message
				if a, err := time.Parse(time.RFC3339Nano, ev.CreatedAt); err == nil {
					if b, err := time.Parse(time.RFC3339Nano, next.CreatedAt); err == nil {
						s.Minutes = int(b.Sub(a).Minutes())
					}
				}
				break
			}
		}
		stops = append(stops, s)
	}
	return stops
}

// stopSituation is the situation of a stop from its event (core.StopSituation).
func stopSituation(kind, message string) core.Situation { return core.StopSituation(kind, message) }

// dossierAccounts are the accounts as contas.json shows them: never a credential nor its id.
func (e *Engine) dossierAccounts(agents []core.Agent) []map[string]any {
	e.mu.Lock()
	busy := map[string]bool{}
	for _, a := range e.active {
		busy[a.agent] = true
	}
	e.mu.Unlock()
	out := []map[string]any{}
	for _, a := range agents {
		quarantine := ""
		if a.Quarantine != nil {
			quarantine = a.Quarantine.Reason
		}
		out = append(out, map[string]any{"name": a.Name, "harness": a.Harness, "model": a.ModelFor(""), "roles": a.Roles, "enabled": a.Enabled,
			"paused_until": a.CooldownUntil, "quarantine": quarantine, "last_error": a.LastError, "busy": busy[a.ID]})
	}
	return out
}

// dossierQueue is fila.json: the demands in the queue and at work, and the shared resources in use.
func (e *Engine) dossierQueue() map[string]any {
	ds, _ := store.List[core.Demand](e.Store, "demand")
	queue := []map[string]any{}
	for _, d := range ds {
		if core.Contains([]string{"queued", "running", "waiting_agent"}, d.Status) {
			queue = append(queue, map[string]any{"id": d.ID, "title": d.Title, "product": d.Product.Name, "stage": d.Stage, "status": d.Status, "priority": d.Priority})
		}
	}
	return map[string]any{"demands": queue, "resources": e.Resources()}
}

// tailFile is the end of a file, at most max bytes, starting on a whole line when it can and
// never in the middle of a character, masked with secrets: the piece is masked before the note of
// the cut goes in front of it, and its start too when the cut fell in the middle of a line, so a
// secret cut in two never leaves its end behind (maskCut).
func tailFile(name string, max int64, secrets []string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	start := int64(0)
	if info.Size() > max {
		start = info.Size() - max
	}
	b := make([]byte, info.Size()-start)
	if _, err = f.ReadAt(b, start); err != nil {
		return nil, err
	}
	if start == 0 {
		return []byte(security.Redact(strings.ToValidUTF8(string(b), "�"), secrets...)), nil
	}
	if i := bytes.IndexByte(b, '\n'); i >= 0 && i < len(b)/2 {
		b = b[i+1:]
	}
	for len(b) > 0 && !utf8.RuneStart(b[0]) {
		b = b[1:]
	}
	// Also on a whole line: a secret may hold a line break.
	text := maskCut(security.Redact(strings.ToValidUTF8(string(b), "�"), secrets...), secrets, true, false)
	return []byte(fmt.Sprintf("[início cortado: só os últimos %d KiB]\n", max>>10) + text), nil
}

// stopsSummary is paradas.json in a few lines for the prompt.
func stopsSummary(stops []DossierStop) string {
	if len(stops) == 0 {
		return ""
	}
	var b strings.Builder
	for _, s := range stops {
		fmt.Fprintf(&b, "- %s · %s", s.At, s.Situation)
		if s.EndedBy != "" {
			fmt.Fprintf(&b, " · durou %d min · destravada por %s", s.Minutes, firstLine(s.EndedBy))
		} else {
			b.WriteString(" · em aberto")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return s
}

// escapedToo adds to secrets the form JSON writes them in: a secret with & < > or quotes is
// written escaped in a JSON file ("\u0026"), and is masked in that form too.
func escapedToo(secrets []string) []string {
	out := append([]string{}, secrets...)
	for _, s := range secrets {
		if b, err := json.Marshal(s); err == nil {
			if esc := string(b[1 : len(b)-1]); esc != s {
				out = append(out, esc)
			}
		}
	}
	return out
}
