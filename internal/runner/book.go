package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// The evidence book of the demand (decision 94; core/book.go) as the stages read it: a section of
// the prompt with the proofs of each criterion on the commit of the entry and what to do with them,
// input/livro.json with the detail, and, for a role that goes on with its conversation, only what
// changed in the book since its last entry.

// BookFileName is the file of the book in the input of the stage.
const BookFileName = "livro.json"

// BookSectionName names the section of the book among the sections of the prompt: the prompt of
// return gives its own summary of what changed instead of the whole section (BookReturn).
const BookSectionName = "book"

var proofKinds = map[string]string{core.EvidenceTest: "teste automatizado", core.EvidenceRun: "execução"}

// booked says whether the stage receives the book.
func booked(d core.Demand, stage core.Stage) bool {
	return d.Book != nil && core.EvidenceBookApply(d) && (stage == core.Development || stage == core.Testing || stage == core.Review)
}

// proofLine describes a proof in a line: what, who, where.
func proofLine(p core.BookEntry) string {
	what := proofKinds[p.Kind] + " " + historyStagesLower(p.Stage)
	if p.TestFile != "" {
		what += ", " + p.TestFile
	}
	if p.Ref != "" && p.Ref != p.TestFile {
		what += ", " + oneLineClip(p.Ref, 160)
	}
	return fmt.Sprintf("%s (%s, commit %s)", p.ID, what, short(p.Commit))
}

func historyStagesLower(s core.Stage) string {
	names := map[core.Stage]string{core.Development: "do desenvolvimento", core.Testing: "dos testes", core.Review: "da homologação"}
	return names[s]
}

// BookSection is the section of the book in the whole prompt of the stage; empty without the book.
func BookSection(d core.Demand, stage core.Stage) string {
	if !booked(d, stage) {
		return ""
	}
	state := *d.Book
	var b strings.Builder
	b.WriteString("\n\nLIVRO DE EVIDÊNCIAS\nO controlador guarda, por critério, o que já foi provado nesta demanda e em que commit. Uma prova vale enquanto o código do produto não mudar desde ela (arquivo de teste novo não derruba prova); quando muda, ela cai e o critério precisa de prova nova.\n")
	if stage == core.Development {
		b.WriteString("Registre uma prova por critério de CRITÉRIOS DA DEMANDA: em evidence, um item com criterion_id e basis=test (de preferência: um teste automatizado gravado nos padrões de teste do produto, com test_file = o arquivo do teste e ref = o command de tests, passed, que o executou) ou basis=run (ref = o command de tests, passed, ou um arquivo da pasta de saída que mostra o critério funcionando). Leitura de código não é prova: nesse caso deixe basis vazio. Os testes e a homologação citam os seus testes automatizados em vez de refazer o que eles provam; uma execução sua (basis=run) não vale para eles.\n")
		if missing := withoutProof(d, state, stage); len(missing) > 0 {
			fmt.Fprintf(&b, "Critérios sem prova válida no commit atual: %s.\n", strings.Join(missing, ", "))
		}
		return b.String()
	}
	fmt.Fprintf(&b, "Provas de cada critério no commit desta entrada (%s; o detalhe de cada uma está em %s):\n", short(d.CandidateSHA), stagePath(d, "input", BookFileName))
	for _, it := range core.AcceptanceItems(d) {
		b.WriteString("- " + it.ID + ": " + criterionProofs(state, stage, it.ID) + "\n")
	}
	if len(state.Gates) > 0 {
		fmt.Fprintf(&b, "Verificações oficiais que passaram neste commit e podem ser citadas (basis=gate): %s.\n", strings.Join(state.Gates, ", "))
	}
	b.WriteString("O que fazer: o que tem prova válida você cita e não refaz; confira o que não tem prova válida, o que caiu e o que o diff mudou. Em evidence, um item por critério, com criterion_id e basis: proof (ref = o identificador da prova, E1, E2...), gate (ref = o nome de uma verificação acima), test (ref = o command de um teste passed de tests e test_file = o arquivo do teste) ou run (ref = o command de um teste passed de tests ou um arquivo da pasta de saída).")
	if stage == core.Testing {
		b.WriteString(" Um teste automatizado do desenvolvimento você cita depois de ler o teste e conferir que ele prova o critério.")
	}
	b.WriteString(" Uma execução do desenvolvimento não vale para você; leitura não prova critério (basis vazio). A aprovação precisa de um item assim por critério. Uma prova válida não impede um achado: o achado com base derruba a prova do critério (ela fica contestada), e a correção exige prova nova.\n")
	return b.String()
}

// criterionProofs says what the stage can cite for a criterion and, without it, why.
func criterionProofs(state core.BookState, stage core.Stage, id string) string {
	citable, other := []string{}, []string{}
	var last *core.BookEntry
	for i := len(state.Entries) - 1; i >= 0; i-- {
		p := state.Entries[i]
		if !strings.EqualFold(p.CriterionID, id) {
			continue
		}
		switch {
		case core.Citable(stage, p):
			citable = append(citable, proofLine(p))
		case p.State == core.BookValid:
			other = append(other, p.ID)
		case last == nil:
			last = &state.Entries[i]
		}
	}
	if len(citable) > 0 {
		if len(citable) > 3 {
			citable = citable[:3]
		}
		return "válida: " + strings.Join(citable, "; ")
	}
	text := "sem prova válida que você possa citar"
	if len(other) > 0 {
		text += " (" + strings.Join(other, ", ") + ": execução do desenvolvimento)"
	}
	if last != nil {
		text += "; a última, " + last.ID + ", " + fallenText(*last)
	}
	return text
}

func fallenText(p core.BookEntry) string {
	if p.State == core.BookContested {
		return "foi contestada pelo achado " + p.FindingID
	}
	return "caiu: " + core.BookStateText(p)
}

// withoutProof are the criteria without a valid proof the stage may rely on (for development, any).
func withoutProof(d core.Demand, state core.BookState, stage core.Stage) []string {
	out := []string{}
	for _, it := range core.AcceptanceItems(d) {
		found := false
		for _, p := range core.ValidProofs(state, it.ID) {
			found = found || stage == core.Development || core.Citable(stage, p)
		}
		if !found {
			out = append(out, it.ID)
		}
	}
	return out
}

// BookReturn is what changed in the book since the last entry of the role (since), for the prompt of
// return: the proofs that fell or were contested since, with the files; the new proofs it may cite;
// the criteria still without a proof. Empty without the book.
func BookReturn(d core.Demand, stage core.Stage, since time.Time) string {
	if !booked(d, stage) {
		return ""
	}
	state := *d.Book
	fell, fresh := []string{}, []string{}
	for _, p := range state.Entries {
		switch {
		case p.State != core.BookValid && at(p.FallenAt).After(since):
			fell = append(fell, fmt.Sprintf("- %s (%s) %s", p.ID, p.CriterionID, fallenText(p)))
		case p.State == core.BookValid && stage != core.Development && core.Citable(stage, p) && at(p.At).After(since):
			fresh = append(fresh, fmt.Sprintf("- %s: %s", p.CriterionID, proofLine(p)))
		}
	}
	var b strings.Builder
	b.WriteString("\nLIVRO DE EVIDÊNCIAS: O QUE MUDOU\n")
	if len(fell) == 0 {
		b.WriteString("Nenhuma prova caiu desde a sua última entrada.\n")
	} else {
		b.WriteString("Provas que caíram desde a sua última entrada:\n" + strings.Join(fell, "\n") + "\n")
	}
	if len(fresh) > 0 {
		b.WriteString("Provas novas que você pode citar (basis=proof):\n" + strings.Join(fresh, "\n") + "\n")
	}
	if missing := withoutProof(d, state, stage); len(missing) > 0 {
		fmt.Fprintf(&b, "Critérios sem prova válida: %s. ", strings.Join(missing, ", "))
		if stage == core.Development {
			b.WriteString("Registre a prova de cada um (basis=test ou run).\n")
		} else {
			b.WriteString("Prove-os nesta entrada; o resto você cita.\n")
		}
	}
	fmt.Fprintf(&b, "O livro inteiro está em %s.\n", stagePath(d, "input", BookFileName))
	return b.String()
}

// BookFile is input/livro.json; nil without the book.
func BookFile(d core.Demand, stage core.Stage) []byte {
	if !booked(d, stage) {
		return nil
	}
	type proof struct {
		ID        string   `json:"id"`
		Kind      string   `json:"kind"`
		Stage     string   `json:"stage"`
		Ref       string   `json:"ref"`
		TestFile  string   `json:"test_file,omitempty"`
		Artifacts []string `json:"artifacts,omitempty"`
		Result    string   `json:"result,omitempty"`
		Commit    string   `json:"commit"`
		RunID     string   `json:"run_id"`
		State     string   `json:"state"`
		Why       string   `json:"why,omitempty"`
		Citable   bool     `json:"citable"`
	}
	type criterion struct {
		ID     string  `json:"id"`
		Text   string  `json:"text"`
		Proofs []proof `json:"proofs"`
	}
	file := struct {
		Commit   string      `json:"commit"`
		Gates    []string    `json:"gates"`
		Criteria []criterion `json:"criteria"`
	}{Commit: d.CandidateSHA, Gates: append([]string{}, d.Book.Gates...), Criteria: []criterion{}}
	for _, it := range core.AcceptanceItems(d) {
		c := criterion{ID: it.ID, Text: it.Text, Proofs: []proof{}}
		for _, p := range d.Book.Entries {
			if !strings.EqualFold(p.CriterionID, it.ID) {
				continue
			}
			x := proof{ID: p.ID, Kind: p.Kind, Stage: string(p.Stage), Ref: p.Ref, TestFile: p.TestFile, Commit: p.Commit, RunID: p.RunID, State: p.State, Citable: core.Citable(stage, p)}
			if p.Stage != core.Development || stage == core.Development {
				// What development wrote about its work stays out of the stages that check it (the
				// independence of testing): of its proofs they get the test, the command and the commit.
				x.Result, x.Artifacts = p.Result, p.Artifacts
			}
			if p.State != core.BookValid {
				x.Why = core.BookStateText(p)
			}
			c.Proofs = append(c.Proofs, x)
		}
		file.Criteria = append(file.Criteria, c)
	}
	return []byte(core.JSON(file))
}

// The schemas with the proof of each item of evidence: strict structured output needs every property
// in required, so an item that proves nothing has them empty.
var (
	BookReportSchema            = bookSchema(ReportSchema)
	ConvergenceBookReportSchema = bookSchema(ConvergenceReportSchema)
)

func bookSchema(base string) string {
	var schema map[string]any
	if err := json.Unmarshal([]byte(base), &schema); err != nil {
		panic(err)
	}
	items := schema["properties"].(map[string]any)["evidence"].(map[string]any)["items"].(map[string]any)
	props := items["properties"].(map[string]any)
	props["criterion_id"] = map[string]any{"type": "string", "description": "O identificador do critério que o item prova (CRITÉRIOS DA DEMANDA); vazio num item que não prova critério."}
	props["basis"] = map[string]any{"type": "string", "enum": []string{"", core.EvidenceTest, core.EvidenceRun, core.EvidenceProof, core.EvidenceGate}, "description": "O que prova o critério (seção LIVRO DE EVIDÊNCIAS): test, run, proof ou gate; vazio numa leitura, que não prova critério."}
	props["ref"] = map[string]any{"type": "string", "description": "Com test ou run: o command de um teste passed de tests (ou, em run, um arquivo da pasta de saída); com proof: o identificador da prova do livro (E1...); com gate: o nome da verificação oficial; vazio nos demais."}
	props["test_file"] = map[string]any{"type": "string", "description": "Com basis=test: o arquivo do teste automatizado no repositório; vazio nos demais."}
	required := items["required"].([]any)
	for _, name := range []string{"criterion_id", "basis", "ref", "test_file"} {
		required = append(required, name)
	}
	items["required"] = required
	return core.JSON(schema)
}
