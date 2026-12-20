package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
)

const incidentComponentsMax = 128

// componentGateIdentity excludes other gates, time budgets and prose. An increase
// in timeout is mitigation of the same timeout, not a new functional failure.
func componentGateIdentity(p core.Product, c core.CheckResult) string {
	return core.CaseDigest([]any{p.ID, p.RepoURL, p.Platform, c.Name, c.Kind, c.Command})
}

func incidentEvidence(d core.Demand, r core.Run, c core.CheckResult) core.IncidentEvidence {
	evidence, cut := caseEvidenceSummary(c)
	n, bytes := 0, 0
	for _, path := range evidence {
		if n >= 8 || bytes+len(path) > 2048 {
			break
		}
		n++
		bytes += len(path)
	}
	cut = cut || n < len(evidence)
	evidence = evidence[:n]
	sha := r.InputSHA
	if r.Stage == core.Testing && r.OutputSHA != "" {
		sha = r.OutputSHA
	}
	if c.Environment != nil && c.Environment.CommitSHA != "" {
		sha = c.Environment.CommitSHA
	}
	ref := core.IncidentEvidence{RunID: r.ID, DemandID: d.ID, Stage: r.Stage, Check: c.Name, Attempt: c.Attempt, CommitSHA: sha, At: r.FinishedAt, Artifacts: evidence, Truncated: cut}
	if ref.At == "" {
		ref.At = core.Now()
	}
	if r.Stage == core.ProofStage || r.Stage == core.HealthStage {
		ref.DocumentID = r.DemandID
	}
	return ref
}

// stopComponents uses the actual, current run, not bounded feedback summaries or
// text the model wrote. Missing case identity never becomes a suite-wide defect.
func stopComponents(d core.Demand, stage core.Stage, since, at string, runs []core.Run) ([]core.CauseComponent, int) {
	var last *core.Run
	for i := range runs {
		r := &runs[i]
		if r.Stage != stage || earlier(at, r.StartedAt) || since != "" && earlier(r.StartedAt, since) {
			continue
		}
		if last == nil || earlier(last.StartedAt, r.StartedAt) {
			last = r
		}
	}
	if last == nil {
		return nil, 0
	}
	components := componentsForRun(d, *last)
	total := len(components)
	if total > incidentComponentsMax {
		components = components[:incidentComponentsMax]
	}
	bytes := 0
	for i, c := range components {
		b, _ := json.Marshal(c)
		bytes += len(b)
		if bytes > 64<<10 {
			components = components[:i]
			break
		}
	}
	return components, total
}

func componentsForRun(d core.Demand, r core.Run) []core.CauseComponent {
	var out []core.CauseComponent
	resources := []string{}
	for _, resource := range d.Product.SharedResources {
		resources = core.Add(resources, core.ResourceKey(resource.Name))
	}
	sort.Strings(resources)
	seen := map[string]bool{}
	for _, check := range r.Checks {
		if check.Passed || check.Skipped || check.Waived || check.Reused != nil || check.EffectivePassed != nil && *check.EffectivePassed || check.BaseCovered() {
			continue
		}
		base := core.CauseComponent{ProductID: d.ProductID, Check: check.Name, GateIdentity: componentGateIdentity(d.Product, check), Resources: resources, Source: "gate", IdentityState: "absent", Environment: check.Environment, Groupable: true, Evidence: incidentEvidence(d, r, check)}
		var envKey any = []string{"absent", d.Product.Platform, d.Product.RunnerImage, d.Product.VMImage, d.Product.TestEnvironmentRevision, core.CaseDigest(d.Product.SetupCommand)}
		if o := check.Environment; o != nil {
			base.IdentityState = "incomplete"
			if o.Version == core.ObservationContract && o.Identity != "" && o.Comparable {
				base.IdentityState = "observed"
			}
			// The full observation's Configuration includes all gates. Components use
			// only this gate plus runtime/image/fixtures/revision, across gate sets.
			envKey = []string{o.Version, o.Runtime, o.Image, o.Sources, o.EnvironmentVersion, o.EnvironmentRevision, core.CaseDigest(d.Product.SetupCommand)}
		}
		add := func(c core.CauseComponent) {
			c.ID = core.IncidentContract + ":" + core.CaseDigest([]any{c.ProductID, c.Class, c.GateIdentity, c.CaseID, c.Signature, c.FailureType, c.SourceDigest, c.CaseConfiguration, c.CaseAdapter, c.CaseToolVersion, c.Resources, c.Source, c.IdentityState, envKey})
			if !c.Groupable {
				c.ID = core.IncidentContract + ":" + core.CaseDigest([]string{c.ID, r.ID, fmt.Sprint(check.Attempt)})
			}
			if !seen[c.ID] {
				out = append(out, c)
				seen[c.ID] = true
			}
		}
		operational := ""
		if check.TimedOut {
			operational = "timeout"
		} else if check.Failure != nil && core.Contains([]string{"timeout", "infrastructure"}, check.Failure.Reason) {
			operational = check.Failure.Reason
		}
		if operational != "" {
			c := base
			c.Class, c.Text = operational, "Interrupção operacional em "+check.Name
			if operational == "timeout" {
				c.Text = "Tempo esgotado em " + check.Name
			}
			if operational == "infrastructure" {
				c.Groupable = false
			}
			add(c)
		}
		observed := 0
		if cases := check.CaseResults; cases != nil && cases.Version == core.CaseContract && cases.ReportState == "valid" && !cases.Truncated {
			for _, item := range cases.Cases {
				accepted := false
				for _, use := range check.DecisionApplications {
					accepted = accepted || use.CaseID == item.CaseID && use.Signature == item.Signature
				}
				if accepted {
					continue
				}
				if item.Status != "failed" || item.ExpectedFailure || item.CaseID == "" || item.Signature == "" {
					continue
				}
				c := base
				c.Class, c.CaseID, c.Signature, c.FailureType, c.SourceDigest = "case_failure", item.CaseID, item.Signature, item.FailureType, item.SourceDigest
				c.CaseConfiguration, c.CaseAdapter, c.CaseToolVersion = cases.Configuration, cases.Adapter, cases.ToolVersion
				c.Text = "Caso falho em " + check.Name + ": " + item.Name
				if !item.DurationComplete || item.Flaky || item.SourceDigest == "" || !cases.Comparable {
					c.IdentityState = "incomplete"
				}
				add(c)
				observed++
			}
		}
		if operational == "" && observed == 0 {
			c := base
			c.Class, c.Text, c.Groupable = "unidentified_gate_failure", "Falha sem identidade de caso em "+check.Name, false
			add(c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

var ErrIncidentConflict = errors.New("o incidente mudou; atualize o estado antes de decidir")

// UpdateIncident records intent, never success and never execution authorization.
func (e *Engine) UpdateIncident(id string, in core.IncidentUpdate, by string) (core.RecurringCause, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || len([]rune(in.Reason)) > 500 {
		return core.RecurringCause{}, errors.New("informe o motivo em até 500 caracteres")
	}
	if !core.Contains([]string{core.RecurringMitigated, core.RecurringFixing, core.RecurringRecovering}, in.Status) {
		return core.RecurringCause{}, errors.New("estado de declaração inválido; resolução exige evidência")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.registryMu.Lock()
	defer e.registryMu.Unlock()
	var it core.RecurringCause
	if e.Store.Get(core.RecurringKind, id, &it) != nil {
		return it, ErrNoRecurring
	}
	if it.Revision != in.Revision {
		return it, ErrIncidentConflict
	}
	if !it.Active() {
		return it, ErrNoRecurring
	}
	in.Reason = security.Redact(in.Reason)
	if in.Status == core.RecurringRecovering {
		if it.Version != core.IncidentContract || it.Component == nil || it.Component.IdentityState != "observed" || !it.Component.Groupable {
			return it, errors.New("causa ou ambiente sem identidade suficiente; delimite a causa antes de comprovar recuperação")
		}
		var d core.Demand
		if !core.Contains(it.Demands, in.DemandID) || e.Store.Get("demand", in.DemandID, &d) != nil || d.ProductID != it.ProductID {
			return it, errors.New("escolha uma demanda afetada pelo incidente")
		}
		var p core.Product
		if e.Store.Get("product", it.ProductID, &p) != nil || p.RepoURL != d.Product.RepoURL {
			return it, errors.New("produto atual não corresponde ao repositório da demanda")
		}
		sha := ""
		switch in.Role {
		case "candidate":
			sha = d.CandidateSHA
		case "origin":
			sha = d.BaseSHA
		case "target":
			sha = d.TargetSHA
		}
		if !reuseSHA.MatchString(sha) || healthConfiguration(p) == "" || mutableObservation(p) != "" {
			return it, errors.New("alvo ou contexto atual não permite comprovar recuperação")
		}
		if in.Role == "candidate" && healthConfiguration(d.Product) != healthConfiguration(p) {
			return it, errors.New("o candidato usa configuração congelada diferente; escolha um baseline autorizado com contexto atual, sem alterar a demanda")
		}
		if _, ok := core.FindCheck(p, it.Component.Check); !ok {
			return it, errors.New("verificação original não existe no cadastro atual")
		}
		boundary, err := e.Store.IncidentRunBoundary()
		if err != nil {
			return it, err
		}
		it.Recovery = &core.IncidentRecovery{Criterion: incidentCriterion(*it.Component), Target: &core.RecoveryTarget{RunBoundary: boundary, DemandID: d.ID, Role: in.Role, CommitSHA: sha, Configuration: healthConfiguration(p), EnvironmentRevision: p.TestEnvironmentRevision, At: core.Now(), By: by}, Reason: "aguardando execução completa posterior no alvo; nenhum teste foi iniciado"}
		it.Owner, it.OwnerBackup = p.Owner, p.OwnerBackup
	} else if it.Recovery != nil {
		it.Recovery.Target = nil
		it.Recovery.Evidence = nil
		it.Recovery.Environment = nil
	}
	it.Status = in.Status
	it.History = append(it.History, core.IncidentTransition{Status: in.Status, At: core.Now(), By: by, Reason: in.Reason, Target: incidentTarget(it)})
	boundIncidentHistory(&it)
	it.Revision++
	if err := e.Store.Put(core.RecurringKind, it.ID, it); err != nil {
		return it, err
	}
	_ = e.Store.Event("", "recurring_cause", fmt.Sprintf("%s declarou o incidente “%s” como %s: %s. A declaração não inicia teste nem retoma demandas.", by, it.Text, core.RecurringStateNames[it.Status], in.Reason))
	return it, nil
}

func incidentTarget(it core.RecurringCause) *core.RecoveryTarget {
	if it.Recovery != nil {
		return it.Recovery.Target
	}
	return nil
}
func incidentCriterion(c core.CauseComponent) string {
	if c.Class == "case_failure" {
		return "Caso exato aprovado sem instabilidade, omissão ou falha esperada em verificação completa posterior no alvo atual; outros casos continuam bloqueando"
	}
	return "Verificação original concluída posteriormente sem interrupção, dispensa, omissão ou reuso no alvo atual; falhas funcionais continuam bloqueando"
}
