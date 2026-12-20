package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/runner"
)

// The same problem older than the demand declared by several entries (a case seen with real agents on
// 20/12/2026, with a fictitious product): one problem, one card, the later entries as confirmations
// and one reservation with the two criteria.

const sameProblem = "A página envia a busca no parâmetro 'filtro' (/api/itens?filtro=...), mas a API só lê o parâmetro 'busca'. Com isso, a busca da página não filtra nada e a tabela sempre mostra todos os itens, com acento ou sem acento."

var sameWheres = map[core.Stage]string{
	core.Development: "Tela de itens (campo 'Buscar por nome ou código' e botão Buscar): public/index.html, função carregar, linha 46, que veio da branch de destino; a API GET /api/itens em src/servidor.js, linha 46, lê só 'busca'.",
	core.Testing:     "Tela de itens (campo 'Buscar por nome ou código' e botão Buscar): public/index.html, função carregar, linha 46, que veio da branch de destino; a API GET /api/itens em src/servidor.js, linha 46, lê só o parâmetro 'busca'.",
	core.Review:      "Tela de itens (campo 'Buscar por nome ou código' e botão Buscar): public/index.html, função carregar, linha 46, que veio da branch de destino; a API GET /api/itens em src/servidor.js, linha 46, lê só o parâmetro busca",
}

// declareSame is the declaration of the case by the stage of req, with its own reproduction.
func declareSame(e *Engine, req runner.Request, res *runner.Result, id string) {
	out := filepath.Join(e.Root, "runs", req.Run.ID, "output")
	os.MkdirAll(out, 0755)
	file := "navegar-base-" + string(req.Run.Stage) + ".txt"
	os.WriteFile(filepath.Join(out, file), []byte("busca por maca na base: todos os itens\n"), 0644)
	res.Report.Preexisting = append(res.Report.Preexisting, core.Preexisting{Problem: sameProblem, Where: sameWheres[req.Run.Stage], Reproduce: "Na base, buscar maca: a tabela mostra todos os itens", Impact: "Não dá para conferir a busca pela página", Criteria: []string{"CA3", "CP1"}, BaseEvidence: file, ProblemID: id})
}

func sameFixture(t *testing.T) (*Engine, *core.Demand, core.Agent, *fakePublisher, *bookRunner) {
	e, d, a, _, pub, b := separateFixture(t)
	d.Acceptance = "- A página lista os itens.\n- O cadastro grava o item.\n- Na página, com os itens \"Caixa de maçã\" e \"Rolo de fita\" cadastrados, digitar \"maca\" no campo de busca e clicar em Buscar deixa na tabela só o item \"Caixa de maçã\"."
	e.Store.Put("demand", d.ID, d)
	return e, d, a, pub, b
}

// approve gives d an approved proposal whose only criterion repeats CA3 of the request.
func approveRepeat(d *core.Demand) {
	d.Proposal = &core.DemandProposal{Proposal: core.Proposal{AcceptanceCriteria: []string{"CA3: Na página, com os itens 'Caixa de maçã' e 'Rolo de fita' cadastrados, digitar 'maca' no campo de busca e clicar em Buscar deixa na tabela só o item 'Caixa de maçã'."}}, ApprovedBy: "Ana", ApprovedAt: core.Now()}
}

func TestSeparateSameProblemAcrossEntriesOfADemand(t *testing.T) {
	for _, cite := range []bool{false, true} {
		e, d, a, pub, b := sameFixture(t)
		id := ""
		if cite {
			id = "P1"
		}
		b.shape[core.Development] = func(req runner.Request, res *runner.Result) {
			declareSame(e, req, res, "")
		}
		b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
			if !strings.Contains(req.Prompt, "problem_id igual ao identificador dele") || !strings.Contains(req.Prompt, "- P1 (desenvolvimento") {
				t.Error("testing without the problems of the demand and their identifiers")
			}
			res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
			declareSame(e, req, res, id)
		}
		b.shape[core.Review] = func(req runner.Request, res *runner.Result) {
			res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
			declareSame(e, req, res, id)
		}
		runTo(t, e, d, a, core.Development)
		approveRepeat(d)
		runTo(t, e, d, a, core.Publish)
		step(t, e, d, a)
		if d.Status != "pr_open" || pub.calls != 1 || !d.HumanCheck {
			t.Fatalf("%v: %s %s", cite, d.Status, d.Error)
		}
		au := d.Autonomy
		if len(au.Problems) != 1 || len(followUps(t, e)) != 1 {
			t.Fatalf("%v: %d problems, %d cards", cite, len(au.Problems), len(followUps(t, e)))
		}
		p := au.Problems[0]
		if p.ID != "P1" || p.Stage != core.Development || len(p.Confirmations) != 2 || p.Confirmations[0].Stage != core.Testing || p.Confirmations[1].Stage != core.Review ||
			p.Confirmations[1].BaseEvidence != "navegar-base-review.txt" || p.Confirmations[0].Cited != cite || strings.Join(p.Criteria, ",") != "CA3,CP1" {
			t.Fatalf("%v: %+v", cite, p)
		}
		kinds := []string{}
		for _, x := range au.Decisions {
			kinds = append(kinds, x.Kind+":"+strings.Join(x.Criteria, "+"))
		}
		// Development: separated with the card and the two criteria pending in one decision; testing:
		// confirmed and the two criteria with a reservation in one; review: confirmed.
		if got := strings.Join(kinds, " "); got != "separate:CA3+CP1 reserve_pending:CA3+CP1 separate_confirmed:CA3+CP1 reserve:CA3+CP1 separate_confirmed:CA3+CP1" {
			t.Fatalf("%v: %s", cite, got)
		}
		runs, _ := e.Store.Runs(d.ID)
		body := forge.Body(*d, runs)
		section := body[strings.Index(body, "## Decisões tomadas sem uma pessoa"):]
		start := strings.Index(section, "\n- **")
		section = section[:start+strings.Index(section[start:], "\n\n")]
		if n := strings.Count(section, "\n- **"); n != 3 || strings.Count(section, "A página envia a busca") != 1 || !strings.Contains(section, "CA3 (e CP1, que o repete)") {
			t.Fatalf("%v: %d lines\n%s", cite, n, section)
		}
		human := body[:strings.Index(body, "## Decisões tomadas sem uma pessoa")]
		if strings.Count(human, "com ressalva, decidido sem uma pessoa") != 1 || !strings.Contains(human, "**CA3 (e CP1, que o repete): Na página") {
			t.Fatalf("%v:\n%s", cite, human)
		}
		if ev := eventText(t, e, d.ID, "human_check"); strings.Count(ev, "com ressalva por problema anterior") != 1 || !strings.Contains(ev, "CA3 (e CP1, que o repete)") {
			t.Fatalf("%v: %s", cite, ev)
		}
		// The PR/MR of Azure DevOps: within 4.000 characters, the two sections whole.
		azure := forge.AzureBody(*d, runs)
		if n := len([]rune(azure)); n > 4000 || !strings.Contains(azure, "**CA3 (e CP1, que o repete): Na página") || strings.Count(azure, "\n- **D") != 3 || !strings.Contains(azure, "Card de acompanhamento: "+p.FollowRef) {
			t.Fatalf("%v: %d\n%s", cite, n, azure)
		}
		if cite {
			t.Logf("corpo do PR/MR no Azure (%d caracteres):\n%s", len([]rune(azure)), azure)
		}
	}
}

// An identifier that is not of the demand counts as none: the problem is matched by its words, and the
// report is not refused.
func TestSeparateUnknownProblemIDIsNotRefused(t *testing.T) {
	e, d, a, _, b := sameFixture(t)
	b.shape[core.Development] = func(req runner.Request, res *runner.Result) { declareSame(e, req, res, "") }
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		declareSame(e, req, res, "P9")
	}
	runTo(t, e, d, a, core.Development)
	approveRepeat(d)
	runTo(t, e, d, a, core.Review)
	if d.Stage != core.Review || len(d.Autonomy.Problems) != 1 || len(d.Autonomy.Problems[0].Confirmations) != 1 || d.Autonomy.Problems[0].Confirmations[0].Cited || len(b.messages) != 0 {
		t.Fatalf("%s %+v %v", d.Stage, d.Autonomy.Problems, b.messages)
	}
}

// Between demands: a second demand of the product writes the place in other words and cites the card
// already open instead of opening another.
func TestSeparateOtherDemandCitesTheCardWithAnotherPlace(t *testing.T) {
	e, d, a, _, b := sameFixture(t)
	first := *d
	b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
		res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
		declareSame(e, req, res, "")
		if req.Demand.ID != first.ID {
			x := &res.Report.Preexisting[0]
			x.Where = "Tela de itens, busca: public/index.html (carregar) manda 'filtro' e src/servidor.js lê só 'busca'"
			x.Problem = "A busca da página manda o parâmetro 'filtro', mas a API só lê 'busca': a tabela sempre mostra todos os itens."
			x.Criteria = []string{"CA3"}
		}
	}
	runTo(t, e, d, a, core.Development)
	approveRepeat(d)
	runTo(t, e, d, a, core.Review)
	second := first
	second.ID, second.Title, second.CreatedAt = core.ID(), "Outra demanda", core.Now()
	e.Store.Put("demand", second.ID, second)
	runTo(t, e, &second, a, core.Review)
	cards := followUps(t, e)
	if len(cards) != 1 || len(cards[0].FollowUp.Origins) != 2 || !second.Autonomy.Problems[0].Cited || second.Autonomy.Problems[0].FollowUp != cards[0].ID {
		t.Fatalf("%d %+v", len(cards), second.Autonomy)
	}
}

// eventText is the text of the events of kind of the demand id.
func eventText(t *testing.T, e *Engine, id, kind string) string {
	t.Helper()
	events, err := e.Store.Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := ""
	for _, ev := range events {
		if ev.Kind == kind {
			out += ev.Message + "\n"
		}
	}
	return out
}

// The texts of the same defect written by two runs of different demands (20/12/2026): the rule of
// similarity does not join them, and only the stage that sees it can say it is the card already open.
const (
	otherProblem = "Depois da integração com a branch de destino, a página chama GET /api/itens?filtro=<texto>, mas o servidor só lê o parâmetro busca (o contrato documentado no README). Assim, o campo 'Buscar por nome ou código' não filtra nada: qualquer busca na página mostra todos os itens."
	otherWhere   = "Página inicial, formulário de busca: public/index.html, linha 46 (função carregar), vindo da branch de destino; lido em src/servidor.js, linha 46"
)

// A stage of another demand receives the open follow-up cards of the product in
// input/acompanhamento.json and cites the one of its problem in open_card: the controller cites the card
// by the ref, whatever the words. Without the ref, the rule of similarity, as before; the ref of a
// cancelled card, of a card of another product or of no card counts as none, without a refusal.
func TestSeparateOtherDemandCitesTheOpenCardByItsRef(t *testing.T) {
	if core.SameProblem(core.FollowUp{Key: core.FollowUpKey(sameWheres[core.Testing]), ProblemKey: core.FollowUpKey(sameProblem)}, otherWhere, otherProblem) {
		t.Fatal("the similarity joins the two texts: the case does not show the ref")
	}
	for _, c := range []string{"ref", "sem ref", "cancelado", "outro produto", "inexistente"} {
		t.Run(c, func(t *testing.T) {
			e, d, a, _, b := sameFixture(t)
			first := *d
			var files map[string][]byte
			b.shape[core.Testing] = func(req runner.Request, res *runner.Result) {
				res.Report.Evidence = append(res.Report.Evidence, proved("CA1", "CA2")...)
				declareSame(e, req, res, "")
				if req.Demand.ID == first.ID {
					if req.FollowUps != nil || strings.Contains(req.Prompt, core.OpenFollowUpsFile) {
						t.Error("the first demand received the cards with none open")
					}
					return
				}
				files = map[string][]byte{"cards": req.FollowUps, "prompt": []byte(req.Prompt)}
				x := &res.Report.Preexisting[0]
				x.Problem, x.Where, x.Criteria = otherProblem, otherWhere, []string{"CA3"}
				switch c {
				case "ref", "cancelado", "outro produto":
					var in struct {
						Cards []core.OpenFollowUp `json:"cards"`
					}
					if c == "ref" {
						if err := json.Unmarshal(req.FollowUps, &in); err != nil || len(in.Cards) != 1 {
							t.Fatalf("%v %s", err, req.FollowUps)
						}
						x.OpenCard = in.Cards[0].Ref
					} else {
						x.OpenCard = followUps(t, e)[0].Ref
					}
				case "inexistente":
					x.OpenCard = "NAO-EXISTE-A9"
				}
			}
			runTo(t, e, d, a, core.Development)
			approveRepeat(d)
			runTo(t, e, d, a, core.Review)
			card := followUps(t, e)[0]
			if d.Stage != core.Review || len(e.openFollowUps(*d)) != 0 {
				t.Fatal("the demand that opened the card receives it among the open cards of the product")
			}
			switch c {
			case "cancelado":
				card.Status = "cancelled"
				e.Store.Put("demand", card.ID, card)
			case "outro produto":
				card.ProductID = core.ID()
				e.Store.Put("demand", card.ID, card)
			}
			second := first
			second.ID, second.Title, second.CreatedAt = core.ID(), "Outra demanda", core.Now()
			e.Store.Put("demand", second.ID, second)
			runTo(t, e, &second, a, core.Review)
			if second.Stage != core.Review {
				t.Fatalf("%s %s %s", second.Stage, second.Status, second.Error)
			}
			p := second.Autonomy.Problems[0]
			cards := followUps(t, e)
			if c == "ref" {
				if len(cards) != 1 || !p.Cited || !p.CardCited || p.FollowUp != card.ID || len(cards[0].FollowUp.Origins) != 2 || !hasKind(second.Autonomy.Decisions, core.AutoSeparateCited) {
					t.Fatalf("%d %+v", len(cards), second.Autonomy)
				}
				var in struct {
					Cards []core.OpenFollowUp `json:"cards"`
				}
				json.Unmarshal(files["cards"], &in)
				if o := in.Cards[0]; o.Ref != card.Ref || o.Problem != sameProblem || o.Where != sameWheres[core.Testing] || o.Origin == "" || o.OriginTitle != first.Title || o.OpenedAt != card.CreatedAt {
					t.Fatalf("%+v", o)
				}
				if !strings.Contains(string(files["prompt"]), "Antes de declarar, leia /input/acompanhamento.json") {
					t.Fatal("the prompt without the sentence of the cards")
				}
				if !strings.Contains(core.AutonomySection(second), "a etapa citou o card de acompanhamento "+card.Ref) {
					t.Fatal(core.AutonomySection(second))
				}
				return
			}
			// As before: a card of its own, the ref (when any) ignored without a refusal.
			if p.Cited || p.CardCited || p.FollowUp == card.ID || p.FollowUp == "" {
				t.Fatalf("%s: %+v", c, p)
			}
			if c != "sem ref" && !strings.Contains(eventText(t, e, second.ID, "follow_up_ref_ignored"), "a ref foi ignorada") {
				t.Fatalf("%s: no event of the ref ignored", c)
			}
		})
	}
}

// The open cards of the product leave out the ones the demand opened (they are in its own section) and
// the ones of an official check; a card from before, without the problem and the place, gives them
// from its description.
func TestOpenFollowUpOfACardFromBefore(t *testing.T) {
	x := core.Demand{Ref: "D1-A1", Title: "Problema anterior: a tela não abre", CreatedAt: "2026-12-19T10:00:00Z", Description: "Aberto pelo Praxis...\n\nProblema: A tela de relatórios não abre\n\nOnde: Tela de relatórios\n\nComo reproduzir: abrir",
		FollowUp: &core.FollowUp{Key: "k", Origins: []core.FollowUpOrigin{{DemandID: "d0", Ref: "D0", Title: "Origem"}}}}
	o := core.OpenFollowUpOf(x)
	if o.Problem != "A tela de relatórios não abre" || o.Where != "Tela de relatórios" || o.Origin != "D0" || o.OriginTitle != "Origem" || o.Ref != "D1-A1" {
		t.Fatalf("%+v", o)
	}
	x.Description = ""
	if o := core.OpenFollowUpOf(x); o.Problem != "a tela não abre" || o.Where != "" {
		t.Fatalf("%+v", o)
	}
}
