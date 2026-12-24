package engine

import (
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

func TestFlowMeasuresTheDeepTriages(t *testing.T) {
	from := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	run := func(card string, day, minutes int, status, err string, cost float64) core.Run {
		at := from.AddDate(0, 0, day)
		r := core.Run{DemandID: card, Stage: core.Triage, TriageMode: core.TriageDeep, Status: status, Error: err, StartedAt: at.Format(time.RFC3339Nano), FinishedAt: at.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339Nano)}
		if cost > 0 {
			r.Usage = []core.RunUsage{{Phase: "execution", CostUSD: &cost}}
		}
		return r
	}
	partial := run("b", 1, 90, "passed", "", 0)
	partial.Partial = &core.PartialDelivery{Result: "delivered"}
	// A round with a correction: the reopened conversation informs its cost so far (3), not 2 + 3.
	repaired := run("a", 1, 30, "passed", "", 2)
	more := 3.0
	repaired.Usage = append(repaired.Usage, core.RunUsage{Phase: "repair", Turns: 2, CostUSD: &more})
	in := FlowInput{From: from, To: from.AddDate(0, 0, 7), Intakes: []core.Intake{{ID: "a", ProductID: "p"}, {ID: "b", ProductID: "p"}, {ID: "c", ProductID: "q"}}, Runs: []core.Run{
		run("a", -3, 50, "passed", "", 2), // before the period: only in the life of the card
		repaired, run("a", 2, 10, "failed", "caiu", 1), run("a", 3, 5, "failed", stoppedText("Ana"), 0), partial,
		run("c", 1, 20, "passed", "", 9), run("missing", 1, 20, "passed", "", 9),
		{DemandID: "a", Stage: core.Triage, Status: "passed", StartedAt: from.Format(time.RFC3339Nano), FinishedAt: from.Format(time.RFC3339Nano)}, // decision 36
	}}
	in.Product = "p"
	got := Flow(in).Triage
	if got.Rounds != 4 || got.Failed != 1 || got.Stopped != 1 || got.Partial != 1 || *got.MinutesMedian != 60 || got.CostKnown != 2 || *got.CostUSD != 4 || *got.CostUSDMedian != 3 || got.Cards != 2 || *got.RoundsPerCardMedian != 2.5 || *got.MinutesPerCardMedian != 92.5 {
		t.Fatal(core.JSON(got))
	}
	in.Product = ""
	if got = Flow(in).Triage; got.Cards != 3 || got.Rounds != 5 {
		t.Fatal(core.JSON(got))
	}
	if got = Flow(FlowInput{From: in.From, To: in.To}).Triage; got.Rounds != 0 || got.CostUSD != nil || got.MinutesMedian != nil {
		t.Fatal(core.JSON(got))
	}
}
