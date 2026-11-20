package runner

import (
	"github.com/junsoft/orquestrador-harness/internal/core"
	"strings"
	"testing"
)

func TestIndependentContexts(t *testing.T) {
	d := core.Demand{Title: "original request", Description: "original specification", Feedback: []string{"developer correction context"}}
	analysis := &core.Report{Summary: "secret implementation rationale", Plan: []string{"my preferred design"}}
	dev := Prompt(d, core.Development, analysis)
	if !strings.Contains(dev, "secret implementation rationale") {
		t.Fatal("developer missed plan")
	}
	for _, stage := range []core.Stage{core.Testing, core.Review} {
		p := Prompt(d, stage, analysis)
		if !strings.Contains(p, "original specification") {
			t.Fatal("missing original")
		}
		for _, leak := range []string{"secret implementation rationale", "my preferred design", "developer correction context"} {
			if strings.Contains(p, leak) {
				t.Fatal("context leaked", stage, leak)
			}
		}
	}
}
