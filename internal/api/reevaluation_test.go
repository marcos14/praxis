package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

func TestReevaluationProjectionKeepsTotalsAndBoundsHistory(t *testing.T) {
	ts, s := apiFixture(t)
	d := core.Demand{ID: core.ID(), Title: "Pedido com parada antiga", Ref: "PED-10"}
	s.Put("demand", d.ID, d)
	for i := 0; i < reevalViewMax+2; i++ {
		re := core.Reevaluation{ID: core.ID(), Event: core.ReevalProof, Text: fmt.Sprintf("Prova concluída %d.", i), Status: core.ReevalQueued, CreatedAt: core.Now(),
			SourceKind: "private-kind", SourceID: "private-source", SourceVersion: "private-version", CandidateSHA: "private-candidate", Cursor: 100, Boundary: 200, EventBoundary: 300,
			Processed: 80, Opened: 70, ResultsTruncated: true, Results: []core.ReevalResult{}}
		for j := 0; j < store.ReevaluationResults; j++ {
			re.Results = append(re.Results, core.ReevalResult{DemandID: d.ID, CoordinationID: fmt.Sprintf("coordination-%d", j), Text: "Nova análise agendada"})
		}
		if err := s.Put(core.ReevaluationKind, re.ID, re); err != nil {
			t.Fatal(err)
		}
	}
	code, body := req(t, ts, "GET", "/coordinator", "admin", "", nil)
	var page struct {
		Reevaluations []reevalView `json:"reevaluations"`
		Total         int          `json:"reevaluations_total"`
		Truncated     bool         `json:"reevaluations_truncated"`
	}
	if err := json.Unmarshal([]byte(body), &page); code != 200 || err != nil || len(page.Reevaluations) != reevalViewMax || page.Total != reevalViewMax+2 || !page.Truncated {
		t.Fatal(code, body)
	}
	for _, v := range page.Reevaluations {
		if v.Event == "" || v.Processed != 80 || v.Opened != 70 || v.ResultsTotal != 70 || !v.ResultsTruncated || v.Legacy || len(v.Results) != store.ReevaluationResults || v.Results[0].Title != d.Title || v.Results[0].Ref != d.Ref || v.StatusLabel != "Varredura na fila" {
			t.Fatalf("progress or cut lost: %+v", v)
		}
	}
	for _, private := range []string{"private-kind", "private-source", "private-version", "private-candidate", `"cursor"`, `"boundary"`, `"event_boundary"`} {
		if strings.Contains(body, private) {
			t.Fatalf("private scan metadata reached API: %s", private)
		}
	}
	if code, _ := req(t, ts, "GET", "/coordinator", "viewer", "", nil); code != 403 {
		t.Fatal("reevaluation history bypassed coordinator permission", code)
	}
	legacy := core.Reevaluation{ID: core.ID(), Event: core.ReevalPolicy, Status: core.ReevalDone, CreatedAt: core.Now(), Results: []core.ReevalResult{}}
	for i := 0; i < store.ReevaluationResults+3; i++ {
		legacy.Results = append(legacy.Results, core.ReevalResult{DemandID: d.ID, Acted: true, Text: "Resultado do mecanismo anterior"})
	}
	if err := s.Put(core.ReevaluationKind, legacy.ID, legacy); err != nil {
		t.Fatal(err)
	}
	views, total, err := (&Server{Store: s}).reevaluationViews()
	if err != nil || total != reevalViewMax+3 || len(views) != reevalViewMax || !views[0].Legacy || !views[0].ResultsTruncated || views[0].ResultsTotal != len(legacy.Results) || len(views[0].Results) != store.ReevaluationResults || views[0].Opened != 0 {
		t.Fatalf("legacy results lost or described as new analyses: total=%d err=%v views=%+v", total, err, views)
	}
}

func TestInvalidatedDiagnosisIsHistoryWithoutActions(t *testing.T) {
	ts, s := apiFixture(t)
	d, old := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	previous := old
	previous.ID, previous.CreatedAt = core.ID(), "2026-01-01T00:00:00Z"
	s.Put(core.CoordinationKind, previous.ID, previous)
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	fact := core.Reevaluation{ID: core.ID(), Event: core.ReevalProof, Text: "Uma prova nova foi concluída.", Status: core.ReevalDone, CreatedAt: core.Now(), Results: []core.ReevalResult{}}
	s.Put(core.ReevaluationKind, fact.ID, fact)
	old.Status, old.InvalidatedBy, old.RunID = core.CoordSuperseded, fact.ID, ""
	s.Put(core.CoordinationKind, old.ID, old)
	obsolete := (&Server{Store: s}).coordinationView(old, d)
	if obsolete.State != "superseded" || obsolete.Title != "Diagnóstico obsoleto" || obsolete.Recommended != "" || obsolete.Mark != nil || obsolete.Authorizable || obsolete.Permission != "" || !strings.Contains(obsolete.Note, "Uma prova nova") {
		t.Fatalf("obsolete advice still actionable: %+v", obsolete)
	}
	newer := core.CoordinationDoc{ID: core.ID(), DemandID: d.ID, StopEventID: old.StopEventID, Situation: old.Situation, StopKind: old.StopKind,
		Status: core.CoordQueued, Reevaluation: fact.ID, CreatedAt: core.Now()}
	s.Put(core.CoordinationKind, newer.ID, newer)
	rows := recentRows(t, ts)
	if len(rows) != 3 {
		t.Fatalf("invalidated diagnosis without a run disappeared from history: %+v", rows)
	}
	for _, row := range rows {
		if row.Menu != nil {
			t.Fatalf("history or pending analysis offered actions: %+v", row)
		}
		switch row.ID {
		case old.ID:
			if row.State != "handled" || row.StateLabel != "Obsoleta" || row.Recommendation != "Diagnóstico obsoleto" || !strings.Contains(row.Decided, "não pode ser aplicada") || !strings.Contains(row.Reevaluated, fact.Text[:len(fact.Text)-1]) {
				t.Fatalf("obsolete diagnosis not identified: %+v", row)
			}
		case newer.ID:
			if row.State != "progress" || !strings.Contains(row.Reevaluated, "Nova análise depois de:") {
				t.Fatalf("new analysis not identified: %+v", row)
			}
		}
	}
	code, body := req(t, ts, "GET", "/demands/"+d.ID+"/coordination", "viewer", "", nil)
	var detail struct{ Coordination *coordinationView }
	if err := json.Unmarshal([]byte(body), &detail); code != 200 || err != nil || detail.Coordination == nil || detail.Coordination.State != "preparing" || detail.Coordination.Title != "Nova análise da parada" || !strings.Contains(detail.Coordination.Note, "Uma prova nova") || detail.Coordination.Recommended != "" || detail.Coordination.Authorizable {
		t.Fatal(code, body)
	}
	_, body = req(t, ts, "GET", "/board", "viewer", "", nil)
	if card := boardCardOf(t, body, d.ID); card["recommendation"] != nil {
		t.Fatalf("old recommendation still on board: %v", card)
	}
	if code, body := req(t, ts, "GET", "/policies/form?coordination="+old.ID, "admin", "", nil); code != 409 || !strings.Contains(body, "diagnóstico obsoleto") {
		t.Fatal(code, body)
	}
	if code, body := req(t, ts, "POST", "/demands/"+d.ID+"/coordination/accept", "admin", core.JSON(map[string]string{"coordination_id": old.ID}), nil); code != 409 {
		t.Fatal("obsolete recommendation accepted", code, body)
	}
	var saved core.Demand
	if s.Get("demand", d.ID, &saved); saved.Status != "failed" || saved.Product.StageTimeoutMinutes != d.Product.StageTimeoutMinutes {
		t.Fatal("reading the new fact changed the demand", saved.Status, saved.Product.StageTimeoutMinutes)
	}
}

func TestClaimedRecommendationShowsAttemptWithoutOfferingAnotherAction(t *testing.T) {
	ts, s := apiFixture(t)
	d, c := stoppedWithCoordination(t, s, core.CoordAction{Action: core.ActApplyLimits})
	if code, body := req(t, ts, "PUT", "/coordinator", "admin", `{"mode":"shadow"}`, nil); code != 200 {
		t.Fatal(code, body)
	}
	c.ActionClaim, c.ActionStartedAt = "private-action-claim", core.Now()
	c.Autonomy = &core.Autonomy{Status: core.AutonomySkipped, Reason: "a ação foi interrompida"}
	for _, tc := range []struct {
		name, finished, state, label, note string
		outcome                            *core.CoordinationOutcome
	}{
		{name: "started", state: "progress", label: "Ação iniciada", note: "Ação iniciada. Aguarde o resultado"},
		{name: "finished without outcome", finished: core.Now(), state: "handled", label: "Ação já iniciada", note: "sem resultado de decisão registrado"},
		{name: "recorded outcome", finished: core.Now(), state: "handled", label: "Decidida", note: "Confira o resultado registrado", outcome: &core.CoordinationOutcome{DecidedBy: "Ana", Action: core.CoordAction{Action: core.ActApplyLimits}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c.ActionFinishedAt, c.Outcome = tc.finished, tc.outcome
			if err := s.Put(core.CoordinationKind, c.ID, c); err != nil {
				t.Fatal(err)
			}
			rows := recentRows(t, ts)
			if len(rows) != 1 || rows[0].Menu != nil || rows[0].State != tc.state || rows[0].StateLabel != tc.label {
				t.Fatalf("claimed action still offered or misleading: %+v", rows)
			}
			if tc.outcome == nil && (!strings.Contains(rows[0].Decided, tc.note) || strings.Contains(rows[0].Decided, "aplicou")) {
				t.Fatalf("attempt described as successful: %+v", rows[0])
			}
			code, body := req(t, ts, "GET", "/demands/"+d.ID+"/coordination", "viewer", "", nil)
			var detail struct{ Coordination *coordinationView }
			if err := json.Unmarshal([]byte(body), &detail); code != 200 || err != nil || detail.Coordination == nil {
				t.Fatal(code, body)
			}
			v := detail.Coordination
			if !strings.Contains(v.ActionNote, tc.note) || v.Authorizable || v.Permission != "" || v.Mark != nil || v.Autonomy != "" || v.Effect != "" {
				t.Fatalf("claimed advice still actionable: %+v", v)
			}
			if tc.outcome == nil && v.Outcome != "" || tc.outcome != nil && !strings.Contains(v.Outcome, "Ana aplicou os limites") {
				t.Fatalf("outcome not preserved accurately: %+v", v)
			}
			for _, private := range []string{c.ActionClaim, `"action_claim"`, `"action_started_at"`, `"action_finished_at"`} {
				if strings.Contains(body, private) {
					t.Fatalf("internal claim metadata reached API: %s", private)
				}
			}
			_, body = req(t, ts, "GET", "/board", "viewer", "", nil)
			if card := boardCardOf(t, body, d.ID); card["recommendation"] != nil {
				t.Fatalf("board suggests claimed action: %v", card)
			}
			if code, body := req(t, ts, "GET", "/policies/form?coordination="+c.ID, "admin", "", nil); code != 409 {
				t.Fatal("claimed action offered by policy form", code, body)
			}
		})
	}
}
