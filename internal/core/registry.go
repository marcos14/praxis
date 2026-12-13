package core

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Recurring causes and proposals of a change of the registration of a product (docs/COORDENADOR.md
// 9.8; docs/COORDENADOR-ATIVO.md 3.7). A cause that stops several demands of the same product in a
// short time is one problem, not many: the controller counts it by the print of the cause (PrintStop,
// never the text of a model) and keeps it as one item (RecurringCause). When the cause is in the
// registration of the product, the coordinator (or the controller itself, by rule) attaches a proposal
// of a change of the registration (RegistryProposal), from a closed list validated here. A proposal never
// changes the registration: only the click of a person who may edit the product applies it.

// The rule of a recurring cause: the same print in at least RecurringMinDemands different demands of
// the same product within RecurringWindow. An item closes by itself after RecurringQuiet without a new
// stop with its print.
const (
	RecurringMinDemands = 3
	RecurringWindow     = 24 * time.Hour
	RecurringQuiet      = 7 * 24 * time.Hour
)

// RecurringKind is the kind of the documents of the recurring causes.
const RecurringKind = "recurring_cause"

// States of a recurring cause.
const (
	RecurringOpen      = "open"      // the cause keeps stopping demands; no proposal yet
	RecurringProposed  = "proposed"  // a proposal of a change of the registration waits for a person
	RecurringResolved  = "resolved"  // a change of the registration answered it
	RecurringDismissed = "dismissed" // a person said it is not one problem, with a reason
	RecurringClosed    = "closed"    // no new stop with its print for RecurringQuiet
)

// RecurringStateNames say the states for a person.
var RecurringStateNames = map[string]string{RecurringOpen: "Aberta", RecurringProposed: "Proposta aguardando", RecurringResolved: "Resolvida (conferir evidência)",
	RecurringMitigated: "Mitigada; falta comprovar recuperação", RecurringFixing: "Em correção", RecurringRecovering: "Recuperação em teste",
	RecurringDismissed: "Descartada por uma pessoa", RecurringClosed: "Encerrada por inatividade; sem prova de recuperação"}

// RecurringStop is one stop of a recurring cause.
type RecurringStop struct {
	ComponentID string            `json:"component_id,omitempty"`
	Evidence    *IncidentEvidence `json:"evidence,omitempty"`
	DemandID    string            `json:"demand_id"`
	ProductID   string            `json:"product_id,omitempty"`
	EventID     int64             `json:"event_id"`
	Print       string            `json:"print,omitempty"`
	At          string            `json:"at"`
}

// RecurringCause is one cause that stopped several demands of a product.
type RecurringCause struct {
	Revision       int                  `json:"revision,omitempty"`
	Version        string               `json:"version,omitempty"`
	Component      *CauseComponent      `json:"component,omitempty"`
	Recovery       *IncidentRecovery    `json:"recovery,omitempty"`
	Owner          string               `json:"owner,omitempty"`
	OwnerBackup    string               `json:"owner_backup,omitempty"`
	History        []IncidentTransition `json:"history,omitempty"`
	HistoryOmitted int                  `json:"history_omitted,omitempty"`
	PreviousID     string               `json:"previous_id,omitempty"`
	ID             string               `json:"id"`
	ProductID      string               `json:"product_id"`
	Print          string               `json:"print"`
	Key            string               `json:"key"`
	Text           string               `json:"text"`
	Situation      Situation            `json:"situation"`
	Stage          Stage                `json:"stage,omitempty"`
	// Checks are the checks of the product the cause names as out of time (from the print), as the
	// registration names them; empty for any other cause.
	Checks  []string        `json:"checks,omitempty"`
	Stops   []RecurringStop `json:"stops"`
	Demands []string        `json:"demands"`
	FirstAt string          `json:"first_at"`
	LastAt  string          `json:"last_at"`
	Status  string          `json:"status"`
	// Diagnosis is the diagnosis of the first analysis of one of its stops that has one, and the
	// coordination it came from.
	Diagnosis             string `json:"diagnosis,omitempty"`
	DiagnosisCoordination string `json:"diagnosis_coordination,omitempty"`
	// ProposalID is the latest proposal of a change of the registration for it.
	ProposalID string `json:"proposal_id,omitempty"`
	// NoticeAt is when the notice of the item went to who manages the coordinator (once per item).
	NoticeAt string `json:"notice_at,omitempty"`
	// The end: resolved by a change of the registration (Resolution says which, by whom), dismissed by a
	// person with a reason, or closed by itself.
	Resolution  string `json:"resolution,omitempty"`
	ResolvedAt  string `json:"resolved_at,omitempty"`
	DismissedBy string `json:"dismissed_by,omitempty"`
	DismissedAt string `json:"dismissed_at,omitempty"`
	Reason      string `json:"reason,omitempty"`
	ClosedAt    string `json:"closed_at,omitempty"`
	CreatedAt   string `json:"created_at"`
	// Question is the latest question asked to a person about this cause (ask_person at a stop of one
	// of its demands); Answers are the questions about it that a person answered, oldest first. One
	// question per cause: while Question is open, the coordinator does not ask it again for another
	// demand of the item.
	Question *RecurringQuestion  `json:"question,omitempty"`
	Answers  []RecurringQuestion `json:"answers,omitempty"`
}

// RecurringAskOpen is how long a question about a recurring cause, not answered, keeps the coordinator
// from asking it again for another demand of the item.
const RecurringAskOpen = 7 * 24 * time.Hour

// RecurringQuestion is a question asked to a person about a recurring cause: at which demand and stop,
// when, by whom, the text, and the answer once there is one.
type RecurringQuestion struct {
	DemandID    string `json:"demand_id"`
	Ref         string `json:"ref,omitempty"`
	Title       string `json:"title,omitempty"`
	QuestionID  string `json:"question_id"`
	StopEventID int64  `json:"stop_event_id"`
	Text        string `json:"text"`
	By          string `json:"by"`
	At          string `json:"at"`
	Reply       string `json:"reply,omitempty"`
	RepliedBy   string `json:"replied_by,omitempty"`
	RepliedAt   string `json:"replied_at,omitempty"`
	// Reopened are the other demands of the item whose analysis the answer opened again; Left, the ones
	// over the bound (RecurringReopenMax), which keep the analysis they had.
	Reopened []string `json:"reopened,omitempty"`
	Left     []string `json:"left,omitempty"`
}

// RecurringReopenMax bounds the other demands of an item whose analysis one answer opens again.
const RecurringReopenMax = 5

// DemandLabel names the demand of a question: its number, or its title.
func (q RecurringQuestion) DemandLabel() string {
	if q.Ref != "" {
		return "#" + q.Ref
	}
	if q.Title != "" {
		return "“" + q.Title + "”"
	}
	return "outra demanda"
}

// Active reports whether the item still gathers the stops of its print (open, or with a proposal).
func (r RecurringCause) Active() bool {
	return r.Status == RecurringOpen || r.Status == RecurringProposed || r.Status == RecurringMitigated || r.Status == RecurringFixing || r.Status == RecurringRecovering
}

// Ended is when the item stopped gathering stops (empty while it is active).
func (r RecurringCause) Ended() string {
	for _, at := range []string{r.ResolvedAt, r.DismissedAt, r.ClosedAt} {
		if at != "" {
			return at
		}
	}
	return ""
}

// RecurringDemandsOf are the different demands of product with a stop of print within RecurringWindow
// before now and after after (the end of the latest item of the same cause; empty: no end), oldest
// first. The rule holds when they are RecurringMinDemands or more.
func RecurringDemandsOf(stops []RecurringStop, product, print string, now time.Time, after string) []string {
	since := now.Add(-RecurringWindow)
	list := append([]RecurringStop{}, stops...)
	sort.SliceStable(list, func(i, j int) bool { return list[i].At < list[j].At })
	out := []string{}
	for _, s := range list {
		if s.ProductID != product || s.Print != print {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, s.At)
		if err != nil || t.Before(since) || t.After(now) || (after != "" && s.At <= after) {
			continue
		}
		if !Contains(out, s.DemandID) {
			out = append(out, s.DemandID)
		}
	}
	return out
}

// Recurring reports whether the stops make a recurring cause of print in product now (RecurringDemandsOf).
func Recurring(stops []RecurringStop, product, print string, now time.Time, after string) bool {
	return len(RecurringDemandsOf(stops, product, print, now, after)) >= RecurringMinDemands
}

// PrintChecks are the checks a print names as out of time (a check that ran out of time, or the limit
// of cycles reached with checks out of time), in lower case as the key keeps them; empty for any other
// cause.
func PrintChecks(p StopPrint) []string {
	parts := strings.SplitN(p.Key, "|", 3)
	if len(parts) != 3 {
		return nil
	}
	cause := parts[2]
	var list string
	switch {
	case strings.HasPrefix(cause, "limite da verificação:"):
		list = strings.TrimPrefix(cause, "limite da verificação:")
	case strings.HasPrefix(cause, "limite de ciclos:tempo "):
		list = strings.TrimPrefix(cause, "limite de ciclos:tempo ")
	default:
		return nil
	}
	out := []string{}
	for _, n := range strings.Split(list, ",") {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// RecurringText is the item in one line for the input of a coordination: the cause, how many demands
// and stops, since when, the proposal and the state.
func RecurringText(r RecurringCause, proposal string) string {
	since := ""
	if t, err := time.Parse(time.RFC3339Nano, r.FirstAt); err == nil {
		since = " desde " + MomentText(t)
	}
	if proposal == "" {
		proposal = "nenhuma ainda"
	}
	return fmt.Sprintf("causa recorrente já identificada: %s, em %d demandas e %d paradas deste produto%s; proposta: %s; estado: %s", r.Text, len(r.Demands), len(r.Stops), since, proposal, strings.ToLower(RecurringStateNames[r.Status]))
}

// RegistryProposalKind is the kind of the documents of the proposals of a change of the registration.
const RegistryProposalKind = "registry_proposal"

// Kinds of a proposal of a change of the registration (the closed list).
const (
	ProposeCheckLimit       = "check_time_limit"
	ProposeCheckMeasurement = "check_measurement"
	ProposeSharedResource   = "shared_resource"
	ProposeOwner            = "product_owner"
)

// ProposalKinds is the closed list, in the order the screens show it.
var ProposalKinds = []string{ProposeCheckLimit, ProposeSharedResource, ProposeOwner}

// ProposalKindNames say each kind for a person.
var ProposalKindNames = map[string]string{ProposeCheckLimit: "Aumentar o limite de tempo de uma verificação",
	ProposeCheckMeasurement: "Autorizar uma medição controlada",
	ProposeSharedResource:   "Declarar um recurso compartilhado", ProposeOwner: "Definir o responsável pelo produto"}

// States of a proposal.
const (
	ProposalPending   = "pending"
	ProposalApplied   = "applied"
	ProposalDismissed = "dismissed"
)

// Who proposed (RegistryProposal.Origin).
const (
	ProposedByRule  = "rule"
	ProposedByModel = "model"
	ProposedByAgent = "agent"
)

// MaxCheckTimeout is the largest time limit of a check the installation accepts, in seconds.
const MaxCheckTimeout = 7200

// MaxProposalLimitFactor bounds a proposal of a time limit: at most this many times the current one.
const MaxProposalLimitFactor = 4

// RegistryProposalInput is a proposal as the coordinator writes it (the tool propor_ajuste_cadastro of
// the model, or the field registry_proposal of the answer of an agent).
type RegistryProposalInput struct {
	Kind     string `json:"kind"`
	Check    string `json:"check"`
	Seconds  int    `json:"seconds"`
	Resource string `json:"resource"`
	Capacity int    `json:"capacity"`
	Evidence string `json:"evidence"`
}

// RecordedDuration is one duration of a check the controller has on record: of a run of a stage of a
// demand of the product, or of a run of a proof at the target commit (Target).
type RecordedDuration struct {
	DemandID         string `json:"demand_id,omitempty"`
	RunID            string `json:"run_id,omitempty"`
	At               string `json:"at,omitempty"`
	Seconds          int    `json:"seconds"`
	DurationComplete bool   `json:"duration_complete"`
	IncompleteReason string `json:"incomplete_reason,omitempty"`
	// TimedOut: the check ran out of its limit, so the duration is at least this (the check was cut).
	TimedOut bool `json:"timed_out,omitempty"`
	// Target: a run of a proof at the target commit, without the demand.
	Target bool `json:"target,omitempty"`
}

// RegistryProposal is one proposal of a change of the registration of a product.
type RegistryProposal struct {
	MeasurementJobID string `json:"measurement_job_id,omitempty"`
	ID               string `json:"id"`
	ProductID        string `json:"product_id"`
	Kind             string `json:"kind"`
	// Target is what the proposal changes, normalized: the check (lower case), the resource
	// (ResourceKey) or "owner". One pending proposal per product, kind and target.
	Target string `json:"target"`
	// check_time_limit: the check as the registration names it, its limit now and the one proposed.
	Check   string `json:"check,omitempty"`
	Current int    `json:"current,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
	// shared_resource: the resource and how many stages may use it at once; Existing is its capacity
	// today when the product already declares it.
	Resource string `json:"resource,omitempty"`
	Capacity int    `json:"capacity,omitempty"`
	Existing int    `json:"existing,omitempty"`
	// Evidence is what the proposer wrote; Cited, the durations it cited (seconds), never trusted;
	// Recorded, the durations the controller has on record for the check.
	Evidence string             `json:"evidence,omitempty"`
	Cited    []int              `json:"cited,omitempty"`
	Recorded []RecordedDuration `json:"recorded,omitempty"`
	// Origin: rule, model or agent. CoordinationID and DemandID name the analysis that proposed it (empty
	// for the rule); RecurringID the recurring cause it answers, when there is one.
	Origin         string `json:"origin"`
	CoordinationID string `json:"coordination_id,omitempty"`
	DemandID       string `json:"demand_id,omitempty"`
	RecurringID    string `json:"recurring_id,omitempty"`
	Status         string `json:"status"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
	// The end: applied by a person (who, when, what changed) or dismissed with a reason.
	AppliedBy   string `json:"applied_by,omitempty"`
	AppliedByID string `json:"applied_by_id,omitempty"`
	AppliedAt   string `json:"applied_at,omitempty"`
	Change      string `json:"change,omitempty"`
	DismissedBy string `json:"dismissed_by,omitempty"`
	DismissedAt string `json:"dismissed_at,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// CurrentLimit is the time limit of a check as the registration keeps it (600 s when unset).
func CurrentLimit(c Check) int {
	if c.TimeoutSeconds <= 0 {
		return 600
	}
	return c.TimeoutSeconds
}

// FindCheck is the check of p named name (case and spaces aside).
func FindCheck(p Product, name string) (Check, bool) {
	key := strings.ToLower(strings.Join(strings.Fields(name), " "))
	for _, c := range p.Checks {
		if strings.ToLower(strings.Join(strings.Fields(c.Name), " ")) == key {
			return c, true
		}
	}
	return Check{}, false
}

var (
	ErrProposalKind = errors.New("proposta de cadastro: o tipo deve ser " + strings.Join(ProposalKinds, ", "))
	// ErrProposalOwner: the product already has an owner.
	ErrProposalOwner = errors.New("proposta de cadastro: o produto já tem responsável")
)

// citedSeconds are the durations a text cites in seconds ("1637 s", "1740s", "1.740 segundos").
var citedSeconds = regexp.MustCompile(`(\d{1,3}(?:\.\d{3})+|\d+)\s*(?:s|seg|segundos?)\b`)

// CitedSeconds are the durations in seconds a text cites, in order, at most 20.
func CitedSeconds(text string) []int {
	out := []int{}
	for _, m := range citedSeconds.FindAllStringSubmatch(text, -1) {
		if n, err := strconv.Atoi(strings.ReplaceAll(m[1], ".", "")); err == nil && n > 0 && len(out) < 20 {
			out = append(out, n)
		}
	}
	return out
}

// ValidateProposal checks a proposal against the registration of p now and makes the document of it
// (the fields of who and when are the caller's). The rules: check_time_limit names a check of p, raises
// its limit, at most MaxProposalLimitFactor times the current one and MaxCheckTimeout; shared_resource
// names a resource (MaxResourceName characters) with a capacity from 1 to MaxResourceUse, new in p (within
// MaxSharedResources) or with another capacity; product_owner asks for an owner p does not have.
func ValidateProposal(in RegistryProposalInput, p Product) (RegistryProposal, error) {
	out := RegistryProposal{ProductID: p.ID, Kind: strings.TrimSpace(in.Kind), Evidence: clipRunes(strings.TrimSpace(in.Evidence), 1000)}
	switch out.Kind {
	case ProposeCheckMeasurement:
		c, ok := FindCheck(p, in.Check)
		if !ok {
			return out, errors.New("verificação de medição não encontrada")
		}
		out.Check, out.Current, out.Target = c.Name, CurrentLimit(c), strings.ToLower(c.Name)
	case ProposeCheckLimit:
		c, ok := FindCheck(p, in.Check)
		if !ok {
			return out, fmt.Errorf("proposta de cadastro: o produto não tem a verificação %q", strings.TrimSpace(in.Check))
		}
		cur := CurrentLimit(c)
		switch {
		case in.Seconds <= cur:
			return out, fmt.Errorf("proposta de cadastro: o limite proposto (%d s) não aumenta o atual da verificação %s (%d s)", in.Seconds, c.Name, cur)
		case in.Seconds > MaxProposalLimitFactor*cur:
			return out, fmt.Errorf("proposta de cadastro: o limite proposto (%d s) passa de %d vezes o atual da verificação %s (%d s)", in.Seconds, MaxProposalLimitFactor, c.Name, cur)
		case in.Seconds > MaxCheckTimeout:
			return out, fmt.Errorf("proposta de cadastro: o limite proposto (%d s) passa do máximo da instalação (%d s)", in.Seconds, MaxCheckTimeout)
		}
		out.Check, out.Current, out.Seconds, out.Target = c.Name, cur, in.Seconds, strings.ToLower(c.Name)
		out.Cited = CitedSeconds(out.Evidence)
	case ProposeSharedResource:
		name := strings.Join(strings.Fields(in.Resource), " ")
		switch {
		case name == "":
			return out, errors.New("proposta de cadastro: diga o nome do recurso compartilhado")
		case utf8.RuneCountInString(name) > MaxResourceName:
			return out, fmt.Errorf("proposta de cadastro: o nome do recurso aceita até %d caracteres", MaxResourceName)
		case in.Capacity < 1 || in.Capacity > MaxResourceUse:
			return out, fmt.Errorf("proposta de cadastro: a capacidade do recurso vai de 1 a %d etapas ao mesmo tempo", MaxResourceUse)
		}
		out.Resource, out.Capacity, out.Target = name, in.Capacity, ResourceKey(name)
		for _, r := range p.SharedResources {
			if ResourceKey(r.Name) == out.Target {
				if r.Capacity == in.Capacity {
					return out, fmt.Errorf("proposta de cadastro: o recurso %s já está declarado com capacidade %d", r.Name, r.Capacity)
				}
				out.Resource, out.Existing = r.Name, r.Capacity
			}
		}
		if out.Existing == 0 && len(p.SharedResources) >= MaxSharedResources {
			return out, fmt.Errorf("proposta de cadastro: o produto já tem %d recursos compartilhados, o máximo", MaxSharedResources)
		}
	case ProposeOwner:
		if strings.TrimSpace(p.Owner) != "" {
			return out, ErrProposalOwner
		}
		out.Target = "owner"
	default:
		return out, ErrProposalKind
	}
	return out, nil
}

// ApplyProposal changes the registration p as the proposal says (owner: the user chosen by the person
// who applies a product_owner proposal) and says what changed, in words. The caller validates p after
// it with the rules of the form of the product.
func ApplyProposal(p *Product, r RegistryProposal, owner string) (string, error) {
	switch r.Kind {
	case ProposeCheckLimit:
		for i, c := range p.Checks {
			if strings.EqualFold(strings.TrimSpace(c.Name), strings.TrimSpace(r.Check)) {
				cur := CurrentLimit(c)
				if r.Seconds <= cur {
					return "", fmt.Errorf("o limite da verificação %s já é %d s, não menor que o proposto (%d s)", c.Name, cur, r.Seconds)
				}
				p.Checks[i].TimeoutSeconds = r.Seconds
				return fmt.Sprintf("o limite da verificação %s subiu de %d para %d s", c.Name, cur, r.Seconds), nil
			}
		}
		return "", fmt.Errorf("o produto não tem mais a verificação %s", r.Check)
	case ProposeSharedResource:
		for i, s := range p.SharedResources {
			if ResourceKey(s.Name) == r.Target {
				before := s.Capacity
				if before == r.Capacity {
					return "", fmt.Errorf("o recurso %s já tem capacidade %d", s.Name, r.Capacity)
				}
				p.SharedResources[i].Capacity = r.Capacity
				return fmt.Sprintf("a capacidade do recurso compartilhado %s mudou de %d para %d etapa(s) ao mesmo tempo", s.Name, before, r.Capacity), nil
			}
		}
		p.SharedResources = append(p.SharedResources, SharedResource{Name: r.Resource, Capacity: r.Capacity})
		return fmt.Sprintf("o recurso compartilhado %s foi declarado, com até %d etapa(s) ao mesmo tempo", r.Resource, r.Capacity), nil
	case ProposeOwner:
		if strings.TrimSpace(owner) == "" {
			return "", errors.New("escolha quem será o responsável pelo produto")
		}
		if p.Owner != "" {
			return "", ErrProposalOwner
		}
		p.Owner = strings.TrimSpace(owner)
		return "o produto passou a ter responsável", nil
	}
	return "", ErrProposalKind
}

// ProposalText is the proposal in one sentence, for a person and for the input of a coordination.
func ProposalText(r RegistryProposal) string {
	switch r.Kind {
	case ProposeCheckMeasurement:
		return fmt.Sprintf("medir uma vez a verificação %s no baseline, com teto escolhido e autorizado por uma pessoa; o limite atual de %d s não revela sua duração completa", r.Check, r.Current)
	case ProposeCheckLimit:
		return fmt.Sprintf("aumentar o limite de tempo da verificação %s de %d para %d s", r.Check, r.Current, r.Seconds)
	case ProposeSharedResource:
		if r.Existing > 0 {
			return fmt.Sprintf("mudar a capacidade do recurso compartilhado %s de %d para %d etapa(s) ao mesmo tempo", r.Resource, r.Existing, r.Capacity)
		}
		return fmt.Sprintf("declarar o recurso compartilhado %s, com até %d etapa(s) ao mesmo tempo", r.Resource, r.Capacity)
	case ProposeOwner:
		return "definir o responsável pelo produto, que hoje não tem"
	}
	return r.Kind
}

// RecordedText is the durations on record of a check in one line ("1637 s, 1740 s no commit de
// destino, 1200 s (esgotou o limite)"), the longest first; empty without one.
func RecordedText(list []RecordedDuration) string {
	if len(list) == 0 {
		return ""
	}
	sorted := append([]RecordedDuration{}, list...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Seconds > sorted[j].Seconds })
	parts := []string{}
	for i, d := range sorted {
		if i == 10 {
			parts = append(parts, fmt.Sprintf("e mais %d", len(sorted)-10))
			break
		}
		s := fmt.Sprintf("%d s", d.Seconds)
		if d.Target {
			s += " no commit de destino"
		}
		if d.TimedOut {
			s += " (esgotou o limite)"
		} else if !d.DurationComplete {
			s += " (medição incompleta)"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, ", ")
}

// RuleCheckLimit is the limit the controller proposes by rule for a check whose limit is current, from
// the durations on record: at least RecurringMinDemands of them reach the limit (a run cut by it counts:
// the check needed at least that), one of them at the target commit when a proof exists (proof); the new
// limit is the smallest whole minute that fits the longest duration plus 20%, within the bounds of a
// proposal. False when the record does not justify one.
func RuleCheckLimit(current int, recorded []RecordedDuration, proof bool) (int, bool) {
	if current <= 0 {
		current = 600
	}
	over, target, longest, cutFloor := 0, false, 0, 0
	for _, d := range recorded {
		if d.Seconds < current {
			continue
		}
		over++
		target = target || d.Target
		if d.DurationComplete && !d.TimedOut {
			longest = max(longest, d.Seconds)
		}
		if !d.DurationComplete || d.TimedOut {
			cutFloor = max(cutFloor, d.Seconds)
		}
	}
	if over < RecurringMinDemands || (proof && !target) || longest == 0 {
		return 0, false
	}
	value := ((longest*12+9)/10 + 59) / 60 * 60
	value = min(value, MaxProposalLimitFactor*current, MaxCheckTimeout)
	if value <= current || value <= cutFloor || value < longest {
		return 0, false
	}
	return value, true
}
