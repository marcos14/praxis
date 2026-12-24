package engine

import (
	"context"
	"errors"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/store"
)

// Flow metrics (decision 88): the measure of the phases of the plan. From the demands, the runs
// and the events, over a period, it says how many rounds of each stage gave a result on the work
// and why the others gave none, how many hours they cost, how many demands reached a PR and how
// long they took, how long stops waited for a person and how many times a demand entered each
// stage. It is pure: it reads what it is given and never the store, so it runs the same on the
// controller and on a copy of a database.

// FlowEventKinds are the kinds of the events Flow reads: the stops, what ends them and the PR.
var FlowEventKinds = append(append(append([]string{}, core.StopKinds...), stopEnders...), "pr_open", "auto_retry_unclassified", core.NoticePraxisFailure)

// maxUnclassified bounds the errors without a class (decision 100) whose text the measure reads.
const maxUnclassified = 5000

// ReadFlow reads what Flow measures, the whole history, with read queries only: the caller sets
// the period and the product.
func ReadFlow(st *store.Store) (FlowInput, error) {
	demands, err := store.List[core.Demand](st, "demand")
	if err != nil {
		return FlowInput{}, err
	}
	runs, err := store.List[core.Run](st, "run")
	if err != nil {
		return FlowInput{}, err
	}
	events, err := st.EventsOfKinds(FlowEventKinds...)
	if err != nil {
		return FlowInput{}, err
	}
	unclassified, err := st.EventsOf([]string{"auto_retry_unclassified"}, "", maxUnclassified)
	if err != nil {
		return FlowInput{}, err
	}
	envWaits, err := st.EventsOf([]string{"environment_disk_wait"}, "", maxUnclassified)
	if err != nil {
		return FlowInput{}, err
	}
	envs, err := store.List[core.DemandEnv](st, core.DemandEnvKind)
	if err != nil {
		return FlowInput{}, err
	}
	intakes, err := store.List[core.Intake](st, "intake")
	if err != nil {
		return FlowInput{}, err
	}
	return FlowInput{Demands: demands, Runs: runs, Events: events, Unclassified: unclassified, EnvWaits: envWaits, Envs: envs, Intakes: intakes}, nil
}

// FlowInput is what Flow measures: the period [From, To) and, when Product is not empty, only the
// demands of that product.
type FlowInput struct {
	Demands []core.Demand
	Runs    []core.Run
	Events  []core.Event
	// Unclassified are the events of the errors without a class (decision 100), with their text, the
	// newest first: the other events come without it.
	Unclassified []core.Event
	// EnvWaits are the waits for the disk of the environments of the demands (decision 101).
	EnvWaits []core.Event
	// Envs are the records of the environments of the demands, with their operations (decision 102).
	Envs []core.DemandEnv
	// Intakes are the cards in triage: the runs of a deep triage are of a card (decision 114).
	Intakes  []core.Intake
	From, To time.Time
	Product  string
}

// FlowReport is the measure of a period.
type FlowReport struct {
	Classes []core.LostClass            `json:"classes"`
	Total   FlowFigures                 `json:"total"`
	Stages  map[core.Stage]*FlowFigures `json:"stages"`
	Demands FlowDemands                 `json:"demands"`
	Stops   FlowStops                   `json:"stops"`
	Passes  map[core.Stage]FlowPasses   `json:"passes"`
	Undated int                         `json:"undated_runs"` // stage runs without a readable start
	// Sessions compare the runs that resumed the conversation of their role with the ones that
	// started one, and with the ones before the record (decision 89).
	Sessions FlowSessions `json:"sessions"`
	// Convergence measures the entries of testing and review by the rule of what returns a demand
	// (decision 92), against the ones before it.
	Convergence FlowConvergence `json:"convergence"`
	// CommitChecks measures the rounds of the official checks once per commit (decision 93), against
	// the ones before it.
	CommitChecks FlowCommitChecks `json:"commit_checks"`
	// EvidenceBook measures the proofs created, cited and fallen per entry (decision 94), against the
	// entries before it.
	EvidenceBook FlowEvidenceBook `json:"evidence_book"`
	// Autonomy measures the decisions taken without a person and the stops after the analysis by cause
	// (decision 95).
	Autonomy FlowAutonomy `json:"autonomy"`
	// Cost measures the stops at the cost ceiling and the arbitrations of findings (decisions 97, 98).
	Cost FlowCost `json:"cost"`
	// Contract measures the questions of the analysis and the stops before its answer (decision 99).
	Contract FlowContract `json:"contract"`
	// Recovery measures the re-entries after a failure of the platform and its stops (decision 100).
	Recovery FlowRecovery `json:"recovery"`
	// Environments measures the environments of the demands: creations, starts, copies and the waits
	// for disk (decision 101).
	Environments FlowEnvironments `json:"environments"`
	// Triage measures the deep triages of the cards (decision 114).
	Triage FlowTriage `json:"triage"`
}

// FlowSessions are the stage runs finished in the period by how they used the session of their
// role (decision 89): Resumed, New and Unrecorded (runs before the record, or with the sessions
// per role off: "sem registro", never zero). NewReasons counts why the new ones started; Warm and
// Cold, how the workspace of the recorded ones came, with ColdReasons. Demands are the demands
// whose first PR opened in the period, by the sessions of their runs: with a resumed one, only new
// ones, or without the record.
type FlowSessions struct {
	Resumed     FlowSessionFigures `json:"resumed"`
	New         FlowSessionFigures `json:"new"`
	Unrecorded  FlowSessionFigures `json:"unrecorded"`
	NewReasons  map[string]int     `json:"new_reasons"`
	Warm        FlowBench          `json:"warm"`
	Cold        FlowBench          `json:"cold"`
	ColdReasons map[string]int     `json:"cold_reasons"`
	// ByReason is the same by the reason of the bench of each run (core.BenchReasons): in a VM it
	// tells the kept one (vm_kept), the new one that received the bench (vm_restored, decision 91)
	// and the new one that did not (vm_new) apart.
	ByReason map[string]FlowBench `json:"by_reason"`
	Demands  struct {
		Resumed    FlowSessionDemands `json:"resumed"`
		New        FlowSessionDemands `json:"new"`
		Unrecorded FlowSessionDemands `json:"unrecorded"`
	} `json:"demands"`
}

// FlowSessionFigures: of the runs, how many finished and gave a result (FunctionalRate over the
// considered, as in FlowFigures), the median of the time of the agent, and of the entries of testing
// and review with a report, how many findings they opened that the demand never had before
// (NewFindingsPerEntry: the acceptance measure of the phase).
type FlowSessionFigures struct {
	Finished            int      `json:"finished"`
	Considered          int      `json:"considered"`
	Functional          int      `json:"functional"`
	FunctionalRate      *float64 `json:"functional_rate"`
	AgentMinutesMedian  *float64 `json:"agent_minutes_median"`
	CheckEntries        int      `json:"check_entries"`
	NewFindings         int      `json:"new_findings"`
	NewFindingsPerEntry *float64 `json:"new_findings_per_entry"`
}

// FlowBench: the runs whose workspace came that way, and the median of their preparation.
type FlowBench struct {
	Runs                     int      `json:"runs"`
	PreparationSecondsMedian *float64 `json:"preparation_seconds_median"`
}

// FlowSessionDemands: demands that reached a PR and the mean of the entries per stage until it
// (core.StageEntries over the stages entered).
type FlowSessionDemands struct {
	WithPR          int      `json:"with_pr"`
	EntriesPerStage *float64 `json:"entries_per_stage"`
}

// FlowFigures are the rounds of the stages: started and finished in the period, what the
// finished ones gave and their hours (the clock of the run, from its start to its end).
// FunctionalRate is Functional over Considered, the finished ones less those of LostEnvironment
// (no agent started); nil when there are none.
type FlowFigures struct {
	Started        int                 `json:"started"`
	Finished       int                 `json:"finished"`
	Running        int                 `json:"running"`
	Hours          float64             `json:"hours"`
	Functional     int                 `json:"functional"`
	Considered     int                 `json:"considered"`
	FunctionalRate *float64            `json:"functional_rate"`
	Outcomes       map[string]int      `json:"outcomes"`
	Lost           map[string]FlowLoss `json:"lost"`
	Saved          FlowSaved           `json:"saved"`
}

// FlowLoss is a class of rounds without a result: how many and their hours.
type FlowLoss struct {
	Runs  int     `json:"runs"`
	Hours float64 `json:"hours"`
}

// FlowSaved are the rounds the first phase of the plan works on: the correction of a refused
// report in the session (decision 84) and the partial delivery when the time of the agent ends
// (decision 85). Corrected and delivered count only the rounds that ended with a result.
type FlowSaved struct {
	RepairTried      int `json:"repair_tried"`
	RepairCorrected  int `json:"repair_corrected"`
	PartialTried     int `json:"partial_tried"`
	PartialDelivered int `json:"partial_delivered"`
	PartialKept      int `json:"partial_kept"`
	PartialFailed    int `json:"partial_failed"`
}

// FlowDemands: the demands with a stage started in the period, the ones whose first PR/MR opened
// in it (PRWithoutEvent of them have a PR and no event of it: the moment is the end of their last
// round), the hours of the period per PR, the hours of the whole life of those demands per PR and
// the time from the creation of each one to its PR.
type FlowDemands struct {
	WithRuns         int      `json:"with_runs"`
	WithPR           int      `json:"with_pr"`
	PRWithoutEvent   int      `json:"pr_without_event"`
	HoursPerPR       *float64 `json:"hours_per_pr"`
	HoursPerPRDemand *float64 `json:"hours_per_pr_demand"`
	LeadHoursMedian  *float64 `json:"lead_hours_median"`
	LeadHoursMax     *float64 `json:"lead_hours_max"`
}

// FlowStops are the stops that wait for a person (core.StopKinds) recorded in the period. A stop
// waits until the next event of its demand that ends one (stopEnders, as in the dossier of the
// coordinator); Open have none yet and do not enter the hours.
type FlowStops struct {
	Count       int                     `json:"count"`
	Open        int                     `json:"open"`
	MedianHours *float64                `json:"median_hours"`
	MaxHours    *float64                `json:"max_hours"`
	ByKind      map[string]FlowStopKind `json:"by_kind"`
}

// FlowStopKind are the stops of one kind.
type FlowStopKind struct {
	Count       int      `json:"count"`
	Open        int      `json:"open"`
	MedianHours *float64 `json:"median_hours"`
	MaxHours    *float64 `json:"max_hours"`
}

// FlowPasses: of the demands that entered the stage in the period (core.StageEntries), how many,
// and the mean and the most times one of them entered it.
type FlowPasses struct {
	Demands int      `json:"demands"`
	Mean    *float64 `json:"mean"`
	Max     int      `json:"max"`
}

func newFigures() *FlowFigures {
	f := &FlowFigures{Outcomes: map[string]int{"passed": 0, "changes_requested": 0, "blocked": 0}, Lost: map[string]FlowLoss{}}
	for _, c := range core.LostClasses {
		f.Lost[c.Key] = FlowLoss{}
	}
	return f
}

// Flow measures the period of in.
func Flow(in FlowInput) FlowReport {
	out := FlowReport{Classes: core.LostClasses, Stages: map[core.Stage]*FlowFigures{}, Passes: map[core.Stage]FlowPasses{}, Stops: FlowStops{ByKind: map[string]FlowStopKind{}}}
	total := newFigures()
	for _, s := range core.AgentStages {
		out.Stages[s] = newFigures()
	}
	within := func(t time.Time) bool { return !t.Before(in.From) && t.Before(in.To) }
	out.Triage = flowTriage(in, within)
	demands := map[string]core.Demand{}
	for _, d := range in.Demands {
		if in.Product == "" || d.ProductID == in.Product {
			demands[d.ID] = d
		}
	}
	runsOf := map[string][]core.Run{}
	lifetime := map[string]float64{}
	lastEnd := map[string]time.Time{}
	active := map[string]bool{}
	for _, r := range in.Runs {
		if _, ok := demands[r.DemandID]; !ok || !core.StageRun(r) {
			continue
		}
		runsOf[r.DemandID] = append(runsOf[r.DemandID], r)
		started, err := parseTime(r.StartedAt)
		if err != nil {
			out.Undated++
			continue
		}
		figures := []*FlowFigures{total, out.Stages[r.Stage]}
		if within(started) {
			active[r.DemandID] = true
			for _, f := range figures {
				f.Started++
				if r.Status == "running" {
					f.Running++
				}
			}
		}
		if r.Status == "running" {
			continue
		}
		finished, err := parseTime(r.FinishedAt)
		if err != nil {
			// An old run closed without its end: its class still counts, with no hours.
			finished = started
		}
		hours := max(finished.Sub(started).Hours(), 0)
		lifetime[r.DemandID] += hours
		if finished.After(lastEnd[r.DemandID]) {
			lastEnd[r.DemandID] = finished
		}
		if !within(finished) {
			continue
		}
		lost := RunLost(r)
		for _, f := range figures {
			f.Finished++
			f.Hours += hours
			if len(r.Repairs) > 0 {
				f.Saved.RepairTried++
			}
			if r.Partial != nil {
				f.Saved.PartialTried++
				switch r.Partial.Result {
				case "kept":
					f.Saved.PartialKept++
				case "failed", "":
					f.Saved.PartialFailed++
				}
			}
			if lost == "" {
				f.Functional++
				f.Outcomes[r.Status]++
				if n := len(r.Repairs); n > 0 && r.Repairs[n-1].Result == "corrected" {
					f.Saved.RepairCorrected++
				}
				if r.Partial != nil && r.Partial.Result == "delivered" {
					f.Saved.PartialDelivered++
				}
				continue
			}
			l := f.Lost[lost]
			l.Runs++
			l.Hours += hours
			f.Lost[lost] = l
		}
	}
	for _, f := range append([]*FlowFigures{total}, stageFigures(out.Stages)...) {
		f.Considered = f.Finished - f.Lost[core.LostEnvironment].Runs
		if f.Considered > 0 {
			f.FunctionalRate = ratio(float64(f.Functional), float64(f.Considered))
		}
		f.Hours = round2(f.Hours)
		for k, l := range f.Lost {
			l.Hours = round2(l.Hours)
			f.Lost[k] = l
		}
	}
	out.Total = *total
	out.Demands.WithRuns = len(active)

	// Events by demand, in the order they were recorded.
	eventsOf := map[string][]core.Event{}
	for _, ev := range in.Events {
		if _, ok := demands[ev.DemandID]; ok {
			eventsOf[ev.DemandID] = append(eventsOf[ev.DemandID], ev)
		}
	}
	for id := range eventsOf {
		list := eventsOf[id]
		sort.SliceStable(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	}

	// The PR of each demand and the time it took.
	var prHours, leads []float64
	prAt := map[string]time.Time{}
	for id, d := range demands {
		var at time.Time
		found := false
		for _, ev := range eventsOf[id] {
			if ev.Kind == "pr_open" {
				if t, err := parseTime(ev.CreatedAt); err == nil {
					at, found = t, true
					break
				}
			}
		}
		fallback := false
		if !found && d.PRURL != "" {
			at, found, fallback = lastEnd[id], !lastEnd[id].IsZero(), true
		}
		if !found || !within(at) {
			continue
		}
		out.Demands.WithPR++
		prAt[id] = at
		if fallback {
			out.Demands.PRWithoutEvent++
		}
		prHours = append(prHours, lifetime[id])
		if created, err := parseTime(d.CreatedAt); err == nil && !at.Before(created) {
			leads = append(leads, at.Sub(created).Hours())
		}
	}
	if n := out.Demands.WithPR; n > 0 {
		out.Demands.HoursPerPR = ratio(total.Hours, float64(n))
		out.Demands.HoursPerPRDemand = ratio(sum(prHours), float64(n))
	}
	out.Demands.LeadHoursMedian, out.Demands.LeadHoursMax = median(leads), maximum(leads)

	// The stops that wait for a person.
	var all []float64
	byKind := map[string][]float64{}
	// And the ones after the analysis, by cause (decision 95).
	out.Autonomy = flowAutonomy(demands, runsOf, within)
	var after []float64
	byCause := map[string][]float64{}
	for _, list := range eventsOf {
		for i, ev := range list {
			if !core.Contains(core.StopKinds, ev.Kind) {
				continue
			}
			at, err := parseTime(ev.CreatedAt)
			if err != nil || !within(at) {
				continue
			}
			k := out.Stops.ByKind[ev.Kind]
			k.Count++
			out.Stops.Count++
			cause := core.StopCause(ev.Kind, ev.Message, afterAnalysis(runsOf[ev.DemandID], at))
			c := out.Autonomy.After.ByKind[cause]
			if cause != core.CauseAnalysis {
				c.Count++
				out.Autonomy.After.Count++
			}
			ended := false
			for _, next := range list[i+1:] {
				if !core.Contains(stopEnders, next.Kind) {
					continue
				}
				if end, err := parseTime(next.CreatedAt); err == nil && !end.Before(at) {
					h := end.Sub(at).Hours()
					all = append(all, h)
					byKind[ev.Kind] = append(byKind[ev.Kind], h)
					if cause != core.CauseAnalysis {
						after = append(after, h)
						byCause[cause] = append(byCause[cause], h)
					}
					ended = true
				}
				break
			}
			if !ended {
				k.Open++
				out.Stops.Open++
				if cause != core.CauseAnalysis {
					c.Open++
					out.Autonomy.After.Open++
				}
			}
			out.Stops.ByKind[ev.Kind] = k
			if cause != core.CauseAnalysis {
				out.Autonomy.After.ByKind[cause] = c
			}
		}
	}
	out.Cost = flowCost(demands, eventsOf, within)
	out.Contract = flowContract(demands, eventsOf, within)
	out.Recovery = flowRecovery(demands, eventsOf, in.Unclassified, within)
	out.Environments = flowEnvironments(demands, runsOf, in.EnvWaits, within)
	flowEnvOps(&out.Environments, demands, runsOf, in.Envs, within)
	out.Sessions = flowSessions(runsOf, prAt, within)
	out.Convergence = flowConvergence(runsOf, within)
	out.CommitChecks = flowCommitChecks(runsOf, within)
	out.EvidenceBook = flowEvidenceBook(runsOf, within)
	out.Stops.MedianHours, out.Stops.MaxHours = median(all), maximum(all)
	out.Autonomy.After.MedianHours, out.Autonomy.After.MaxHours = median(after), maximum(after)
	for cause, c := range out.Autonomy.After.ByKind {
		c.MedianHours, c.MaxHours = median(byCause[cause]), maximum(byCause[cause])
		out.Autonomy.After.ByKind[cause] = c
	}
	for kind, k := range out.Stops.ByKind {
		k.MedianHours, k.MaxHours = median(byKind[kind]), maximum(byKind[kind])
		out.Stops.ByKind[kind] = k
	}

	// The entries of each demand into the stages.
	counts := map[core.Stage][]int{}
	for _, runs := range runsOf {
		n := map[core.Stage]int{}
		for _, e := range core.StageEntries(runs) {
			if at, err := parseTime(e.At); err == nil && within(at) {
				n[e.Stage]++
			}
		}
		for s, c := range n {
			counts[s] = append(counts[s], c)
		}
	}
	for _, s := range core.AgentStages {
		p := FlowPasses{Demands: len(counts[s])}
		values := []float64{}
		for _, c := range counts[s] {
			values = append(values, float64(c))
			p.Max = max(p.Max, c)
		}
		if len(values) > 0 {
			p.Mean = ratio(sum(values), float64(len(values)))
		}
		out.Passes[s] = p
	}
	return out
}

func stageFigures(m map[core.Stage]*FlowFigures) []*FlowFigures {
	out := []*FlowFigures{}
	for _, s := range core.AgentStages {
		out = append(out, m[s])
	}
	return out
}

// RunLost is the class (core.LostClasses) of a finished stage run without a result on the work,
// or "" for one with a result. A run that recorded its class (Run.Lost) keeps it; an older one is
// classified by what it recorded then: its status, its reopenings and the text of its error.
func RunLost(r core.Run) string {
	if core.Functional(r) {
		return ""
	}
	if r.Lost != "" {
		return r.Lost
	}
	return lostByText(r)
}

// unfinishedError is a stage whose agent stopped without finishing, with nothing for a person to
// decide: its text is the one the stage always gave.
type unfinishedError struct{ text string }

func (e unfinishedError) Error() string { return e.text }

func unfinished(text string) error { return unfinishedError{text} }

// lostOf is the class of a stage that ended with err, from the kind of the error, when it ends.
// cancelled: the context of the demand was cancelled (a pause, a cancellation, a stop). What the
// kind does not tell is classified by the text, as an old run.
func lostOf(err error, r core.Run, cancelled bool) string {
	var down *runner.EnvironmentError
	var refusal *runner.ReportRefusal
	var infra *runner.InfrastructureError
	var undone unfinishedError
	text := err.Error()
	switch {
	case cancelled:
		return core.LostCancelled
	case errors.As(err, &down):
		return core.LostEnvironment
	case repairRefused(r) || errors.As(err, &refusal):
		return core.LostRefused
	case errors.Is(err, context.DeadlineExceeded):
		return core.LostTimeout
	case errors.Is(err, context.Canceled):
		return core.LostCancelled
	case fromAgent(err) && accountText(text):
		return core.LostAccount
	case errors.Is(err, runner.ErrVMHung), errors.Is(err, runner.ErrGateSessionLost), errors.Is(err, runner.ErrNoResources), errors.As(err, &infra), fromAgent(err) && infraRun(text):
		return core.LostInfrastructure
	case errors.As(err, &undone):
		return core.LostUnfinished
	}
	r.Status, r.Error = "failed", text
	return lostByText(r)
}

// repairRefused: the session of the stage was reopened to correct a refused report (decision
// 84) and the last reopening did not end in an accepted one.
func repairRefused(r core.Run) bool {
	n := len(r.Repairs)
	return n > 0 && r.Repairs[n-1].Result != "corrected"
}

// refusalPrefixes begin the errors of a report the controller refused for its form, in lower
// case: the ones runner.collect, core.ValidateReport, core.ConsolidateFindings, the decisions
// of the report and Step give, and two that decision 83 retired.
var refusalPrefixes = []string{
	"parecer", "aprovação", "evidência", "achado", "reclassificação do achado", "artefato da resolução",
	"análise sem plano", "análise de melhoria sem", "teste ", "falha declarada", "proposta visual",
	"homologação aprovada sem", "etapa de leitura alterou", "testador alterou", "a entrega contém",
	"a análise de uma melhoria não pede", "a análise de uma correção não pede", "harness não produziu parecer",
	"demanda contém mais de 100 achados", "o critério do achado", "só testes ou homologação confirmam",
	// What the agent left in the workspace of a VM and the controller could not take
	// (runner/workspace.go, and the copy of its output folder in runner/pool.go). The format of
	// the first one was "...pela VM: <name>" before it became "...pela VM (<why>)".
	"arquivo inválido no workspace devolvido pela VM", "nome inválido no workspace devolvido pela VM",
	"caminho fora do workspace devolvido pela VM", "arquivo devolvido pela VM excede limite",
	"workspace devolvido pela VM excede limite", "link ou tipo de arquivo não permitido no workspace devolvido pela VM",
	"remoção fora do workspace recusada", "cópia da VM excede limite",
}

// unfinishedPrefixes begin the errors of unfinishedError.
var unfinishedPrefixes = []string{"agente não conseguiu comprovar a entrega", "a análise não seguiu com o pedido", "desenvolvimento não produziu alterações"}

// infraPrefixes begin the errors of the infrastructure of the controller: containers, the boot
// and the preparation of a VM (runner/winvm.go, runner/pool.go), and the transport of the
// workspace to and from it (runner/workspace.go). A new run gets most of them by their type
// (runner.InfrastructureError); a kept VM that did not boot and a broken transport have none.
var infraPrefixes = []string{
	runner.ErrVMHung.Error(), runner.ErrGateSessionLost.Error(), runner.ErrNoResources.Error(), "criação do container", "container não iniciou",
	"a imagem não tem o agente de sessão", "o marcador de pronto do agente de sessão", "agente de sessão da imagem incompatível",
	"KVM indisponível", "execução Windows não configurada", "pasta de imagens de VM contém", "criação da VM",
	"código de saída ilegível", "VM sem endereço na rede", "porta SSH da VM não publicada", "VM não entregou workspace completo",
	"empacotar o workspace para a VM", "arquivo mudou durante o empacotamento", "arquivo devolvido pela VM com tamanho inválido",
	"pasta do workspace não pôde ser criada", "tamanho diferente do declarado", "arquivo do workspace devolvido pela VM está incompleto",
	"entrega do workspace devolvida pela VM está incompleta ou inválida", "lista do workspace devolvida pela VM é inválida",
}

// infraForms are the errors of the infrastructure that a prefix does not tell: a command of git
// run by the controller (gitops.run: "git <command>: <output>", and "git diff --raw: ...") and
// the writing of a file the VM delivered. A git that failed without a word leaves only
// "git <command>:", so the form ends at the colon.
var infraForms = []*regexp.Regexp{
	regexp.MustCompile(`^git [^\s:]+( --[a-z-]+)?:(\s|$)`),
	regexp.MustCompile(`^gravar .* do workspace devolvido pela vm: `),
}

func infraText(lower string) bool {
	if hasPrefix(lower, infraPrefixes) {
		return true
	}
	for _, f := range infraForms {
		if f.MatchString(lower) {
			return true
		}
	}
	return false
}

func hasPrefix(text string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(text, strings.ToLower(p)) {
			return true
		}
	}
	return false
}

func accountText(text string) bool {
	_, refused := credentialInvalid(text)
	limited, _ := usageLimit(text, time.Now())
	return refused || limited
}

// lostByText classifies a run without Run.Lost by what it recorded.
func lostByText(r core.Run) string {
	text := strings.TrimSpace(r.Error)
	lower := strings.ToLower(text)
	switch {
	case r.Status == "interrupted":
		return core.LostRestart
	case r.Status == "blocked":
		// A stop before the agent (a prerequisite held at the start), with no report.
		return core.LostOther
	case r.Status != "failed":
		return core.LostUnrecorded
	case strings.HasPrefix(text, runner.EnvironmentDown):
		return core.LostEnvironment
	case strings.Contains(lower, "context canceled"):
		return core.LostCancelled
	case repairRefused(r) || hasPrefix(lower, refusalPrefixes):
		return core.LostRefused
	case strings.Contains(lower, "limite de tempo") || strings.Contains(lower, "deadline exceeded"):
		return core.LostTimeout
	case accountText(text):
		return core.LostAccount
	case infraText(lower) || infraRun(text):
		return core.LostInfrastructure
	case hasPrefix(lower, unfinishedPrefixes):
		return core.LostUnfinished
	case text == "" && gatesInterrupted(r):
		return core.LostGates
	case text == "":
		return core.LostUnrecorded
	}
	return core.LostOther
}

// gatesInterrupted: an official check of the run ended by its time or by the infrastructure.
func gatesInterrupted(r core.Run) bool {
	for _, c := range r.Checks {
		if c.Failure != nil && (c.Failure.Reason == "timeout" || c.Failure.Reason == "infrastructure") {
			return true
		}
	}
	return false
}

func parseTime(s string) (time.Time, error) { return time.Parse(time.RFC3339Nano, s) }

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func ratio(a, b float64) *float64 {
	if b == 0 {
		return nil
	}
	v := round2(a / b)
	return &v
}

func sum(xs []float64) float64 {
	t := 0.0
	for _, x := range xs {
		t += x
	}
	return t
}

func median(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	s := append([]float64{}, xs...)
	sort.Float64s(s)
	m := s[len(s)/2]
	if len(s)%2 == 0 {
		m = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	m = round2(m)
	return &m
}

func maximum(xs []float64) *float64 {
	if len(xs) == 0 {
		return nil
	}
	m := xs[0]
	for _, x := range xs {
		m = max(m, x)
	}
	m = round2(m)
	return &m
}

// sessionClass is how a run used the session of its role: resumed, new or unrecorded.
func sessionClass(r core.Run) string {
	switch {
	case r.Session == nil:
		return "unrecorded"
	case r.Session.Mode == core.SessionResumed:
		return "resumed"
	}
	return "new"
}

// flowSessions measures the runs by the session of their role (FlowSessions).
func flowSessions(runsOf map[string][]core.Run, prAt map[string]time.Time, within func(time.Time) bool) FlowSessions {
	out := FlowSessions{NewReasons: map[string]int{}, ColdReasons: map[string]int{}, ByReason: map[string]FlowBench{}}
	prepReason := map[string][]float64{}
	figures := map[string]*FlowSessionFigures{"resumed": &out.Resumed, "new": &out.New, "unrecorded": &out.Unrecorded}
	agent := map[string][]float64{}
	prep := map[string][]float64{}
	for id, runs := range runsOf {
		list := append([]core.Run{}, runs...)
		sort.SliceStable(list, func(i, j int) bool { return earlier(list[i].StartedAt, list[j].StartedAt) })
		seen := map[string]bool{}
		for _, r := range list {
			fresh := 0
			if r.Report != nil {
				for _, f := range r.Report.FindingDetails {
					if !seen[f.ID] && f.Kind == "defect" {
						fresh++
					}
				}
			}
			finished, err := parseTime(r.FinishedAt)
			if r.Status != "running" && err == nil && within(finished) {
				class := sessionClass(r)
				f := figures[class]
				f.Finished++
				lost := RunLost(r)
				if lost != core.LostEnvironment {
					f.Considered++
				}
				if lost == "" {
					f.Functional++
				}
				if r.Times.AgentMS > 0 {
					agent[class] = append(agent[class], float64(r.Times.AgentMS)/60000)
				}
				if (r.Stage == core.Testing || r.Stage == core.Review) && r.Report != nil {
					f.CheckEntries++
					f.NewFindings += fresh
				}
				if s := r.Session; s != nil {
					if s.Mode == core.SessionNew {
						out.NewReasons[s.Reason]++
					}
					bench := &out.Cold
					if s.Bench == core.BenchWarm {
						bench = &out.Warm
					} else {
						out.ColdReasons[s.BenchReason]++
					}
					bench.Runs++
					by := out.ByReason[s.BenchReason]
					by.Runs++
					out.ByReason[s.BenchReason] = by
					if r.Times.PreparationMS > 0 {
						prep[s.Bench] = append(prep[s.Bench], float64(r.Times.PreparationMS)/1000)
						prepReason[s.BenchReason] = append(prepReason[s.BenchReason], float64(r.Times.PreparationMS)/1000)
					}
				}
			}
			if r.Report != nil {
				for _, f := range r.Report.FindingDetails {
					seen[f.ID] = true
				}
			}
		}
		at, ok := prAt[id]
		if !ok {
			continue
		}
		class := "unrecorded"
		recorded := len(list) > 0
		for _, r := range list {
			recorded = recorded && r.Session != nil
		}
		if recorded {
			class = "new"
			for _, r := range list {
				if sessionClass(r) == "resumed" {
					class = "resumed"
				}
			}
		}
		before := []core.Run{}
		for _, r := range list {
			if t, err := parseTime(r.StartedAt); err == nil && t.Before(at) {
				before = append(before, r)
			}
		}
		passes := core.StagePasses(before)
		total := 0
		for _, n := range passes {
			total += n
		}
		d := map[string]*FlowSessionDemands{"resumed": &out.Demands.Resumed, "new": &out.Demands.New, "unrecorded": &out.Demands.Unrecorded}[class]
		d.WithPR++
		if len(passes) > 0 {
			agent["entries_"+class] = append(agent["entries_"+class], float64(total)/float64(len(passes)))
		}
	}
	for class, f := range figures {
		if f.Considered > 0 {
			f.FunctionalRate = ratio(float64(f.Functional), float64(f.Considered))
		}
		if f.CheckEntries > 0 {
			f.NewFindingsPerEntry = ratio(float64(f.NewFindings), float64(f.CheckEntries))
		}
		f.AgentMinutesMedian = median(agent[class])
	}
	for class, d := range map[string]*FlowSessionDemands{"resumed": &out.Demands.Resumed, "new": &out.Demands.New, "unrecorded": &out.Demands.Unrecorded} {
		if values := agent["entries_"+class]; len(values) > 0 {
			d.EntriesPerStage = ratio(sum(values), float64(len(values)))
		}
	}
	out.Warm.PreparationSecondsMedian, out.Cold.PreparationSecondsMedian = median(prep[core.BenchWarm]), median(prep[core.BenchCold])
	for why, by := range out.ByReason {
		by.PreparationSecondsMedian = median(prepReason[why])
		out.ByReason[why] = by
	}
	return out
}
