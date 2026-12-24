package runner

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

// The deep triage (decision 114) takes the rule of the databases from the same text of the analysis.
// These digests are of the texts before it: what the stages receive did not change, for a product
// without the deep triage, with a demand of a card triaged as in decision 36.
func TestStagesReceiveTheTextOfBeforeTheDeepTriage(t *testing.T) {
	profiles := []core.DatabaseProfile{{ID: "cenario", Name: "CENARIO50"}}
	d := core.Demand{Title: "Filtrar pedidos", Description: "Na base OUTRA_01.", Kind: core.Improvement,
		DatabaseSelection: &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50", Origin: core.SelectionFromDefault},
		Triage:            &core.TriageOrigin{IntakeID: "i1", ApprovedBy: "Bia", Result: &core.TriageResult{Summary: "Pede um filtro.", Score: 60, Alternative: core.Alternative{Exists: core.AlternativeNo}, Grades: []core.Grade{{Name: "Impacto", Grade: 4, Reason: "Todo dia."}}}}}
	all := map[core.Stage]string{}
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review} {
		d.Stage = stage
		text := Prompt(d, stage, &core.Report{Plan: []string{"x"}})
		for _, catalog := range [][]core.DatabaseProfile{profiles, nil} {
			for _, outside := range []bool{false, true} {
				text += PrerequisiteSection(d, catalog, outside)
			}
		}
		all[stage] = fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	}
	for stage, want := range map[core.Stage]string{
		core.Analysis:    "b2305a2e3fafe17874307ec817fc232a91e20b06a99c758f2098f8509c020618",
		core.Development: "5ce4d786ef5bcd3d8bce51ac5d612992d2610503a5d68d928e0e6ed7daa97d96",
		core.Testing:     "f03f28947a5accc316fb690efb36261deeb50b6974e527187bd5ee3730773a10",
		core.Review:      "5ed95274f87a55a29b1e201403c78e632e539ec9b7af8f6099a52dd877426b71",
	} {
		if all[stage] != want {
			t.Errorf("%s: %s", stage, all[stage])
		}
	}
}
