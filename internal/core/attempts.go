package core

import (
	"fmt"
	"strings"
	"time"
)

// Ledger of the causes of the stops of a demand and of what was tried for each one
// (docs/COORDENADOR-ATIVO.md 3.3; engine/attempts.go). Every stop the coordinator is called for
// records its print (PrintStop); every action applied to a stopped demand records an attempt
// against the stop it answers. When a later stop of the demand has the same print, the attempts for
// it are marked: the cause came back after them. The repetition of a cause is counted over the whole
// demand, on any commit (Occurrence).

// LedgerKind is the kind of the documents of the ledgers: one per demand, with the id of the demand.
const LedgerKind = "cause_ledger"

// CauseLedger is the ledger of one demand. Rebuilt is when the stops before the ledger existed were
// rebuilt from the events of the demand (empty for a demand whose stops were all recorded live).
type CauseLedger struct {
	DemandID  string       `json:"demand_id"`
	Stops     []LedgerStop `json:"stops"`
	Attempts  []Attempt    `json:"attempts"`
	Rebuilt   string       `json:"rebuilt,omitempty"`
	UpdatedAt string       `json:"updated_at,omitempty"`
}

// LedgerStop is one stop of the demand with the print of its cause. Occurrence is how many stops of
// the demand up to this one, this one included, share its print. Rebuilt marks a stop recorded from
// the events, after the fact.
type LedgerStop struct {
	ComponentVersion    string           `json:"component_version,omitempty"`
	Components          []CauseComponent `json:"components,omitempty"`
	ComponentsTotal     int              `json:"components_total,omitempty"`
	ComponentsTruncated bool             `json:"components_truncated,omitempty"`
	EventID             int64            `json:"event_id"`
	Kind                string           `json:"kind"`
	At                  string           `json:"at"`
	Print               StopPrint        `json:"print"`
	Occurrence          int              `json:"occurrence"`
	CandidateSHA        string           `json:"candidate_sha,omitempty"`
	Iteration           int              `json:"iteration,omitempty"`
	Rebuilt             bool             `json:"rebuilt,omitempty"`
	// Cause is what the stop is for (decision 95, StopCause); empty in the stops before it.
	Cause string `json:"cause,omitempty"`
}

// Strategy is what defines an attempt for its comparison with the ones before it: the action and its
// relevant parameters. Name is the strategy of a guidance (Strategies; empty in an attempt recorded
// before it, or a person's guidance without one); Harness and Model, the rung a change of route moved
// the stage to (ActNextRoute).
type Strategy struct {
	Action string `json:"action"`
	Guided bool   `json:"guided,omitempty"` // a guidance text went with it
	// TextHash tells two texts apart (TextHash) without keeping the text: two guidances with other
	// words are two strategies. Empty in an attempt recorded before it, or without a text.
	TextHash string   `json:"text_hash,omitempty"`
	N        int      `json:"n,omitempty"`
	Choices  []string `json:"choices,omitempty"`
	Name     string   `json:"name,omitempty"`
	Harness  string   `json:"harness,omitempty"`
	Model    string   `json:"model,omitempty"`
	// Limits is, for apply_limits, the time limits of the registration it gave the demand (LimitsKey):
	// applying the limits again after the registration changed them is another path for the ladder.
	Limits string `json:"limits,omitempty"`
}

// Attempt is one action applied to a stop of the demand. By is the author as the events write it
// ("Ana, pelo chat", "Coordenador, com autorização de Ana"); Actor and Via apart; Policy is the
// authorization the coordinator acted under. Returned: a later stop of the demand had the same print
// (ReturnedEventID, ReturnedAt).
type Attempt struct {
	ID              string   `json:"id"`
	StopEventID     int64    `json:"stop_event_id"`
	Print           string   `json:"print"`
	Strategy        Strategy `json:"strategy"`
	By              string   `json:"by,omitempty"`
	Actor           string   `json:"actor,omitempty"`
	ActorKind       string   `json:"actor_kind,omitempty"`
	Via             string   `json:"via,omitempty"`
	Policy          string   `json:"policy,omitempty"`
	At              string   `json:"at"`
	Returned        bool     `json:"returned,omitempty"`
	ReturnedEventID int64    `json:"returned_event_id,omitempty"`
	ReturnedAt      string   `json:"returned_at,omitempty"`
	Rebuilt         bool     `json:"rebuilt,omitempty"`
}

// StopOf is the stop of event id in the ledger.
func (l CauseLedger) StopOf(id int64) (LedgerStop, bool) {
	for _, s := range l.Stops {
		if s.EventID == id {
			return s, true
		}
	}
	return LedgerStop{}, false
}

// AttemptsFor are the attempts for the print hash on stops up to the event until (0: any), the
// oldest first.
func (l CauseLedger) AttemptsFor(hash string, until int64) []Attempt {
	out := []Attempt{}
	for _, a := range l.Attempts {
		if a.Print == hash && (until == 0 || a.StopEventID <= until) {
			out = append(out, a)
		}
	}
	return out
}

// Recount sets the occurrence of every stop, in the order of the events.
func (l *CauseLedger) Recount() {
	seen := map[string]int{}
	for i := range l.Stops {
		seen[l.Stops[i].Print.Hash]++
		l.Stops[i].Occurrence = seen[l.Stops[i].Print.Hash]
	}
}

// MarkReturned marks the attempts for the print of stop s on earlier stops as returned at s.
func (l *CauseLedger) MarkReturned(s LedgerStop) {
	for i := range l.Attempts {
		a := &l.Attempts[i]
		if a.Print == s.Print.Hash && a.StopEventID < s.EventID && !a.Returned {
			a.Returned, a.ReturnedEventID, a.ReturnedAt = true, s.EventID, s.At
		}
	}
}

// AttemptNames name the actions in the history of a cause.
var AttemptNames = map[string]string{
	ActResume: "Retomar como está", ActPause: "Pausar", ActApplyLimits: "Aplicar os limites do cadastro", ActMoreCycles: "Permitir mais ciclos",
	ActGuide: "Orientar e retomar", ActDecidePreexisting: "Decidir os problemas preexistentes", ActProvePreexisting: "Provar no commit de destino",
	ActRefreshSources: "Atualizar as fontes", ActIncludeSource: "Incluir uma fonte", ActCancel: "Cancelar a demanda", ActMove: "Mover o card",
	ActApproveProposal: "Aprovar a proposta", ActReturnProposal: "Devolver a proposta", ActAcceptRule: "Aceitar a mudança de regra",
	ActConvertRule: "Converter em melhoria", ActCreateLink: "Criar a demanda ligada", ActSkipLink: "Seguir sem a demanda ligada",
	ActDecideUnverifiable: "Decidir os critérios não verificáveis", ActAskPerson: "Perguntar a uma pessoa", ActGiveUp: "Encerrar sem conclusão",
	ActReopen: "Reabrir com orientação", ActNextRoute: "Trocar a rota",
}

// StrategyText is the strategy of an attempt in words: the action and what went with it.
func StrategyText(s Strategy) string {
	text := AttemptNames[s.Action]
	if text == "" {
		text = s.Action
	}
	if s.Action == ActMoreCycles && s.N > 0 {
		text += fmt.Sprintf(" (mais %d)", s.N)
	}
	if s.Action == ActDecidePreexisting && len(s.Choices) > 0 {
		ignore := 0
		for _, c := range s.Choices {
			if c == PreexistingIgnore {
				ignore++
			}
		}
		text += fmt.Sprintf(" (%d ignorado(s), %d a resolver)", ignore, len(s.Choices)-ignore)
	}
	if s.Action == ActDecideUnverifiable && len(s.Choices) > 0 {
		accept := 0
		for _, c := range s.Choices {
			if c == UnverifiableAccept {
				accept++
			}
		}
		text += fmt.Sprintf(" (%d aceito(s), %d com insistência)", accept, len(s.Choices)-accept)
	}
	if s.Action == ActNextRoute && s.Harness != "" {
		text += " para " + RungText(RouteRung{Harness: s.Harness, Model: s.Model})
	}
	if name := StrategyNames[s.Name]; name != "" && (s.Action == ActGuide || s.Action == ActMoreCycles || s.Action == ActNextRoute || s.Action == ActReopen) {
		text += ": " + name
	} else if s.Guided && !Contains([]string{ActGuide, ActReopen, ActAskPerson, ActGiveUp}, s.Action) {
		text += ", com orientação"
	}
	return text
}

// MomentText is a moment of a list that spans days, in the zone of the installation: day/month and
// time ("12/12 17:54").
func MomentText(t time.Time) string { return InZone(t).Format("02/01 15:04") }

// AttemptText is one attempt in one line: when (day/month and time), what, who and whether the cause
// came back after it.
func AttemptText(a Attempt) string {
	parts := []string{}
	if t, err := time.Parse(time.RFC3339Nano, a.At); err == nil {
		parts = append(parts, MomentText(t))
	}
	parts = append(parts, StrategyText(a.Strategy))
	switch {
	case a.By != "":
		parts = append(parts, a.By)
	case a.Rebuilt:
		parts = append(parts, "autor não registrado")
	}
	if a.Returned {
		parts = append(parts, "a causa voltou depois")
	}
	return strings.Join(parts, " · ")
}

// RepeatText says which occurrence of its cause a stop is, in the demand.
func RepeatText(n int) string {
	if n <= 1 {
		return "Primeira parada por esta causa nesta demanda"
	}
	return fmt.Sprintf("%dª parada pela mesma causa nesta demanda", n)
}
