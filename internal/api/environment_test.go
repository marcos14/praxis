package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// A demand whose stage waits for the test environment of its product (decision 86) is among the
// waits that resolve by themselves, with the moment of the next check; once that moment came,
// it is a demand of the queue like any other.
func TestBoardSaysWhenTheEnvironmentIsCheckedAgain(t *testing.T) {
	ts, s := apiFixture(t)
	p := createProduct(t, ts)
	s.Put("agent", "a1", core.Agent{ID: "a1", Name: "Conta a1", Harness: "claude", Enabled: true, CredentialID: "ref", Roles: core.AgentStages})
	soon := time.Now().Add(7 * time.Minute).Truncate(time.Second)
	d := core.Demand{ID: "d1", ProductID: p.ID, Product: p, Stage: core.Testing, Status: "queued", CreatedAt: core.Now(),
		EnvironmentWait: &core.EnvironmentWait{Attempts: 2, Since: core.Now(), Until: soon.UTC().Format(time.RFC3339Nano), Reason: "ambiente de teste do produto indisponível: o comando de conferência terminou com código 3; o agente não foi iniciado"}}
	s.Put("demand", d.ID, d)
	c := card(getBoard(t, ts, "viewer"), "d1")
	if c.Attention != nil || c.Wait != core.EnvironmentWaitText(soon, time.Now()) || c.WaitUntil != soon.UTC().Format(time.RFC3339) || c.WaitKind != "environment" || !strings.HasPrefix(c.Wait, "Aguardando o ambiente de teste até ") {
		t.Fatalf("%+v", c)
	}
	d.EnvironmentWait.Until = time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
	s.Put("demand", d.ID, d)
	if c = card(getBoard(t, ts, "viewer"), "d1"); c.Wait != "" || c.WaitKind != "" {
		t.Fatalf("a check whose moment came still shown as a wait: %+v", c)
	}
}

// The check of the environment is part of the registration of the product: saved, normalized
// and returned, and refused out of its limits.
func TestProductKeepsItsEnvironmentCheck(t *testing.T) {
	ts, _ := apiFixture(t)
	var in map[string]any
	json.Unmarshal([]byte(productJSON()), &in)
	in["environment_check"] = "  python tools/conferir_base.py --rapido  "
	code, body := req(t, ts, "POST", "/products", "admin", core.JSON(in), nil)
	var p core.Product
	json.Unmarshal([]byte(body), &p)
	if code != 200 || p.EnvironmentCheck != "python tools/conferir_base.py --rapido" || p.EnvironmentCheckSeconds != core.DefaultEnvironmentCheckSeconds {
		t.Fatal(code, body)
	}
	in["environment_check_seconds"] = 2
	if code, body = req(t, ts, "PUT", "/products/"+p.ID, "admin", core.JSON(in), nil); code != 400 || !strings.Contains(body, "tempo da conferência do ambiente") {
		t.Fatal(code, body)
	}
	in["environment_check_seconds"] = 45
	if code, body = req(t, ts, "PUT", "/products/"+p.ID, "admin", core.JSON(in), nil); code != 200 || !strings.Contains(body, `"environment_check_seconds":45`) {
		t.Fatal(code, body)
	}
}
