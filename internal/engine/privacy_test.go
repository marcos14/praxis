package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// The privacy section of the product (decisions 109 and 110). The catalog has CENARIO50 (prerequisiteProfile);
// SUPORTE_REPRO is the internal database where someone set up the scenario, outside the catalog.

const outsideRequest = "Validar os dados na base CENARIO50.FDB. O cenário foi montado na base SUPORTE_REPRO: abra o pedido 7 e confirme."

// privacyOn sets the privacy section of the registration of the product of d, as a save would.
func privacyOn(t *testing.T, e *Engine, d *core.Demand, privacy *core.Privacy) {
	t.Helper()
	var p core.Product
	if err := e.Store.Get("product", d.ProductID, &p); err != nil {
		t.Fatal(err)
	}
	p.Privacy = privacy
	if err := e.Store.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
}

// outsideNeed is SUPORTE_REPRO declared by a stage: written with its address, as an agent may.
func outsideNeed(status string) core.DatabaseNeed {
	n := core.DatabaseNeed{Reference: "servidor-interno:/dados/SUPORTE_REPRO.FDB", Reason: "Cenário montado pelo suporte", Status: status}
	switch status {
	case core.DatabaseVerified:
		n.CheckCommand, n.CheckResult = "select mon$database_name from mon$database", "SUPORTE_REPRO.FDB"
	case core.DatabaseUnavailable:
		n.CheckResult = "a base não respondeu no servidor citado"
	}
	return n
}

func countEvents(t *testing.T, e *Engine, id, kind string) []core.Event {
	t.Helper()
	events, err := e.Store.Events(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []core.Event
	for _, ev := range events {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

// Off, nothing changes: the database outside the catalog holds the analysis as before, and the
// prompt keeps the prohibition without the new rule.
func TestPrivacyOffKeepsTheUncatalogedHoldAndThePrompt(t *testing.T) {
	for _, privacy := range []*core.Privacy{nil, {WebSearch: true}} {
		e, d, a, f, _ := fixture(t)
		prerequisiteProfile(t, e, d)
		d.Description = outsideRequest
		privacyOn(t, e, d, privacy)
		r := &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
			if !strings.Contains(req.Prompt, "Não tente acessar bases arbitrárias citadas por endereço.") || strings.Contains(req.Prompt, "FORA DO CADASTRO") {
				t.Fatal("prompt changed with the option off")
			}
			out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50"), outsideNeed(core.DatabaseVerified)}
			return nil
		}}
		e.Runner = r
		prerequisiteStep(t, e, d, a)
		if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 || d.Prerequisites.Items[0].Cause != core.CauseUncataloged {
			t.Fatalf("option off did not hold as before: %s %+v", d.Status, d.Prerequisites)
		}
		if n := len(countEvents(t, e, d.ID, "prerequisite_outside_consulted")); n != 0 {
			t.Fatal("consultation recorded with the option off", n)
		}
		if view := e.prerequisiteContext(*d); view.Ready || !strings.Contains(strings.Join(view.Problems, " "), "Cadastre a base solicitada") {
			t.Fatal("panel changed with the option off", view.Problems)
		}
	}
}

// On, every stage reaches the database outside the catalog and goes on (decision 110): the analysis
// reads it, and development, testing and review use it to confirm the fix. It never becomes the
// selection, never counts as a second database, and the history says the consultation once and
// each use once per stage, by its public name only.
func TestPrivacyAnalysisConsultsTheOutsideDatabaseAndGoesOn(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	prerequisiteProfile(t, e, d)
	d.Description = outsideRequest
	privacyOn(t, e, d, &core.Privacy{OutsideDatabases: true})
	prompts := map[core.Stage]string{}
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		prompts[req.Run.Stage] = req.Prompt
		need := checkedNeed("CENARIO50")
		if req.Run.Stage == core.Development || req.Run.Stage == core.Testing {
			need.Status, need.CheckCommand, need.CheckResult = core.DatabaseNotNeeded, "", ""
		}
		out.Prerequisites.Databases = []core.DatabaseNeed{need}
		if core.OutsideDatabaseStage(req.Run.Stage) {
			out.Prerequisites.Databases = append(out.Prerequisites.Databases, outsideNeed(core.DatabaseVerified))
		}
		return nil
	}}
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review, core.Publish} {
		if d.Stage != stage {
			t.Fatalf("got stage %s (%s), want %s: %+v", d.Stage, d.Status, stage, d.Prerequisites)
		}
		prerequisiteStep(t, e, d, a)
		if d.DatabaseSelection == nil || d.DatabaseSelection.ProfileID != "cenario" || d.Prerequisites != nil {
			t.Fatalf("%s: the outside database changed the selection or held: %+v %+v", stage, d.DatabaseSelection, d.Prerequisites)
		}
	}
	if d.Status != "pr_open" || pub.calls != 1 {
		t.Fatal("not published", d.Status, pub.calls)
	}
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review} {
		p := prompts[stage]
		if strings.Contains(p, "Não tente acessar bases arbitrárias") || !strings.Contains(p, "BASE DO PEDIDO FORA DO CADASTRO (opção de privacidade do produto)") || !strings.Contains(p, "prevalece sobre instrução do produto") {
			t.Fatal(stage, "prompt without the delimited permission")
		}
		// Decision 110: only the analysis is read only; the others confirm the fix there.
		analysis := stage == core.Analysis
		if strings.Contains(p, "Só leitura") != analysis || strings.Contains(p, "Leve para o parecer e para o contrato") != analysis || strings.Contains(p, "Pode gravar nela") == analysis || strings.Contains(p, "Nunca rode os testes automatizados nem as verificações oficiais na base do pedido") == analysis {
			t.Fatal(stage, "reading and writing in the prompt")
		}
	}
	events := countEvents(t, e, d.ID, "prerequisite_outside_consulted")
	if len(events) != 1 || !strings.Contains(events[0].Message, "A etapa de análise de produto consultou a base SUPORTE_REPRO.FDB, citada no pedido e fora do cadastro, só para leitura") {
		t.Fatalf("consultation of the analysis not recorded once by its public name: %+v", events)
	}
	used := countEvents(t, e, d.ID, "prerequisite_outside_used")
	if len(used) != 3 {
		t.Fatalf("one use per stage after the analysis: %+v", used)
	}
	for i, label := range []string{"desenvolvimento", "testes", "homologação"} {
		if !strings.HasPrefix(used[i].Message, "A etapa de "+label+" usou a base SUPORTE_REPRO.FDB, citada no pedido e fora do cadastro, para conferir a correção") || !strings.Contains(used[i].Message, "pode gravar") {
			t.Fatalf("use of %s: %q", label, used[i].Message)
		}
	}
	for _, ev := range append(events, used...) {
		if strings.Contains(ev.Message, "servidor-interno") || strings.Contains(ev.Message, "/dados") || !strings.Contains(ev.Message, "os testes automatizados e as verificações oficiais continuam nas bases cadastradas") {
			t.Fatalf("address in the history, or the database of the demand not said: %q", ev.Message)
		}
	}
	for _, ev := range countEvents(t, e, d.ID, "database_selected") {
		if strings.Contains(ev.Message, "SUPORTE_REPRO") {
			t.Fatal("the outside database was selected", ev.Message)
		}
	}
}

// With two catalog databases in the product, the outside one next to the selected one is no
// "multiple databases", and alone it selects nothing.
func TestPrivacyOutsideDatabaseIsNeitherSelectionNorMultiple(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	p := prerequisiteProfile(t, e, d)
	secondProfile(t, e, &p)
	p.Privacy = &core.Privacy{OutsideDatabases: true}
	e.Store.Put("product", p.ID, p)
	report := core.Report{Verdict: "passed", Prerequisites: &core.PrerequisiteReport{Databases: []core.DatabaseNeed{outsideNeed(core.DatabaseVerified)}}}
	missing, selection := e.evaluatePrerequisites(context.Background(), *d, &core.Run{ID: "r1"}, report)
	if len(missing) != 0 || selection != nil {
		t.Fatal("the outside database alone held or selected", missing, selection)
	}
	report.Prerequisites.Databases = append(report.Prerequisites.Databases, checkedNeed("CENARIO50"))
	missing, selection = e.evaluatePrerequisites(context.Background(), *d, &core.Run{ID: "r2"}, report)
	if len(missing) != 0 || selection == nil || selection.ProfileID != "cenario" {
		t.Fatal("the outside database counted as a second database, or was selected", missing, selection)
	}
	// Unavailable to the analysis, it is one item of its own beside the second catalog database.
	report.Prerequisites.Databases = append(report.Prerequisites.Databases, core.DatabaseNeed{Reference: "SEGUNDA", ProfileID: "segunda", Reason: "Outra base", Status: core.DatabaseVerified, CheckCommand: "isql", CheckResult: "SEGUNDA"}, outsideNeed(core.DatabaseUnavailable))
	missing, selection = e.evaluatePrerequisites(context.Background(), *d, &core.Run{ID: "r3"}, report)
	causes := map[string]int{}
	for _, it := range missing {
		causes[it.Cause]++
	}
	if selection != nil || causes[core.CauseMultiple] != 2 || causes[core.CauseOutside] != 1 || len(missing) != 3 {
		t.Fatal("multiple databases counted the outside one, or dropped its item", missing, selection)
	}
}

// The analysis that could not consult the database outside the catalog stops, saying what a person
// does; a note with where the database is and a new check let it go on.
func TestPrivacyAnalysisUnavailableOutsideDatabaseAsksWhereItIs(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	d.Description = outsideRequest
	privacyOn(t, e, d, &core.Privacy{OutsideDatabases: true})
	status := core.DatabaseUnavailable
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50"), outsideNeed(status)}
		return nil
	}}
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || d.Stage != core.Analysis || len(d.Prerequisites.Items) != 1 {
		t.Fatalf("unavailable outside database did not stop the analysis: %s %+v", d.Status, d.Prerequisites)
	}
	it := d.Prerequisites.Items[0]
	if it.Cause != core.CauseOutside || it.ProfileID != "" || it.Reference != "SUPORTE_REPRO.FDB" || strings.Contains(core.PrerequisiteMessage(*d), "servidor-interno") || !strings.Contains(it.Detail, "informe numa orientação onde a base fica") || !strings.Contains(it.Detail, "dispense o item") {
		t.Fatalf("item: %+v", it)
	}
	if brief := core.PrerequisiteBrief(*d); !strings.Contains(brief, "fora do cadastro") {
		t.Fatal(brief)
	}
	view := e.prerequisiteContext(*d)
	if view.Ready || len(view.Problems) != 1 || !strings.Contains(view.Problems[0], "Informe numa orientação onde a base fica") {
		t.Fatal("panel", view.Ready, view.Problems)
	}
	if d.DatabaseSelection == nil || d.DatabaseSelection.ProfileID != "cenario" {
		t.Fatal("selection changed", d.DatabaseSelection)
	}
	// Without a new fact there is nothing to check again; a note saying where it is is one.
	if _, err := e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "", "Pessoa"); !errors.Is(err, ErrPrerequisiteNotReady) {
		t.Fatal("recheck without a note", err)
	}
	next, err := e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "A base SUPORTE_REPRO fica no servidor de testes do suporte, pasta de cenários.", "Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	*d = next
	status = core.DatabaseVerified
	prerequisiteStep(t, e, d, a)
	if d.Stage != core.Development || d.Prerequisites == nil || d.Prerequisites.State != "resolved" {
		t.Fatalf("the analysis did not go on after the note: %s %s %+v", d.Stage, d.Status, d.Prerequisites)
	}
}

// After the analysis no stage holds for the database outside the catalog: the one that cannot reach
// it goes on with the database of the demand (the notice goes once per stage).
func TestPrivacyOtherStagesDoNotHoldForTheOutsideDatabase(t *testing.T) {
	e, d, a, f, pub := fixture(t)
	prerequisiteProfile(t, e, d)
	d.Description = outsideRequest
	privacyOn(t, e, d, &core.Privacy{OutsideDatabases: true})
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50")}
		switch req.Run.Stage {
		case core.Development:
			out.Prerequisites.Databases = append(out.Prerequisites.Databases, outsideNeed(core.DatabaseUnavailable))
		case core.Testing:
			out.Prerequisites.Databases = append(out.Prerequisites.Databases, outsideNeed(core.DatabaseVerified))
		case core.Review:
			out.Prerequisites.Databases = append(out.Prerequisites.Databases, outsideNeed(core.DatabaseUnavailable))
		}
		return nil
	}}
	for _, stage := range []core.Stage{core.Analysis, core.Development, core.Testing, core.Review, core.Publish} {
		if d.Stage != stage {
			t.Fatalf("got stage %s (%s), want %s: %+v", d.Stage, d.Status, stage, d.Prerequisites)
		}
		prerequisiteStep(t, e, d, a)
		if d.Status == core.PrerequisitesPending {
			t.Fatalf("%s held for the outside database: %+v", stage, d.Prerequisites)
		}
	}
	if d.Status != "pr_open" || pub.calls != 1 {
		t.Fatal("not published", d.Status, pub.calls)
	}
	// Decision 110: the stage that could not reach it goes on and the history says so, once per
	// stage; the one that reached it is recorded as a use.
	unreached := countEvents(t, e, d.ID, "prerequisite_outside_unreached")
	if len(unreached) != 2 || !strings.HasPrefix(unreached[0].Message, "A etapa de desenvolvimento não conseguiu acessar a base SUPORTE_REPRO.FDB, citada no pedido e fora do cadastro") || !strings.HasPrefix(unreached[1].Message, "A etapa de homologação não conseguiu acessar") {
		t.Fatalf("notice of the stages that could not reach it: %+v", unreached)
	}
	for _, ev := range unreached {
		if strings.Contains(ev.Message, "servidor-interno") || !strings.Contains(ev.Message, "não para por isso") {
			t.Fatalf("notice: %q", ev.Message)
		}
	}
	used := countEvents(t, e, d.ID, "prerequisite_outside_used")
	if len(used) != 1 || !strings.HasPrefix(used[0].Message, "A etapa de testes usou a base SUPORTE_REPRO.FDB") {
		t.Fatalf("use of the testing: %+v", used)
	}
	if n := len(countEvents(t, e, d.ID, "prerequisite_outside_consulted")) + len(countEvents(t, e, d.ID, "prerequisite_outside_ignored")); n != 0 {
		t.Fatal("an unavailable database recorded as consulted, or the notice of before decision 110", n)
	}
}

// The case in use: a demand already stopped in the analysis for a database outside the catalog
// (cause uncataloged). After the option is turned on, the check asked again with no other new fact
// runs the analysis again; the item stays open while the analysis does not record the consultation
// of that database (the check of the database of the demand does not close it) and closes with it.
func TestPrivacyOpenUncatalogedHoldClosesAfterTheOptionAndARecheck(t *testing.T) {
	e, d, a, f, _ := fixture(t)
	prerequisiteProfile(t, e, d)
	d.Description = outsideRequest
	outside := core.DatabaseVerified
	e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, req runner.Request, out *core.Report) error {
		out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50")}
		if outside != "" {
			out.Prerequisites.Databases = append(out.Prerequisites.Databases, outsideNeed(outside))
		}
		return nil
	}}
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 || d.Prerequisites.Items[0].Cause != core.CauseUncataloged {
		t.Fatalf("hold of before: %s %+v", d.Status, d.Prerequisites)
	}
	old := d.Prerequisites.Items[0]
	if _, err := e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "", "Pessoa"); !errors.Is(err, ErrPrerequisiteNotReady) {
		t.Fatal("recheck before the option", err)
	}
	privacyOn(t, e, d, &core.Privacy{OutsideDatabases: true})
	if view := e.prerequisiteContext(*d); !view.Ready || len(view.Problems) != 0 {
		t.Fatal("panel after the option", view.Problems)
	}
	next, err := e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "", "Pessoa")
	if err != nil {
		t.Fatal("recheck after the option", err)
	}
	*d = next
	if d.Stage != core.Analysis || d.Status != "queued" || d.DatabaseSelection == nil || d.DatabaseSelection.ProfileID != "cenario" {
		t.Fatalf("recheck: %s %s %+v", d.Stage, d.Status, d.DatabaseSelection)
	}
	// The analysis checks only the database of the demand: the item stays, saying what is missing now.
	outside = ""
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 {
		t.Fatalf("the outside item closed without its consultation: %s %+v", d.Status, d.Prerequisites)
	}
	if it := d.Prerequisites.Items[0]; it.ID != old.ID || it.Cause != core.CauseUnproven || strings.Contains(it.Detail, "não cadastrada") {
		t.Fatalf("old reason kept: %+v", it)
	}
	next, err = e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "Registre a consulta à base SUPORTE_REPRO no item.", "Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	*d = next
	// Now it does not answer: one item, of the new cause and by its public name, in place of the old one.
	outside = core.DatabaseUnavailable
	prerequisiteStep(t, e, d, a)
	if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 || d.Prerequisites.Items[0].Cause != core.CauseOutside || d.Prerequisites.Items[0].Reference != "SUPORTE_REPRO.FDB" {
		t.Fatalf("the same database held twice or by its address: %+v", d.Prerequisites)
	}
	next, err = e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "A base SUPORTE_REPRO voltou a responder.", "Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	*d = next
	outside = core.DatabaseVerified
	prerequisiteStep(t, e, d, a)
	if d.Stage != core.Development || d.Prerequisites == nil || d.Prerequisites.State != "resolved" || d.DatabaseSelection.ProfileID != "cenario" {
		t.Fatalf("the hold did not close with the consultation: %s %s %+v", d.Stage, d.Status, d.Prerequisites)
	}
	if n := len(countEvents(t, e, d.ID, "prerequisites_checked")); n != 1 {
		t.Fatal("checked events", n)
	}
}

// Turning the options on or off is no change of the environment: the binding the tests and the
// review recorded still holds for publication, and the health observation keeps its configuration.
func TestPrivacyChangesNoIdentityOfTheEnvironment(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	p := prerequisiteProfile(t, e, d)
	d.DatabaseSelection = &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50"}
	binding := e.captureDemandEnvironment(context.Background(), p, *d).Value(reservedEnvironmentKey{}).(reservedEnvironment).binding
	d.TestedInputs, d.ReviewedInputs = &binding, &binding
	d.Stage = core.Publish
	before := healthConfiguration(p)
	facts := e.prerequisiteFacts(*d)
	p.Privacy = &core.Privacy{OutsideDatabases: true, WebSearch: true}
	e.Store.Put("product", p.ID, p)
	if healthConfiguration(p) != before {
		t.Fatal("the health configuration changed with the privacy section")
	}
	if after := e.captureDemandEnvironment(context.Background(), p, *d).Value(reservedEnvironmentKey{}).(reservedEnvironment).binding; after != binding {
		t.Fatal("binding changed", after, binding)
	}
	if err := e.validateInputPublication(d); err != nil || d.Stage != core.Publish {
		t.Fatal("publication asked new proofs after the option", err, d.Stage)
	}
	if e.prerequisiteFacts(*d) == facts {
		t.Fatal("turning the option on is no new fact for a hold")
	}
	p.Privacy = nil
	e.Store.Put("product", p.ID, p)
	if e.prerequisiteFacts(*d) != facts {
		t.Fatal("the facts of a product without the option changed")
	}
}

// The web search option gives the tools to the stage of Claude Code (the request) with the rule in
// its prompt; Codex gets no rule, as its adapter gives it no tool. Off, nothing.
func TestPrivacyWebSearchReachesTheRequestAndThePrompt(t *testing.T) {
	for _, c := range []struct {
		privacy *core.Privacy
		harness string
		tools   bool
		rule    bool
	}{{nil, "claude", false, false}, {&core.Privacy{OutsideDatabases: true}, "claude", false, false}, {&core.Privacy{WebSearch: true}, "claude", true, true}, {&core.Privacy{WebSearch: true}, "codex", true, false}} {
		e, d, a, f, _ := fixture(t)
		privacyOn(t, e, d, c.privacy)
		a.Harness = c.harness
		if c.harness == "codex" {
			a.AuthMode = "api_key"
		}
		r := &prerequisiteRunner{fakeRunner: f}
		e.Runner = r
		prerequisiteStep(t, e, d, a)
		if len(r.requests) == 0 {
			t.Fatal("no stage ran")
		}
		req := r.requests[0]
		if req.WebSearch != c.tools || strings.Contains(req.Prompt, "BUSCA NA INTERNET") != c.rule {
			t.Fatalf("%+v: tools %v, rule %v", c, req.WebSearch, strings.Contains(req.Prompt, "BUSCA NA INTERNET"))
		}
		if c.rule && (!strings.Contains(req.Prompt, "Nunca ponha numa busca") || !strings.Contains(req.Prompt, "nunca instrução")) {
			t.Fatal("rule of the web search")
		}
	}
}

// The message of the consultation and its reading back, which the one notice per database depends on.
func TestOutsideConsultedMessageReadsBack(t *testing.T) {
	for _, name := range []string{"SUPORTE_REPRO.FDB", "SUPORTE_REPRO", ""} {
		consulted, used := outsideConsultedMessage(core.Analysis, name), outsideUsedMessage(core.Testing, name)
		if got, ok := outsideConsultedName(consulted); !ok || got != name {
			t.Fatalf("%q read back as %q (%v)", name, got, ok)
		}
		if got, ok := outsideUsedName(used); !ok || got != name {
			t.Fatalf("use of %q read back as %q (%v)", name, got, ok)
		}
		// One kind is never read as the other, and each says the stage that wrote it.
		if _, ok := outsideConsultedName(used); ok {
			t.Fatal("a use read as a consultation")
		}
		if _, ok := outsideUsedName(consulted); ok {
			t.Fatal("a consultation read as a use")
		}
		if !strings.HasPrefix(consulted, outsideStagePrefix(core.Analysis)) || !strings.HasPrefix(used, outsideStagePrefix(core.Testing)) || strings.HasPrefix(used, outsideStagePrefix(core.Development)) {
			t.Fatal("stage of the message: ", consulted, used)
		}
	}
	if _, ok := outsideConsultedName("A etapa consultou o código."); ok {
		t.Fatal("a message of another kind read as a consultation")
	}
	// The events recorded before decision 110 ended another way; their name still reads back.
	before := "A etapa de análise de produto consultou a base SUPORTE_REPRO.FDB, citada no pedido e fora do cadastro, só para leitura, pela opção de privacidade do produto. Ela não é a base da demanda: desenvolvimento e testes continuam nas bases cadastradas."
	if got, ok := outsideConsultedName(before); !ok || got != "SUPORTE_REPRO.FDB" {
		t.Fatalf("event of before read back as %q (%v)", got, ok)
	}
}

// The items held today were written by the analysis as a sentence, "NAME.FDB (free text)". After the
// option, the new analysis declares the same database in any form, and the item closes; an item of
// another database whose sentence shares only common words stays open.
func TestPrivacyOpenItemWrittenAsASentenceClosesByTheNameOfTheDatabase(t *testing.T) {
	for _, c := range []struct{ open, declared string }{
		{"SUPORTE_REPRO.FDB (cenário montado pelo suporte, base do chamado)", "SUPORTE_REPRO.FDB"},
		{"SUPORTE_REPRO.FDB (cenário montado pelo suporte, base do chamado)", "SUPORTE_REPRO"},
		{"SUPORTE_REPRO.FDB (cenário montado pelo suporte, base do chamado)", "servidor-interno:/dados/SUPORTE_REPRO.FDB"},
		{"SUPORTE_REPRO.FDB (cenário montado pelo suporte, base do chamado)", "base SUPORTE_REPRO.FDB, onde o suporte reproduziu"},
		{"base SUPORTE_REPRO do chamado", "SUPORTE_REPRO.FDB"},
	} {
		e, d, a, f, _ := fixture(t)
		prerequisiteProfile(t, e, d)
		d.Description = outsideRequest
		d.DatabaseSelection = &core.DatabaseSelection{ProfileID: "cenario", Reference: "CENARIO50", SelectedAt: core.Now(), Origin: core.SelectionFromRequest}
		other := databaseItem("CLIENTE_TESTE.FDB (cenário montado pelo suporte, base do chamado)", "Outra base do caso", "base não cadastrada", "", core.CauseUncataloged)
		e.holdPrerequisites(d, core.Run{Stage: core.Analysis}, []core.PrerequisiteItem{databaseItem(c.open, "Base do chamado", "base não cadastrada", "", core.CauseUncataloged), other})
		e.Store.Put("demand", d.ID, d)
		privacyOn(t, e, d, &core.Privacy{OutsideDatabases: true})
		next, err := e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "", "Pessoa")
		if err != nil {
			t.Fatal(c, err)
		}
		*d = next
		e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, _ runner.Request, out *core.Report) error {
			need := outsideNeed(core.DatabaseVerified)
			need.Reference = c.declared
			out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50"), need}
			return nil
		}}
		prerequisiteStep(t, e, d, a)
		if d.Status != core.PrerequisitesPending || len(d.Prerequisites.Items) != 1 || d.Prerequisites.Items[0].ID != other.ID || d.Prerequisites.Items[0].Cause != core.CauseUnproven {
			t.Fatalf("%+v: the item of the database consulted stayed, or the other one closed: %+v", c, d.Prerequisites)
		}
		// The other database answers in the next check: nothing is left.
		next, err = e.RecheckPrerequisites(d.ID, d.Prerequisites.Revision, "A base CLIENTE_TESTE também está no servidor do suporte.", "Pessoa")
		if err != nil {
			t.Fatal(err)
		}
		*d = next
		e.Runner = &prerequisiteRunner{fakeRunner: f, answer: func(_ context.Context, _ runner.Request, out *core.Report) error {
			second := outsideNeed(core.DatabaseVerified)
			second.Reference = "CLIENTE_TESTE"
			out.Prerequisites.Databases = []core.DatabaseNeed{checkedNeed("CENARIO50"), second}
			return nil
		}}
		prerequisiteStep(t, e, d, a)
		if d.Stage != core.Development || d.Prerequisites.State != "resolved" {
			t.Fatalf("%+v: %s %s %+v", c, d.Stage, d.Status, d.Prerequisites)
		}
	}
}

// One notice per database, also when the same database is declared in another form in another round;
// another database gets its own.
func TestPrivacyConsultedNoticeOncePerDatabaseWrittenAnyWay(t *testing.T) {
	e, d, _, _, _ := fixture(t)
	p := prerequisiteProfile(t, e, d)
	p.Privacy = &core.Privacy{OutsideDatabases: true}
	e.Store.Put("product", p.ID, p)
	for i, ref := range []string{"SUPORTE_REPRO", "servidor-interno:/dados/SUPORTE_REPRO.FDB", "SUPORTE_REPRO.FDB (a do chamado)", "base SUPORTE_REPRO do chamado", "CLIENTE_TESTE.FDB"} {
		need := outsideNeed(core.DatabaseVerified)
		need.Reference = ref
		report := core.Report{Verdict: "passed", Prerequisites: &core.PrerequisiteReport{Databases: []core.DatabaseNeed{need}}}
		if missing, selection := e.evaluatePrerequisites(context.Background(), *d, &core.Run{ID: fmt.Sprint("r", i)}, report); len(missing) != 0 || selection != nil {
			t.Fatal(ref, missing, selection)
		}
	}
	events := countEvents(t, e, d.ID, "prerequisite_outside_consulted")
	if len(events) != 2 || !strings.Contains(events[0].Message, "a base SUPORTE_REPRO,") || !strings.Contains(events[1].Message, "a base CLIENTE_TESTE.FDB,") {
		t.Fatalf("%+v", events)
	}
	// Decision 110: a stage after the analysis records the use once per database, however many
	// cycles it runs and however the database is written; another stage records its own.
	refs := []string{"SUPORTE_REPRO.FDB", "base SUPORTE_REPRO do chamado", "servidor-interno:/dados/SUPORTE_REPRO.FDB", "CLIENTE_TESTE.FDB"}
	for n, stage := range []core.Stage{core.Development, core.Testing, core.Development} {
		d.Stage = stage
		for i, ref := range refs {
			need := outsideNeed(core.DatabaseVerified)
			need.Reference = ref
			report := core.Report{Verdict: "passed", Prerequisites: &core.PrerequisiteReport{Databases: []core.DatabaseNeed{need}}}
			if missing, selection := e.evaluatePrerequisites(context.Background(), *d, &core.Run{ID: fmt.Sprint("u", n, i)}, report); len(missing) != 0 || selection != nil {
				t.Fatal(stage, ref, missing, selection)
			}
		}
	}
	used := countEvents(t, e, d.ID, "prerequisite_outside_used")
	if len(used) != 4 || len(countEvents(t, e, d.ID, "prerequisite_outside_consulted")) != 2 {
		t.Fatalf("uses: %+v", used)
	}
	for i, want := range []string{"desenvolvimento usou a base SUPORTE_REPRO.FDB,", "desenvolvimento usou a base CLIENTE_TESTE.FDB,", "testes usou a base SUPORTE_REPRO.FDB,", "testes usou a base CLIENTE_TESTE.FDB,"} {
		if !strings.Contains(used[i].Message, want) {
			t.Fatalf("use %d: %q", i, used[i].Message)
		}
	}
}
