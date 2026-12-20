package core

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// The evidence book of a demand (decision 94). What a stage proved for an acceptance criterion, on
// a commit, stays proved while the code it ran on does not change: the next stages cite the proof
// instead of producing it again. The controller keeps the book (its own record, per demand), writes
// it only from accepted reports, and makes a proof fall when the diff since its commit touches the
// code of the product (engine/book.go). Testing and review approve only with each criterion covered:
// by a valid proof of the book they may cite, by an official check that passed on the commit
// (decision 93), or by what they ran in the entry.

// EvidenceBookOn reads the switch: on unless the settings say "off".
func (s Settings) EvidenceBookOn() bool { return s.EvidenceBook != "off" }

// EvidenceBookApply says whether the book governs the demand: every demand but a test of a card.
func EvidenceBookApply(d Demand) bool { return d.Kind != Test }

// What proves a criterion in an item of evidence: a test of the repository run in the entry, a run
// (a command of tests or a file of the output), a proof of the book, an official check of the commit.
const (
	EvidenceTest  = "test"
	EvidenceRun   = "run"
	EvidenceProof = "proof"
	EvidenceGate  = "gate"
)

// States of a proof of the book and why one fell.
const (
	BookValid     = "valid"
	BookFallen    = "fallen"
	BookContested = "contested"

	FellProduction  = "production"
	FellTestChanged = "test_changed"
	FellTarget      = "target"
	FellEnvironment = "environment"
	FellCriterion   = "criterion"
	FellCommit      = "commit"
)

// FellNames say why a proof fell, for the prompt, the panel and the PR.
var FellNames = map[string]string{
	FellProduction:  "o código do produto mudou desde a prova",
	FellTestChanged: "o arquivo do teste mudou desde a prova",
	FellTarget:      "a demanda foi integrada a outro commit da branch de destino",
	FellEnvironment: "o ambiente de teste mudou",
	FellCriterion:   "o texto do critério mudou",
	FellCommit:      "o commit da prova não está mais no repositório",
}

// Bounds of the book: entries per demand (past it the oldest fallen go first), bytes of the record,
// the uses kept per proof and the files kept of a fall.
const (
	MaxBookEntries = 300
	MaxBookBytes   = 1 << 20
	maxBookUses    = 20
	maxFellFiles   = 20
)

// EvidenceBook is the record of the proofs of a demand. Next numbers the proofs (E1, E2...); Dropped
// counts the ones taken out by the bounds.
type EvidenceBook struct {
	DemandID string      `json:"demand_id"`
	Next     int         `json:"next"`
	Entries  []BookEntry `json:"entries"`
	Dropped  int         `json:"dropped,omitempty"`
}

// BookEntry is one proof of one criterion. Kind is EvidenceTest or EvidenceRun; Ref the command or the file
// of the output; TestFile the test of the repository of a test; Result what the stage said it showed
// (masked). Commit is the commit the proof ran on, Target the commit of the target branch the demand
// was on, Env the print of the test environment. Stage and RunID produced it. A proof stays valid until
// the controller finds that what it ran on changed (fallen, with the reason and the files) or a
// finding with a ground contests its criterion (contested, with the finding).
type BookEntry struct {
	ID           string    `json:"id"`
	CriterionID  string    `json:"criterion_id"`
	Criterion    string    `json:"criterion"`
	Kind         string    `json:"kind"`
	Ref          string    `json:"ref"`
	TestFile     string    `json:"test_file,omitempty"`
	Artifacts    []string  `json:"artifacts,omitempty"`
	Result       string    `json:"result,omitempty"`
	Commit       string    `json:"commit"`
	Target       string    `json:"target,omitempty"`
	Env          string    `json:"env,omitempty"`
	Stage        Stage     `json:"stage"`
	RunID        string    `json:"run_id"`
	Iteration    int       `json:"iteration"`
	At           string    `json:"at"`
	State        string    `json:"state"`
	FallenAt     string    `json:"fallen_at,omitempty"`
	FallenReason string    `json:"fallen_reason,omitempty"`
	FallenFiles  []string  `json:"fallen_files,omitempty"`
	FindingID    string    `json:"finding_id,omitempty"`
	Uses         []BookUse `json:"uses,omitempty"`
}

// BookUse is an entry of a stage that relied on a proof instead of producing it again.
type BookUse struct {
	RunID string `json:"run_id"`
	Stage Stage  `json:"stage"`
	At    string `json:"at"`
}

// BookState is the book as the engine refreshed it for the commit of a stage, with the official
// checks that passed on that commit (citable as gate). The prompt, the file of the input, the
// judgment of the report and the PR read it.
type BookState struct {
	Entries []BookEntry `json:"entries"`
	Gates   []string    `json:"gates,omitempty"`
	// Confirmed are the defects confirmed on a commit whose code of the product did not change since:
	// their confirmation holds (ConsolidateFindingsKeep).
	Confirmed []string `json:"confirmed,omitempty"`
	// Env is the print of the test environment of the stage, which the proofs it records carry.
	Env string `json:"-"`
	// Fell are the proofs that fell when the engine refreshed the book for this stage, by reason.
	Fell map[string]int `json:"-"`
}

// BookCriterion is the text of a criterion as a proof keeps it.
func BookCriterion(text string) string { return clipLine(text, 300) }

// RunBook is what one entry did with the book: proofs it created, proofs of the book it cited,
// criteria it covered by an official check, proofs that fell when it started (by reason) and that
// its findings contested. Required says that the entry had to cover every criterion. Uncovered are,
// at the publication, the criteria without a valid proof nor a check of the commit.
type RunBook struct {
	Created   int            `json:"created"`
	Cited     int            `json:"cited"`
	Gates     int            `json:"gates"`
	Fell      int            `json:"fell"`
	FellBy    map[string]int `json:"fell_by,omitempty"`
	Contested int            `json:"contested,omitempty"`
	Required  bool           `json:"required,omitempty"`
	Uncovered []string       `json:"uncovered,omitempty"`
}

// Citable says whether a stage may rely on a proof of the book. Development proves; it cites nothing.
// Testing relies on its own proofs and on the automated tests of development, which it reads; a run of
// development never stands for the independent test. Review relies on what testing proved, on the
// automated tests of development and on its own proofs.
func Citable(stage Stage, e BookEntry) bool {
	if e.State != BookValid {
		return false
	}
	switch stage {
	case Testing:
		return e.Stage == Testing || (e.Stage == Development && e.Kind == EvidenceTest)
	case Review:
		return e.Stage == Testing || e.Stage == Review || (e.Stage == Development && e.Kind == EvidenceTest)
	}
	return false
}

// EntryOf is the proof of the book with that ID.
func (b *EvidenceBook) EntryOf(id string) *BookEntry {
	for i := range b.Entries {
		if strings.EqualFold(b.Entries[i].ID, strings.TrimSpace(id)) {
			return &b.Entries[i]
		}
	}
	return nil
}

// BookFacts are what the judgment asks outside the report: a file of the output of the entry, a file
// of the workspace it delivered, and whether the entry changed a file.
type BookFacts interface {
	OutputFile(name string) bool
	WorkspaceFile(path string) bool
	Changed(path string) bool
}

// BookJudgment is what the controller takes from a report: the proofs to record (without ID nor
// commit, which it gives), the proofs of the book cited and the criteria covered by a check.
type BookJudgment struct {
	New   []BookEntry
	Cited []string
	Gates map[string]string
	// Covered are the criteria an item of the report counted for (a reservation of decision 95 drops
	// when a later stage proves its criterion).
	Covered []string
}

// BookRefusal is an approval that does not cover every criterion: a refusal of form, corrected by
// the agent in its session (decision 84).
type BookRefusal struct{ Text string }

func (e *BookRefusal) Error() string { return e.Text }

// JudgeBook reads the items of evidence of a report of stage on d against the book as it stands for
// the commit of the stage. An item counts for its criterion only when the controller can check it;
// one it cannot check is left out, with the reason. With require, an approval that leaves a criterion
// without a counted item is refused, with the reasons and the way out.
func JudgeBook(d Demand, stage Stage, r Report, state BookState, facts BookFacts, require bool) (BookJudgment, error) {
	out := BookJudgment{Gates: map[string]string{}}
	items := AcceptanceItems(d)
	passed := map[string]bool{}
	for _, t := range r.Tests {
		if t.Status == "passed" && strings.TrimSpace(t.Command) != "" {
			passed[strings.TrimSpace(t.Command)] = true
		}
	}
	gates := map[string]bool{}
	for _, g := range state.Gates {
		gates[g] = true
	}
	book := EvidenceBook{Entries: state.Entries}
	covered := map[string]bool{}
	why := map[string][]string{}
	for _, e := range r.Evidence {
		basis, ref := strings.TrimSpace(e.Basis), strings.TrimSpace(e.Ref)
		if basis == "" {
			continue
		}
		it, ok := AcceptanceItemOf(items, e.CriterionID)
		if !ok {
			continue
		}
		fault := ""
		switch basis {
		case EvidenceTest, EvidenceRun:
			file := strings.TrimSpace(e.TestFile)
			switch {
			case basis == EvidenceTest && !passed[ref]:
				fault = fmt.Sprintf("basis=test com ref “%s”, que não é o command de um teste passed de tests", clipLine(ref, 120))
			case basis == EvidenceTest && (file == "" || !facts.WorkspaceFile(file) || (len(d.Product.TestPatterns) > 0 && !TestPath(d.Product.TestPatterns, file))):
				fault = fmt.Sprintf("basis=test com test_file “%s”, que não é um arquivo de teste do repositório entregue", clipLine(file, 120))
			case basis == EvidenceRun && !passed[ref] && !facts.OutputFile(ref):
				fault = fmt.Sprintf("basis=run com ref “%s”, que não é o command de um teste passed de tests nem um arquivo da pasta de saída", clipLine(ref, 120))
			}
			if fault == "" {
				entry := BookEntry{CriterionID: it.ID, Criterion: BookCriterion(it.Text), Kind: basis, Ref: clipLine(ref, 300), Result: clipLine(e.Result, 600), Stage: stage, State: BookValid}
				if basis == EvidenceTest {
					entry.TestFile = clipLine(file, 300)
				}
				if a := strings.TrimSpace(e.Artifact); a != "" && facts.OutputFile(a) {
					entry.Artifacts = []string{a}
				}
				if basis == EvidenceRun && facts.OutputFile(ref) && !Contains(entry.Artifacts, ref) {
					entry.Artifacts = append(entry.Artifacts, ref)
				}
				out.New = append(out.New, entry)
			}
		case EvidenceProof:
			p := book.EntryOf(ref)
			switch {
			case stage == Development:
				fault = "o desenvolvimento não cita provas: ele as produz"
			case p == nil:
				fault = fmt.Sprintf("basis=proof com ref “%s”, que não é uma prova do livro", clipLine(ref, 40))
			case !strings.EqualFold(p.CriterionID, it.ID):
				fault = fmt.Sprintf("a prova %s é do critério %s, não do %s", p.ID, p.CriterionID, it.ID)
			case p.State != BookValid:
				fault = fmt.Sprintf("a prova %s não vale mais (%s)", p.ID, bookStateText(*p))
			case !Citable(stage, *p):
				fault = fmt.Sprintf("a prova %s é uma execução do desenvolvimento: só os testes automatizados dele podem ser citados por esta etapa", p.ID)
			case p.Kind == EvidenceTest && p.TestFile != "" && facts.Changed(p.TestFile):
				fault = fmt.Sprintf("a prova %s é o teste %s, que você alterou nesta entrada", p.ID, p.TestFile)
			default:
				out.Cited = Add(out.Cited, p.ID)
			}
		case EvidenceGate:
			switch {
			case stage == Development:
				fault = "as verificações oficiais rodam depois da entrega do desenvolvimento: ele não as cita"
			case !gates[ref]:
				fault = fmt.Sprintf("basis=gate com ref “%s”, que não é uma verificação oficial que passou neste commit", clipLine(ref, 120))
			default:
				out.Gates[it.ID] = ref
			}
		default:
			fault = fmt.Sprintf("basis “%s” desconhecida (use test, run, proof ou gate)", clipLine(basis, 20))
		}
		if fault != "" {
			why[it.ID] = append(why[it.ID], fault)
			continue
		}
		covered[it.ID] = true
	}
	for id := range covered {
		out.Covered = append(out.Covered, id)
	}
	sort.Strings(out.Covered)
	if !require || r.Verdict != "passed" {
		return out, nil
	}
	missing := []string{}
	for _, it := range items {
		if covered[it.ID] || unverifiableAccepted(d, it) || criterionReserved(d, it.ID) {
			continue
		}
		line := fmt.Sprintf("- %s (“%s”)", it.ID, clipLine(it.Text, 200))
		if len(why[it.ID]) > 0 {
			line += ": " + strings.Join(why[it.ID], "; ")
		} else {
			line += ": nenhum item de evidence com este criterion_id e uma basis"
		}
		missing = append(missing, line)
	}
	if len(missing) == 0 {
		return out, nil
	}
	text := "livro de evidências: a aprovação não comprova estes critérios:\n" + strings.Join(missing, "\n") + "\nPara cada critério, ponha em evidence um item com criterion_id e basis: proof (ref = o identificador de uma prova válida do LIVRO DE EVIDÊNCIAS que esta etapa pode citar), gate (ref = o nome de uma verificação oficial que passou neste commit), test (ref = o command de um teste passed de tests e test_file = o arquivo de teste) ou run (ref = o command de um teste passed de tests ou um arquivo da pasta de saída). Se o critério não está comprovado, não aprove: execute o que falta, ou use changes_requested ou blocked conforme as regras."
	if d.Separate {
		// Decision 95: a problem older than the demand that keeps the criterion from being proved is
		// declared, with the file that reproduces it without the demand, and the approval goes on.
		text += " Se o que impede provar o critério é um problema anterior à demanda, declare-o em preexisting com criteria (o identificador do critério) e base_evidence (o arquivo da pasta de saída que o reproduz sem a demanda), e aprove o resto."
	}
	return out, &BookRefusal{Text: text}
}

// unverifiableAccepted says that a person accepted the criterion as one the platform cannot verify:
// a decision on an unverifiable criterion accepted it, by its text or its ID (unverifiable.go).
func unverifiableAccepted(d Demand, it AcceptanceItem) bool {
	for _, a := range AcceptedUnverifiable(d) {
		c := normalCriterion(a.Criterion)
		if c == normalCriterion(it.Text) || strings.HasPrefix(strings.ToLower(c), strings.ToLower(it.ID)+":") || strings.HasPrefix(strings.ToLower(c), strings.ToLower(it.ID)+" ") {
			return true
		}
	}
	return false
}

func bookStateText(e BookEntry) string {
	switch e.State {
	case BookFallen:
		text := FellNames[e.FallenReason]
		if text == "" {
			text = "caiu"
		}
		if len(e.FallenFiles) > 0 {
			text += ": " + strings.Join(e.FallenFiles, ", ")
		}
		return text
	case BookContested:
		return "contestada pelo achado " + e.FindingID
	}
	return "válida"
}

// BookStateText says, in words, the state of a proof.
func BookStateText(e BookEntry) string { return bookStateText(e) }

// Record adds the proofs of an accepted entry and the uses of the ones it cited.
func (b *EvidenceBook) Record(fresh []BookEntry, cited []string, use BookUse) {
	for _, e := range fresh {
		b.Next++
		e.ID = "E" + strconv.Itoa(b.Next)
		b.Entries = append(b.Entries, e)
	}
	for _, id := range cited {
		if p := b.EntryOf(id); p != nil {
			p.Uses = append(p.Uses, use)
			if len(p.Uses) > maxBookUses {
				p.Uses = p.Uses[len(p.Uses)-maxBookUses:]
			}
		}
	}
	b.trim()
}

// Contest makes the valid proofs of each criterion a finding that returns the demand says is violated
// contested, with the finding: a proof never shields its criterion from a finding with a ground, and
// the correction needs a new proof. It returns how many it contested.
func (b *EvidenceBook) Contest(fs []Finding, at string) int {
	n := 0
	for _, f := range fs {
		if !Blocking(f) || f.Basis != BasisCriterion {
			continue
		}
		for i := range b.Entries {
			e := &b.Entries[i]
			if e.State == BookValid && strings.EqualFold(e.CriterionID, f.CriterionID) {
				e.State, e.FindingID, e.FallenAt = BookContested, f.ID, at
				n++
			}
		}
	}
	return n
}

// Fall makes a valid proof fall, with the reason and the files that made it fall.
func (e *BookEntry) Fall(reason string, files []string, at string) {
	e.State, e.FallenReason, e.FallenAt = BookFallen, reason, at
	if len(files) > maxFellFiles {
		files = append(append([]string{}, files[:maxFellFiles]...), fmt.Sprintf("e mais %d", len(files)-maxFellFiles))
	}
	e.FallenFiles = files
}

// trim keeps the book within its bounds: the oldest proofs that no longer count go first, then the
// oldest of all.
func (b *EvidenceBook) trim() {
	for len(b.Entries) > MaxBookEntries || b.size() > MaxBookBytes {
		drop := 0
		for i, e := range b.Entries {
			if e.State != BookValid {
				drop = i
				break
			}
		}
		b.Entries = append(b.Entries[:drop], b.Entries[drop+1:]...)
		b.Dropped++
	}
}

func (b *EvidenceBook) size() int {
	raw, _ := json.Marshal(b)
	return len(raw)
}

// Uncovered are the criteria of d without a valid proof in the book nor an official check of the
// commit that a stage cited for it, for the publication.
func Uncovered(d Demand, state BookState, runs []Run) []string {
	covered := map[string]bool{}
	for _, e := range state.Entries {
		if e.State == BookValid {
			covered[strings.ToUpper(e.CriterionID)] = true
		}
	}
	gates := map[string]bool{}
	for _, g := range state.Gates {
		gates[g] = true
	}
	for _, r := range runs {
		if r.Report == nil || r.OutputSHA != d.CandidateSHA || (r.Stage != Testing && r.Stage != Review) || r.Status != "passed" {
			continue
		}
		for _, e := range r.Report.Evidence {
			if strings.TrimSpace(e.Basis) == EvidenceGate && gates[strings.TrimSpace(e.Ref)] {
				covered[strings.ToUpper(strings.TrimSpace(e.CriterionID))] = true
			}
		}
	}
	out := []string{}
	for _, it := range AcceptanceItems(d) {
		if !covered[it.ID] && !unverifiableAccepted(d, it) && !criterionReserved(d, it.ID) {
			out = append(out, it.ID)
		}
	}
	sort.Strings(out)
	return out
}

// ValidProofs are the valid proofs of a criterion, newest first.
func ValidProofs(state BookState, criterionID string) []BookEntry {
	out := []BookEntry{}
	for i := len(state.Entries) - 1; i >= 0; i-- {
		e := state.Entries[i]
		if e.State == BookValid && strings.EqualFold(e.CriterionID, criterionID) {
			out = append(out, e)
		}
	}
	return out
}
