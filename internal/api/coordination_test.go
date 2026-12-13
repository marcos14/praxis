package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// stoppedWithCoordination is a demand stopped by the time limit of its stage, whose registration
// already gives the stage more time, with a ready coordination of that stop that recommends act.
func stoppedWithCoordination(t *testing.T, s *store.Store, act core.CoordAction) (core.Demand, core.CoordinationDoc) {
	t.Helper()
	p := core.Product{ID: core.ID(), Name: "Produto A", RepoURL: "https://git.exemplo.test/a.git", BaseBranch: "main", TargetBranch: "main", MaxIterations: 3, StageTimeoutMinutes: 120, Enabled: true}
	s.Put("product", p.ID, p)
	snap := p
	snap.StageTimeoutMinutes = 60
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: snap, Title: "Exportar vendas", Status: "failed", Stage: core.Development, Iteration: 1, Error: "limite de tempo da etapa esgotado (60 min)", CreatedAt: core.Now()}
	s.Put("demand", d.ID, d)
	stop, err := s.EventID(d.ID, "error", d.Error)
	if err != nil {
		t.Fatal(err)
	}
	act.DemandID = d.ID
	c := core.CoordinationDoc{ID: core.ID(), DemandID: d.ID, StopEventID: stop, StopKind: "error", Situation: core.SitStageTimeout, Status: core.CoordDone, RunID: "r1", CreatedAt: core.Now(),
		Answer: &core.CoordinationAnswer{Situation: core.SitStageTimeout, Diagnosis: "O desenvolvimento passou do limite antigo.", RootCause: core.RootCause{Kind: "platform_limit", Evidence: []string{"demanda: 60 min"}},
			Recommendation: core.Recommendation{Action: act, Why: "O trabalho avançava."}, Confidence: "high"}}
	s.Put(core.CoordinationKind, c.ID, c)
	return d, c
}

func boardCardOf(t *testing.T, body, id string) map[string]any {
	t.Helper()
	var b struct{ Cards []map[string]any }
	if err := json.Unmarshal([]byte(body), &b); err != nil {
		t.Fatal(err)
	}
	for _, c := range b.Cards {
		if c["id"] == id {
			return c
		}
	}
	t.Fatalf("no card %s", id)
	return nil
}

// Off (the default) nothing of the coordinator reaches the panel, even with coordinations saved;
// in shadow mode the board says the recommendation in one sentence with its class, the page of the
// demand brings the block, and only a safe recommendation is applied, with the permission of its
// action.
func TestCoordinationReachesThePanelOnlyInShadowMode(t *testing.T) {
	ts, s := apiFixture(t)
	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	_, body := req(t, ts, "GET", "/board", "admin", "", nil)
	if card := boardCardOf(t, body, d.ID); card["recommendation"] != nil || card["risk"] != nil {
		t.Fatalf("off: %v", card)
	}
	if _, body = req(t, ts, "GET", "/demands/"+d.ID, "admin", "", nil); strings.Contains(body, `"coordination"`) {
		t.Fatal("off:", body)
	}
	if _, body = req(t, ts, "GET", "/demands/"+d.ID+"/coordination", "viewer", "", nil); body != "{\"coordination\":null}\n" {
		t.Fatal("off:", body)
	}

	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"sempre"}`, nil); code != 400 || !strings.Contains(body, "use off, shadow ou auto") {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	// The form of the resources does not know the mode: saving it keeps the mode.
	if code, body := req(t, ts, "PUT", "/settings", "admin", `{"max_concurrent":6,"max_vms":5,"reserve_percent":15}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	_, body = req(t, ts, "GET", "/coordinator", "admin", "", nil)
	if !strings.Contains(body, `"mode":"shadow"`) || !strings.Contains(body, `"ready":false`) || !strings.Contains(body, "Nenhuma conta ativa tem o papel Coordenação") {
		t.Fatal(body)
	}

	_, body = req(t, ts, "GET", "/board", "viewer", "", nil)
	card := boardCardOf(t, body, d.ID)
	if card["recommendation"] != "Recomendação: aplicar os limites de tempo do cadastro (etapa de 60 para 120 min) e retomar." || card["risk"] != core.RiskSafe {
		t.Fatalf("%v", card)
	}
	_, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	var view struct{ Coordination map[string]any }
	json.Unmarshal([]byte(body), &view)
	v := view.Coordination
	if v == nil || v["state"] != "ready" || v["risk"] != core.RiskSafe || v["effect"] == "" || v["permission"] != core.PermDemandsOperate || v["confidence"] != "Confiança alta" || strings.Contains(body, "platform_limit\"") {
		t.Fatalf("%v", v)
	}

	apply := `{"coordination_id":"` + c.ID + `"}`
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/coordination/apply", "viewer", apply, nil); code != 403 {
		t.Fatal("viewer applied:", code, body)
	}
	code, body := req(t, ts, "POST", "/demands/"+d.ID+"/coordination/apply", "admin", apply, nil)
	if code != 200 || !strings.Contains(body, `"message":"Recomendação aplicada: aplicar os limites de tempo do cadastro`) || !strings.Contains(body, `"status":"queued"`) {
		t.Fatal(code, body)
	}
	var saved core.CoordinationDoc
	s.Get(core.CoordinationKind, c.ID, &saved)
	if o := saved.Outcome; o == nil || o.Agreed == nil || !*o.Agreed || o.DecidedBy != "admin" || o.Via != core.ViaScreen {
		t.Fatalf("%+v", saved.Outcome)
	}
	events, _ := s.Events(d.ID, 0)
	if last := events[len(events)-1]; last.Kind != "coordination_outcome" || last.Message != "admin seguiu a recomendação do coordenador." {
		t.Fatalf("%+v", last)
	}

	// A recommendation of judgment is decided in the decision of the stop, never by this route.
	d2, c2 := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActGuide, Text: "Use a base de homologação."})
	if code, body := req(t, ts, "POST", "/demands/"+d2.ID+"/coordination/apply", "admin", `{"coordination_id":"`+c2.ID+`"}`, nil); code != 400 {
		t.Fatal(code, body)
	}
	_, body = req(t, ts, "GET", "/board", "viewer", "", nil)
	if card := boardCardOf(t, body, d2.ID); card["risk"] != core.RiskJudgment {
		t.Fatalf("%v", card)
	}
	// "Não aplicar" with a reason; the stop stays open.
	if code, body := req(t, ts, "POST", "/demands/"+d2.ID+"/coordination/decline", "admin", `{"coordination_id":"`+c2.ID+`","reason":"vou orientar de outro jeito"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	_, body = req(t, ts, "GET", "/coordinator", "admin", "", nil)
	if !strings.Contains(body, "admin não aplicou: “vou orientar de outro jeito”") || !strings.Contains(body, `"cases":2`) || !strings.Contains(body, `"agreed":1`) {
		t.Fatal(body)
	}

	// Back to off: nothing shows again.
	req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"off"}`, nil)
	if _, body = req(t, ts, "GET", "/board", "admin", "", nil); boardCardOf(t, body, d2.ID)["recommendation"] != nil {
		t.Fatal("off again:", body)
	}
}

// The screen of the coordinator gets its health, and a stop answered by rule, without a model, is
// told apart on the page of the demand and in the list, and counted apart from the agreement.
func TestCoordinatorHealthAndRuleAnswer(t *testing.T) {
	ts, s := apiFixture(t)
	req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil)
	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	agreed := true
	c.Rule, c.RunID = core.RuleProof, ""
	c.Outcome = &core.CoordinationOutcome{DecidedBy: "admin", Via: core.ViaScreen, Agreed: &agreed, Action: c.Answer.Recommendation.Action}
	s.Put(core.CoordinationKind, c.ID, c)
	_, body := req(t, ts, "GET", "/coordinator", "admin", "", nil)
	var out struct {
		Health    map[string]any
		Agreement []map[string]any
		Recent    []map[string]any
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	h := out.Health
	if h == nil || h["answerer"] != "agent_accounts" || h["answerer_text"] != "Contas de agente" || h["mode"] != core.CoordinatorShadow || h["summary"] == "" || h["alert_after_minutes"] != float64(15) {
		t.Fatalf("%v", h)
	}
	if len(out.Agreement) != 1 || out.Agreement[0]["rule"] != float64(1) || out.Agreement[0]["cases"] != float64(0) {
		t.Fatalf("%v", out.Agreement)
	}
	if len(out.Recent) != 1 || out.Recent[0]["rule"] != "Respondida por regra, sem modelo: prova confirmada" {
		t.Fatalf("%v", out.Recent)
	}
	_, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	if !strings.Contains(body, `"rule":"Respondida por regra, sem modelo: prova confirmada"`) {
		t.Fatal(body)
	}
}

// The dossier follows the rule of reading of the demand.
func TestDossierRoute(t *testing.T) {
	ts, s := apiFixture(t)
	d, _ := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	code, body := req(t, ts, "GET", "/demands/"+d.ID+"/dossier", "viewer", "", nil)
	if code != 200 || !strings.Contains(body, `"demanda.json"`) || !strings.Contains(body, `"politicas.json":`) || !strings.Contains(body, `autorizacoes`) {
		t.Fatal(code, body)
	}
	if code, _ := req(t, ts, "GET", "/demands/nao-existe/dossier", "viewer", "", nil); code != 404 {
		t.Fatal(code)
	}
	if code, _ := req(t, ts, "GET", "/demands/"+d.ID+"/dossier", "", "", nil); code != 401 {
		t.Fatal(code)
	}
}

// The ledger of the causes of a demand follows the rule of reading of the demand; a demand stopped
// before the ledger existed gets it rebuilt from its events, and its page says which occurrence of its
// cause the stop of now is, with what was tried for it, in any mode of the coordinator.
func TestAttemptsRoute(t *testing.T) {
	ts, s := apiFixture(t)
	d, _ := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	before, _ := s.EventID(d.ID, "control", "Retomada por Ana.")
	s.MarkEvents(d.ID, before-1, []string{"control"}, "Ana", core.ViaScreen)
	s.EventID(d.ID, "error", "limite de tempo da etapa esgotado (90 min)")

	code, body := req(t, ts, "GET", "/demands/"+d.ID+"/attempts", "viewer", "", nil)
	var l struct {
		Stops []struct {
			Occurrence int
			Repeat     string
			Print      core.StopPrint
		}
		Attempts []struct {
			By       string
			Returned bool
			Text     string
		}
	}
	if err := json.Unmarshal([]byte(body), &l); code != 200 || err != nil || len(l.Stops) != 2 || l.Stops[1].Occurrence != 2 || l.Stops[1].Repeat != "2ª parada pela mesma causa nesta demanda" || l.Stops[0].Print.Hash != l.Stops[1].Print.Hash {
		t.Fatal(code, err, body)
	}
	if len(l.Attempts) != 1 || l.Attempts[0].By != "Ana" || !l.Attempts[0].Returned || !strings.Contains(l.Attempts[0].Text, "a causa voltou depois") {
		t.Fatal(body)
	}
	if code, _ := req(t, ts, "GET", "/demands/nao-existe/attempts", "viewer", "", nil); code != 404 {
		t.Fatal(code)
	}
	if code, _ := req(t, ts, "GET", "/demands/"+d.ID+"/attempts", "", "", nil); code != 401 {
		t.Fatal(code)
	}
	// The page of the demand, with the coordinator off.
	_, body = req(t, ts, "GET", "/demands/"+d.ID, "viewer", "", nil)
	var view struct {
		Cause *struct {
			Occurrence int
			Repeat     string
			Attempts   []struct{ Text string }
		}
	}
	json.Unmarshal([]byte(body), &view)
	if c := view.Cause; c == nil || c.Occurrence != 2 || len(c.Attempts) != 1 || strings.Contains(body, `"coordination"`) {
		t.Fatal(body)
	}
}
