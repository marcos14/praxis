package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// The two exits of a stop that no action of its situation solves (docs/COORDENADOR-ATIVO.md 3.6 and
// 3.7). Asking a person: one objective question, recorded on the question of the stop, which goes
// first wherever the stop is shown and starts its ladder again; the answer reopens the analysis of
// the stop. Giving up: the demand ends without conclusion (GivenUp), with a report built from the
// facts of the ledger of its causes, its branch published when it has commits of its own, a mark on
// every screen and, when the write back of the product is on, on its card. A person may give up at any
// stop; the coordinator only under an authorization and only when GiveUpConditions hold, checked by the
// controller right before it acts. A person reopens a demand given up (ActReopen), with a guidance.

// GivenUp is the status of a demand given up: no stage takes it, and it shows as ended.
const GivenUp = "given_up"

// The words of a demand given up: the name of its status, the mark of the screens and the tag of its
// card (a tag of Azure DevOps takes no ";").
const (
	GivenUpName = "Encerrada sem conclusão"
	GivenUpMark = "Praxis não concluiu"
	GivenUpTag  = "Praxis: não concluiu"
	// NoticeGivenUp is the notice of a demand given up.
	NoticeGivenUp = GivenUp
)

// GiveUpRepeats is how many stops of a demand by the same cause, this one included, giving up asks;
// GiveUpTries, how many different attempts after which the cause came back.
const (
	GiveUpRepeats = 3
	GiveUpTries   = 2
)

// MaxAskText bounds the question of ask_person: one objective question, answerable in a sentence.
const MaxAskText = 500

// GiveUpReport is the report of a give-up, kept on the demand (the latest one) and written in its
// event, its notice and its card. Every field comes from the facts: the cause and its attempts from the
// ledger, the branch from the push.
type GiveUpReport struct {
	By        string    `json:"by"`
	ByKind    string    `json:"by_kind,omitempty"` // human or coordinator
	At        string    `json:"at"`
	Reason    string    `json:"reason"`
	Situation Situation `json:"situation,omitempty"`
	// Cause is the print of the cause in words; Stops, how many stops of the demand it caused.
	Cause    string    `json:"cause,omitempty"`
	Stops    int       `json:"stops,omitempty"`
	Attempts []Attempt `json:"attempts,omitempty"`
	// Where the demand stopped: the status of the stop, the stage, the cycle and the event of the stop.
	Status      string `json:"status"`
	Stage       Stage  `json:"stage"`
	Iteration   int    `json:"iteration"`
	StopEventID int64  `json:"stop_event_id,omitempty"`
	// Branch and Commit: the branch published without a PR/MR (empty: nothing to publish).
	// BranchError says why it was not published; the give-up holds all the same.
	Branch      string `json:"branch,omitempty"`
	Commit      string `json:"commit,omitempty"`
	BranchError string `json:"branch_error,omitempty"`
	// Refusal makes the give-up a refusal of the analysis (decision 117; refusal.go): the request is
	// out of the reach of the platform. nil in any other give-up.
	Refusal *Refusal `json:"refusal,omitempty"`
	// Reopened is the reopening of this give-up by a person (nil while it holds).
	Reopened *Reopening `json:"reopened,omitempty"`
}

// Reopening is who reopened a demand given up, when and with which guidance.
type Reopening struct {
	By   string `json:"by"`
	At   string `json:"at"`
	Text string `json:"text"`
}

// GiveUpCheck says whether the coordinator may recommend giving up the stop, and why in words
// ("desistir é possível: …" or "desistir ainda não é possível: …"), computed by GiveUpConditions.
type GiveUpCheck struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason"`
}

// notTries are the actions that change nothing of the course of the demand: they never count as an
// attempt to solve its cause.
var notTries = []string{ActAskPerson, ActProvePreexisting, ActPause, ActPrioritize, ActDeprioritize, ActGiveUp}

// strategyKey tells strategies apart: another action, or the same one with other parameters, another
// named strategy (a guidance with a Name: its text does not matter) or another text. A text recorded
// before TextHash counts as one text.
func strategyKey(s Strategy) string {
	text := s.TextHash
	if text == "" && s.Guided {
		text = "guided"
	}
	if s.Name != "" && s.Name != StrategyOther {
		text = "strategy:" + s.Name
	}
	if s.Harness != "" {
		text += "|" + s.Harness + "|" + s.Model
	}
	return fmt.Sprintf("%s|%d|%s|%s", s.Action, s.N, strings.Join(s.Choices, ","), text)
}

// GiveUpConditions are the conditions of giving up the stop of d (inLedger: the stop is in the ledger
// of the demand, with its cause stop and the attempts for the same cause up to it): no unverifiable
// criterion waiting for a decision (decide_unverifiable is the exit then), the cause stopped the
// demand at least the attempts per cause of the product (AttemptsOf; GiveUpRepeats by default), and
// at least GiveUpTries different attempts were made for it, the cause coming back after each one.
// Resuming twice is one strategy.
func GiveUpConditions(d Demand, stop LedgerStop, attempts []Attempt, inLedger bool) GiveUpCheck {
	return GiveUpConditionsN(d, stop, attempts, inLedger, GiveUpRepeats)
}

// GiveUpConditionsN are GiveUpConditions with n stops by the same cause (the attempts per cause of
// the current registration of the product).
func GiveUpConditionsN(d Demand, stop LedgerStop, attempts []Attempt, inLedger bool, n int) GiveUpCheck {
	if n < MinAttempts {
		n = GiveUpRepeats
	}
	no := func(format string, args ...any) GiveUpCheck {
		return GiveUpCheck{Reason: "desistir ainda não é possível: " + fmt.Sprintf(format, args...)}
	}
	if d.Status == UnverifiablePending || UnverifiableUndecided(d) {
		return no("há critério não verificável esperando decisão; a saída é decidir os critérios (decide_unverifiable)")
	}
	if !inLedger {
		return no("esta parada não tem causa registrada no registro de tentativas da demanda")
	}
	if stop.Occurrence < n {
		return no("esta é a %dª parada pela mesma causa nesta demanda, e desistir pede pelo menos %d", max(stop.Occurrence, 1), n)
	}
	seen := map[string]bool{}
	names := []string{}
	for _, a := range attempts {
		if !a.Returned || Contains(notTries, a.Strategy.Action) {
			continue
		}
		if k := strategyKey(a.Strategy); !seen[k] {
			seen[k] = true
			if name := strings.ToLower(StrategyText(a.Strategy)); !Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	if len(seen) < GiveUpTries {
		return no("só %d %s para esta causa, com a causa voltando depois; desistir pede pelo menos %d tentativas diferentes (retomar duas vezes conta como uma)",
			len(seen), plural(len(seen), "tentativa diferente foi feita", "tentativas diferentes foram feitas"), GiveUpTries)
	}
	return GiveUpCheck{Allowed: true, Reason: fmt.Sprintf("desistir é possível: a mesma causa parou a demanda %d vezes e voltou depois de %d tentativas diferentes (%s)", stop.Occurrence, len(seen), strings.Join(names, "; "))}
}

// TextHash is a short hash of a text, trimmed, with its spaces collapsed and in lower case: two texts
// with the same words have the same hash. Empty for an empty text.
func TextHash(text string) string {
	text = strings.ToLower(strings.Join(strings.Fields(text), " "))
	if text == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:6])
}

// CleanGiveUpText cleans the reason of a give-up: required, with what a person must do next.
func CleanGiveUpText(text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", errors.New("escreva o motivo do encerramento e o que uma pessoa precisa fazer para a demanda seguir")
	}
	return CleanDecisionText(text, false)
}

// CleanReopenText cleans the guidance of a reopening: required, it goes to the stage.
func CleanReopenText(text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", errors.New("escreva a orientação para reabrir: o que a etapa deve fazer diferente desta vez")
	}
	return CleanDecisionText(text, false)
}

// CleanAskText cleans the question of ask_person: required, one line, at most MaxAskText characters.
func CleanAskText(text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	switch {
	case text == "":
		return "", errors.New("escreva a pergunta: uma pergunta objetiva, que se responda numa frase")
	case utf8.RuneCountInString(text) > MaxAskText:
		return "", fmt.Errorf("a pergunta tem mais de %d caracteres: faça uma pergunta objetiva, que se responda numa frase", MaxAskText)
	}
	return text, nil
}

// GiveUpText is the report of a give-up in plain text, for the event, the card and the notice: the
// title, the cause in words, how many stops it caused, each attempt, the reason, the branch and what
// a person must do.
func GiveUpText(title string, r GiveUpReport) string {
	if r.Refusal != nil {
		return RefusalText(title, r)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s.\n", GivenUpName, strings.TrimSuffix(strings.Join(strings.Fields(title), " "), "."))
	if r.Cause != "" {
		fmt.Fprintf(&b, "Causa: %s (%d %s por esta causa).\n", strings.TrimSuffix(r.Cause, "."), r.Stops, plural(r.Stops, "parada", "paradas"))
	} else if name := SituationNames[r.Situation]; name != "" {
		fmt.Fprintf(&b, "Parada: %s.\n", name)
	}
	if len(r.Attempts) > 0 {
		b.WriteString("Tentativas para esta causa:\n")
		for _, a := range r.Attempts {
			line := AttemptText(a)
			if !a.Returned {
				line += " · a causa não voltou depois dela"
			}
			b.WriteString("- " + line + ".\n")
		}
	} else if r.Cause != "" {
		b.WriteString("Nenhuma tentativa registrada para esta causa.\n")
	}
	fmt.Fprintf(&b, "Motivo: %s\n", r.Reason)
	switch {
	case r.Branch != "" && r.BranchError == "":
		fmt.Fprintf(&b, "Branch %s publicada no commit %s, sem PR/MR, para o trabalho continuar fora da plataforma.\n", r.Branch, shortSHA(r.Commit))
	case r.BranchError != "":
		fmt.Fprintf(&b, "A branch %s não foi publicada: %s. O trabalho da demanda segue guardado no Praxis.\n", r.Branch, strings.TrimSuffix(r.BranchError, "."))
	default:
		b.WriteString("Nenhuma alteração da demanda para publicar.\n")
	}
	b.WriteString("O que fazer: resolver o que o motivo acima diz e reabrir a demanda com uma orientação (Reabrir com orientação), ou continuar o trabalho fora da plataforma.\n")
	who := r.By
	if t, err := time.Parse(time.RFC3339Nano, r.At); err == nil {
		who += " em " + MomentText(t)
	}
	fmt.Fprintf(&b, "Encerrada por %s.", who)
	return b.String()
}

// ReopenText is the comment of a reopening on the card of a demand given up: the tag (the one of
// its end, GiveUpReport.Tag) stays, as a record that the Praxis did not conclude it once.
func ReopenText(name string, r Reopening, tag string) string {
	return fmt.Sprintf("%s foi reaberta por %s, com a orientação: %s\nA tag “%s” fica no card como registro do encerramento anterior.", name, r.By, r.Text, tag)
}
