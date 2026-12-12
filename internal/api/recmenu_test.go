package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

func recentRows(t *testing.T, ts *httptest.Server) []coordinatorRecent {
	t.Helper()
	code, body := req(t, ts, "GET", "/coordinator", "admin", "", nil)
	var v struct{ Recent []coordinatorRecent }
	if err := json.Unmarshal([]byte(body), &v); code != 200 || err != nil {
		t.Fatal(code, err, body)
	}
	return v.Recent
}

// The tab Recomendações gives a menu to the recommendation of a stop that still waits for a person
// (decision 52): what the confirmation shows, the permission, whether it may become an authorization
// and the other actions of the situation. Accepting applies it as written, also one of the class
// judgment, with the permission of the action; then the row has no menu and says who followed it.
func TestRecommendationMenuAcceptsFromTheRow(t *testing.T) {
	ts, s := apiFixture(t)
	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActGuide, Text: "Use a base de homologação."})
	// With the coordinator off nothing is offered.
	if rows := recentRows(t, ts); len(rows) != 1 || rows[0].Menu != nil {
		t.Fatalf("%+v", rows)
	}
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	rows := recentRows(t, ts)
	if rows[0].State != "waiting" || rows[0].StateLabel != "Aguarda decisão" {
		t.Fatalf("%+v", rows[0])
	}
	m := rows[0].Menu
	if m == nil || m.Group != "stage_timeout/guide" || m.Permission != core.PermDemandsDecide || !m.Accept || !m.Authorize || m.Detail != "Use a base de homologação." ||
		m.Diagnosis == "" || m.Confidence != "Confiança alta" || m.Action != "orientar e retomar" || rows[0].ProductID != d.ProductID {
		t.Fatalf("%+v", m)
	}
	if len(m.Others) != 2 || m.Others[0].Action != core.ActApplyLimits || m.Others[1].Action != core.ActResume || m.Others[1].Label != "Retomar como está" {
		t.Fatalf("%+v", m.Others)
	}
	accept := `{"coordination_id":"` + c.ID + `"}`
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/coordination/accept", "viewer", accept, nil); code != 403 {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/coordination/accept", "admin", `{}`, nil); code != 409 {
		t.Fatal("without the coordination read:", code, body)
	}
	code, body := req(t, ts, "POST", "/demands/"+d.ID+"/coordination/accept", "admin", accept, nil)
	if code != 200 || !strings.Contains(body, "Recomendação aceita: orientar e retomar com o texto sugerido.") {
		t.Fatal(code, body)
	}
	var saved core.Demand
	if s.Get("demand", d.ID, &saved); saved.Status != "queued" || len(saved.HumanNotes) != 1 || saved.HumanNotes[0].Text != "Use a base de homologação." {
		t.Fatalf("%+v", saved)
	}
	rows = recentRows(t, ts)
	if rows[0].Menu != nil || !strings.Contains(rows[0].Decided, "seguiu: orientou e retomou") || rows[0].State != "handled" || rows[0].StateLabel != "Decidida" {
		t.Fatalf("%+v", rows[0])
	}
}

// Rejecting may name the action that should have come: recorded in the row, and the dialog of the
// authorization is drafted for that action without acting by itself. Saving it for several products
// may also stop the rejected action from being recommended: a second rule, of mode never, with the
// same scope and note.
func TestRejectingSuggestsAndBecomesAuthorizations(t *testing.T) {
	ts, s := apiFixture(t)
	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	other := core.Product{ID: core.ID(), Name: "Produto B", RepoURL: "https://git.exemplo.test/b.git", BaseBranch: "main", TargetBranch: "main", MaxIterations: 3, Enabled: true}
	s.Put("product", other.ID, other)
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	decline := func(suggest string) (int, string) {
		return req(t, ts, "POST", "/demands/"+d.ID+"/coordination/decline", "admin", core.JSON(map[string]string{"coordination_id": c.ID, "reason": "o limite já é o do cadastro", "suggest": suggest}), nil)
	}
	if code, body := decline(core.ActMoreCycles); code != 400 {
		t.Fatal(code, body)
	}
	if code, body := decline(core.ActResume); code != 200 {
		t.Fatal(code, body)
	}
	rows := recentRows(t, ts)
	if rows[0].Menu != nil || !strings.Contains(rows[0].Decided, "não aplicou: “o limite já é o do cadastro”. Sugeriu retomar a etapa como está") || rows[0].StateLabel != "Recusada" {
		t.Fatalf("%+v", rows[0])
	}
	// The form of the action named, which only recommends; an action out of the situation is refused.
	var f policyForm
	code, body := req(t, ts, "GET", "/policies/form?coordination="+c.ID+"&action=resume&mode=ask", "admin", "", nil)
	if json.Unmarshal([]byte(body), &f); code != 200 || f.Policy.Action != core.ActResume || f.Policy.Mode != core.PolicyAsk || f.ApplyNow != "" || !f.Accepts ||
		len(f.Policy.Scope.ProductIDs) != 1 || f.Policy.Scope.ProductIDs[0] != d.ProductID || len(f.Products) != 2 || !f.AllowAll {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "GET", "/policies/form?coordination="+c.ID+"&action=cancel", "admin", "", nil); code != 400 {
		t.Fatal(code, body)
	}
	f = policyForm{}
	code, body = req(t, ts, "GET", "/policies/form?coordination="+c.ID+"&mode=never", "admin", "", nil)
	if json.Unmarshal([]byte(body), &f); code != 200 || f.Policy.Action != core.ActApplyLimits || f.Policy.Mode != core.PolicyNever {
		t.Fatal(code, body)
	}
	rule := core.Policy{Situation: core.SitStageTimeout, Action: core.ActResume, Mode: core.PolicyAsk, Scope: core.PolicyScope{ProductIDs: []string{d.ProductID, other.ID}}, Note: "o limite já é o do cadastro"}
	code, body = req(t, ts, "POST", "/policies", "admin", core.JSON(map[string]any{"policy": rule, "origin": "coordination", "never_action": core.ActApplyLimits}), nil)
	if code != 200 || !strings.Contains(body, "Duas autorizações salvas") {
		t.Fatal(code, body)
	}
	list, err := store.List[core.Policy](s, core.PolicyKind)
	if err != nil || len(list) != 2 {
		t.Fatal(len(list), err)
	}
	modes := map[string]core.Policy{}
	for _, p := range list {
		modes[p.Mode] = p
	}
	ask, never := modes[core.PolicyAsk], modes[core.PolicyNever]
	if ask.Action != core.ActResume || never.Action != core.ActApplyLimits || never.Situation != core.SitStageTimeout || never.Note != rule.Note || never.Origin != "coordination" ||
		len(ask.Scope.ProductIDs) != 2 || len(never.Scope.ProductIDs) != 2 || !never.Active() {
		t.Fatalf("%+v %+v", ask, never)
	}
}

// A recommendation of proving a preexisting problem is accepted only while no proof was asked for;
// once asked, the row says who asked and where the proof is, and keeps the rest of the menu.
func TestRecommendationMenuOfAProof(t *testing.T) {
	ts, s := apiFixture(t)
	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActProvePreexisting, N: 1})
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	d.Status, d.Error = core.PreexistingPending, ""
	d.Preexisting = &core.PreexistingBlock{Items: []core.PreexistingItem{{Preexisting: core.Preexisting{Problem: "O teste de arredondamento falha na branch de destino.", Checks: []string{"unit"}}}}}
	s.Put("demand", d.ID, d)
	stop, err := s.EventID(d.ID, core.PreexistingPending, "Aguardando decisão sobre problema preexistente.")
	if err != nil {
		t.Fatal(err)
	}
	c.Situation, c.StopKind, c.StopEventID = core.SitPreexisting, core.PreexistingPending, stop
	c.Answer.Situation = core.SitPreexisting
	s.Put(core.CoordinationKind, c.ID, c)
	rows := recentRows(t, ts)
	if m := rows[0].Menu; m == nil || !m.Accept || m.Group != "preexisting/prove_preexisting" || rows[0].Decided != "Sem decisão ainda" {
		t.Fatalf("%+v %+v", rows[0], m)
	}
	d.Preexisting.Items[0].Proof = &core.Proof{ID: "p1", Status: core.ProofQueued, By: "Ana", RequestedAt: core.Now()}
	s.Put("demand", d.ID, d)
	rows = recentRows(t, ts)
	if rows[0].Menu != nil || rows[0].State != "progress" || rows[0].StateLabel != "Prova em andamento" || !strings.HasPrefix(rows[0].Decided, "Ana pediu a prova. Prova na fila") {
		t.Fatalf("%+v", rows[0])
	}
	// The proof ended inconclusive: the stop waits again and the proof may be asked once more.
	d.Preexisting.Items[0].Proof.Status, d.Preexisting.Items[0].Proof.Reason = core.ProofInconclusive, "a verificação não terminou no commit de destino (tempo ou infraestrutura)"
	s.Put("demand", d.ID, d)
	rows = recentRows(t, ts)
	if m := rows[0].Menu; m == nil || !m.Accept || rows[0].State != "waiting" {
		t.Fatalf("%+v %+v", rows[0], m)
	}
	// A proof that answered (here: the failure is of the demand) is not asked twice.
	d.Preexisting.Items[0].Proof.Status, d.Preexisting.Items[0].Proof.Reason = core.ProofNotProven, ""
	s.Put("demand", d.ID, d)
	rows = recentRows(t, ts)
	if m := rows[0].Menu; m == nil || m.Accept {
		t.Fatalf("%+v %+v", rows[0], m)
	}
	// A newer analysis of the same stop replaces the row.
	newer := c
	newer.ID, newer.CreatedAt, newer.Outcome = core.ID(), core.Now(), nil
	s.Put(core.CoordinationKind, newer.ID, newer)
	for _, row := range recentRows(t, ts) {
		switch row.ID {
		case newer.ID:
			if row.State != "waiting" || row.Menu == nil {
				t.Fatalf("%+v", row)
			}
		case c.ID:
			if row.State != "handled" || row.StateLabel != "Substituída" || row.Menu != nil || row.Decided != "Substituída por uma análise mais nova desta parada" {
				t.Fatalf("%+v", row)
			}
		}
	}
}

// An authorization equal to one in force is refused, and the form made from a recommendation says
// when one in force already covers it, so the panel does not offer a second one.
func TestNoTwoEqualAuthorizations(t *testing.T) {
	ts, s := apiFixture(t)
	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	form := func(query string) policyForm {
		var f policyForm
		code, body := req(t, ts, "GET", "/policies/form?coordination="+c.ID+query, "admin", "", nil)
		if json.Unmarshal([]byte(body), &f); code != 200 {
			t.Fatal(code, body)
		}
		return f
	}
	if f := form(""); f.Covered != "" || f.CoveredID != "" {
		t.Fatalf("%+v", f)
	}
	rule := core.Policy{Situation: core.SitStageTimeout, Action: core.ActApplyLimits, Mode: core.PolicyAlways}
	save := func(p core.Policy) (int, string) {
		return req(t, ts, "POST", "/policies", "admin", core.JSON(map[string]any{"policy": p, "origin": "coordination"}), nil)
	}
	if code, body := save(rule); code != 200 {
		t.Fatal(code, body)
	}
	// The same again, also with other limits: refused; in one product only it is another rule.
	again := rule
	again.Conditions.MaxPerDay = 7
	if code, body := save(again); code != 409 || !strings.Contains(body, "já existe uma autorização ativa igual") {
		t.Fatal(code, body)
	}
	narrow := rule
	narrow.Scope.ProductIDs = []string{d.ProductID}
	if code, body := save(narrow); code != 200 {
		t.Fatal(code, body)
	}
	if n := policyCount(t, s); n != 2 {
		t.Fatal(n)
	}
	f := form("")
	if f.CoveredID == "" || !strings.Contains(f.Covered, "Já existe uma autorização para o coordenador fazer isso sozinho neste produto") {
		t.Fatalf("%+v", f)
	}
	// Another action, or only recommending it, is not covered by the ones that act.
	if f := form("&action=resume&mode=ask"); f.Covered != "" {
		t.Fatalf("%+v", f)
	}
	if f := form("&mode=never"); f.Covered != "" {
		t.Fatalf("%+v", f)
	}
}
