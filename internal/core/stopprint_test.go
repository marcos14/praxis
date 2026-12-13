package core

import (
	"regexp"
	"strings"
	"testing"
)

// samePrint and otherPrint compare the prints of two stops.
func samePrint(t *testing.T, name string, a, b StopFacts) StopPrint {
	t.Helper()
	pa, pb := PrintStop(a), PrintStop(b)
	if pa.Hash != pb.Hash {
		t.Fatalf("%s: want the same print\n%q\n%q", name, pa.Key, pb.Key)
	}
	return pa
}

func otherPrint(t *testing.T, name string, a, b StopFacts) {
	t.Helper()
	if pa, pb := PrintStop(a), PrintStop(b); pa.Hash == pb.Hash {
		t.Fatalf("%s: want different prints, both %q", name, pa.Key)
	}
}

// The print of a cause is the same across commits, cycles, durations, ids and dates, and whatever
// the agent wrote; another failing check or another stage is another cause.
func TestStopPrintStableAndDistinct(t *testing.T) {
	stage := func(kind, msg string, st Stage) StopFacts { return StopFacts{Kind: kind, Message: msg, Stage: st} }

	p := samePrint(t, "stage time limit, other minutes",
		stage("error", "limite de tempo da etapa esgotado (120 min)", Review), stage("error", "limite de tempo da etapa esgotado (5 min)", Review))
	if p.Situation != SitStageTimeout || p.Text != "Tempo da etapa esgotado (Homologação)" || !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(p.Hash) {
		t.Fatalf("%+v", p)
	}
	otherPrint(t, "stage time limit, other stage",
		stage("error", "limite de tempo da etapa esgotado (120 min)", Review), stage("error", "limite de tempo da etapa esgotado (120 min)", Testing))

	samePrint(t, "not proven, other free text",
		stage("error", "agente não conseguiu comprovar a entrega: a VM de teste só tem a impressora em PDF e o critério 2 pede a física", Review),
		stage("error", "agente não conseguiu comprovar a entrega: não há impressora térmica no ambiente; testei 14 cenários em 2026-12-11", Review))
	otherPrint(t, "not proven, other stage",
		stage("error", "agente não conseguiu comprovar a entrega: x", Review), stage("error", "agente não conseguiu comprovar a entrega: x", Testing))

	// The cycle limit: the checks of the run are the cause; the findings of the review are not.
	cycle := func(msg string, failed, timed []string) StopFacts {
		return StopFacts{Kind: "cycle_limit", Message: msg, Stage: Testing, Failed: failed, TimedOut: timed}
	}
	p = samePrint(t, "cycle limit, same failing check",
		cycle("Limite de ciclos atingido. Integração: 13 casos reprovaram em 1637 s", []string{"Integração"}, nil),
		cycle("Limite de ciclos atingido. Integração: 2 casos reprovaram; o lote 45 não fechou", []string{"Integração"}, nil))
	if !strings.Contains(p.Text, "Integração") {
		t.Fatal(p.Text)
	}
	otherPrint(t, "cycle limit, other failing check",
		cycle("Limite de ciclos atingido. x", []string{"Integração"}, nil), cycle("Limite de ciclos atingido. x", []string{"Navegação"}, nil))
	otherPrint(t, "cycle limit, a check out of time is not a check that failed",
		cycle("Limite de ciclos atingido. x", []string{"Integração"}, []string{"Integração"}), cycle("Limite de ciclos atingido. x", []string{"Integração"}, nil))
	samePrint(t, "cycle limit, a check out of time read from the words",
		cycle("Limite de ciclos atingido. Navegação: limite de tempo da verificação esgotado (20 min)", nil, nil),
		cycle("Limite de ciclos atingido. Navegação: saída cortada\nlimite de tempo da verificação esgotado (1200 s)", nil, nil))
	samePrint(t, "cycle limit of a review, other findings",
		StopFacts{Kind: "cycle_limit", Message: "Limite de ciclos atingido. O botão Salvar não grava a data", Stage: Review},
		StopFacts{Kind: "cycle_limit", Message: "Limite de ciclos atingido. A tela de pedidos abre vazia", Stage: Review})
	otherPrint(t, "an impasse is not the cycle limit",
		StopFacts{Kind: "impasse", Message: "A etapa de testes parou a demanda sem gastar ciclo: x", Stage: Testing},
		StopFacts{Kind: "cycle_limit", Message: "Limite de ciclos atingido. x", Stage: Testing})

	// A check that ran out of its own time: its name, from the run.
	samePrint(t, "check time limit, other minutes",
		StopFacts{Kind: "error", Message: "limite de tempo da verificação esgotado (20 min)", Stage: Testing, TimedOut: []string{"Navegação"}},
		StopFacts{Kind: "error", Message: "limite de tempo da verificação esgotado (30 min)", Stage: Testing, TimedOut: []string{"Navegação"}})
	otherPrint(t, "check time limit, other check",
		StopFacts{Kind: "error", Message: "limite de tempo da verificação esgotado (20 min)", Stage: Testing, TimedOut: []string{"Navegação"}},
		StopFacts{Kind: "error", Message: "limite de tempo da verificação esgotado (20 min)", Stage: Testing, TimedOut: []string{"Integração"}})

	// Preexisting problems: the checks they make fail, from the structure or from the words of the
	// controller; the problems as the agent described them do not count.
	pre := func(msg string, checks []string) StopFacts {
		return StopFacts{Kind: PreexistingPending, Message: msg, Stage: Testing, Preexisting: checks}
	}
	words := "A etapa de testes encontrou 2 problema(s) anterior(es) à demanda que impedem a entrega: a base tem 248 notas onde o teste espera 247 (faz falhar Integração); 4 casos respondem 409 (faz falhar Navegação, Integração). Um humano decide."
	samePrint(t, "preexisting, other descriptions",
		pre(words, nil),
		pre("A etapa de testes encontrou 1 problema(s) anterior(es) à demanda que impedem a entrega: resíduo de outra execução (faz falhar Integração, Navegação). Um humano decide.", nil))
	samePrint(t, "preexisting, the structure says the same as the words", pre(words, nil), pre("qualquer texto", []string{"Navegação", "Integração", "Integração"}))
	otherPrint(t, "preexisting, other check", pre(words, nil), pre(words, []string{"Integração"}))

	// The harness that died: who and the exit code; the end of the log is left out.
	samePrint(t, "infrastructure, other log tail",
		stage("error", "container terminou com erro: exit status 1: 2026-12-11T10:31:22.123Z request 3f2a9c1d-1111-2222-3333-444455556666 failed https://api.example.test/v1/x", Development),
		stage("error", "container terminou com erro: exit status 1: stream cut at 10:42:01", Development))
	otherPrint(t, "infrastructure, other exit code",
		stage("error", "container terminou com erro: exit status 1: x", Development), stage("error", "container terminou com erro: exit status 137: x", Development))
	samePrint(t, "a command on the VM",
		stage("error", "comando na VM terminou com erro: processo terminou com código 1: C:\\w\\fontes\\a.pas(12)", Testing),
		stage("error", "comando na VM terminou com erro: processo terminou com código 1: tempo 00:03:12", Testing))

	// The rule a report broke, without the numbers and the names in it.
	samePrint(t, "invalid report",
		stage("error", `parecer inválido: problema preexistente 2 cita a verificação "Robô X", que não é uma verificação obrigatória do produto`, Testing),
		stage("error", `parecer inválido: problema preexistente 1 cita a verificação "Outra", que não é uma verificação obrigatória do produto`, Testing))
	samePrint(t, "a test listed in an approval, old and new words",
		stage("error", "aprovação contém teste ausente, pulado ou falho", Testing),
		stage("error", "aprovação recusada: o teste Cadastro de cliente está failed no parecer; uma aprovação só lista testes que passaram", Testing))

	// Errors of the controller with a variable tail: paths, files, commits, dates.
	samePrint(t, "conflict updating the target",
		stage("error", "conflito ao atualizar branch destino em src/a.go, src/b.go, e o merge não pôde ser gravado: git merge: exit status 1", Publish),
		stage("error", "conflito ao atualizar branch destino em lib/c.pas, e o merge não pôde ser gravado: exit status 128", Publish))
	samePrint(t, "git apply",
		stage("error", "git apply: error: src/modulos/financeiro/Relatorio.pas: already exists in index", Development),
		stage("error", "git apply: error: web/app.js: already exists in index", Development))
	samePrint(t, "tester out of the test patterns",
		stage("error", "testador alterou arquivo fora dos padrões de teste: src/a.go", Testing),
		stage("error", "testador alterou arquivo fora dos padrões de teste: docs/b.md", Testing))
	samePrint(t, "commit, date and duration",
		stage("error", "falha ao ler o commit 3f2a9c1d7e de 2026-12-10 10:00:01 depois de 1637 s", Development),
		stage("error", "falha ao ler o commit a81b22ffe9 de 2026-12-11 22:13:45 depois de 20 min", Development))
	otherPrint(t, "other errors of the controller",
		stage("error", "desenvolvimento não produziu alterações", Development), stage("error", "testes não correspondem ao commit revisado", Development))

	// Waits of a person: the situation and the stage.
	p = samePrint(t, "proposal", stage(AwaitingApproval, "Proposta da análise aguardando aprovação de um humano.", Analysis), stage(AwaitingApproval, "Proposta da análise aguardando aprovação de um humano.", Analysis))
	if p.Situation != SitAwaitingApproval || p.Text != "Proposta aguardando aprovação (Análise)" {
		t.Fatalf("%+v", p)
	}
	otherPrint(t, "rule blocked, other answer",
		stage(RuleBlocked, "Bloqueada na homologação: a correção muda regra de negócio (muda). O desconto passa a valer", Review),
		stage(RuleBlocked, "Bloqueada na homologação: a correção muda regra de negócio (dúvida). O desconto passa a valer", Review))

	// An account is no cause: the coordinator is not called for it.
	if p := PrintStop(stage("error", "You've hit your usage limit; resets at 10pm", Development)); p.Situation.Coordinated() {
		t.Fatalf("%+v", p)
	}
}

// A replay feeds the function from an exported event alone: kind and message, the stage of the run
// that preceded it; the print never depends on anything else.
func TestStopPrintFromAnEvent(t *testing.T) {
	ev := Event{ID: 41, Kind: "error", Message: "limite de tempo da etapa esgotado (60 min)", CreatedAt: "2026-12-12T10:00:00Z"}
	a := PrintStop(StopFacts{Kind: ev.Kind, Message: ev.Message, Stage: Development})
	b := PrintStop(StopFacts{Kind: ev.Kind, Message: ev.Message, Stage: Development})
	if a != b || a.Key != "stage_timeout|development|limite da etapa" {
		t.Fatalf("%+v %+v", a, b)
	}
}

func TestNormalizeCause(t *testing.T) {
	for in, want := range map[string]string{
		"Falha em https://forge.example.test/x/y?z=1 às 10:31":          "falha em … às …",
		"verificação levou 1637 s, o limite é 1200 s":                   "verificação levou N, o limite é N",
		"git push: exit status 1: remote: refs/heads/T_42 rejeitada":    "git push: exit status N",
		"id 3f2a9c1d-1111-2222-3333-444455556666 e commit 0123abcdef9":  "id … e commit …",
		"arquivo C:\\w\\fontes\\Pedidos.pas e src/a/b.go linha 12\nlog": "arquivo … e … linha N",
		"   ": "",
	} {
		if got := NormalizeCause(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	long := NormalizeCause(strings.Repeat("palavra ", 60))
	if n := len([]rune(long)); n > maxCause {
		t.Fatal(n)
	}
}

// The ledger counts each cause over the demand and marks the attempts after which it came back.
func TestLedgerOccurrenceAndReturned(t *testing.T) {
	a, b := StopPrint{Hash: "a"}, StopPrint{Hash: "b"}
	l := CauseLedger{Stops: []LedgerStop{{EventID: 1, Print: a}, {EventID: 5, Print: b}}, Attempts: []Attempt{
		{ID: "1", StopEventID: 1, Print: "a", Strategy: Strategy{Action: ActResume}},
		{ID: "2", StopEventID: 5, Print: "b", Strategy: Strategy{Action: ActGuide, Guided: true}},
	}}
	l.Stops = append(l.Stops, LedgerStop{EventID: 9, Print: a, At: "2026-12-12T10:00:00Z"})
	l.Recount()
	l.MarkReturned(l.Stops[2])
	if l.Stops[0].Occurrence != 1 || l.Stops[1].Occurrence != 1 || l.Stops[2].Occurrence != 2 {
		t.Fatalf("%+v", l.Stops)
	}
	if !l.Attempts[0].Returned || l.Attempts[0].ReturnedEventID != 9 || l.Attempts[1].Returned {
		t.Fatalf("%+v", l.Attempts)
	}
	if got := l.AttemptsFor("a", 9); len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("%+v", got)
	}
	if got := AttemptText(l.Attempts[0]); !strings.Contains(got, "Retomar como está") || !strings.Contains(got, "a causa voltou depois") {
		t.Fatal(got)
	}
	if RepeatText(3) != "3ª parada pela mesma causa nesta demanda" {
		t.Fatal(RepeatText(3))
	}
}

// A check named with parentheses keeps its whole name when the print is rebuilt from the message of
// the stop, so that the backfill and the live path give the same cause.
func TestPreexistingCheckWithParentheses(t *testing.T) {
	names := []string{"Navegação do sistema (robô e API)", "Integração"}
	// The message as engine.preexistingMessage writes it.
	msg := "A etapa de Testes encontrou 2 problema(s) anterior(es) à demanda que impedem a entrega: a base (de homologação) tem 248 notas (faz falhar " +
		names[0] + ", " + names[1] + "); 4 casos respondem 409 (faz falhar " + names[0] + "). Um humano decide, para cada um, ignorar (tratado fora do Praxis, com a verificação dispensada nesta demanda) ou resolver nesta demanda."
	if got := preexistingChecks(msg); strings.Join(got, "|") != "Integração|Navegação do sistema (robô e API)" {
		t.Fatalf("%q", got)
	}
	rebuilt := PrintStop(StopFacts{Kind: PreexistingPending, Message: msg, Stage: Testing})
	live := PrintStop(StopFacts{Kind: PreexistingPending, Message: "qualquer texto", Stage: Testing, Preexisting: names})
	if rebuilt.Hash != live.Hash || !strings.Contains(rebuilt.Text, "Navegação do sistema (robô e API)") {
		t.Fatalf("\n%+v\n%+v", rebuilt, live)
	}
	// A name with an unbalanced parenthesis ends the list at the first ")".
	if got := preexistingChecks("x (faz falhar Robô (lote, Outra). Um humano decide."); strings.Join(got, "|") != "Robô (lote, Outra" {
		t.Fatalf("%q", got)
	}
}

// A Go duration is a number as a whole, whatever its parts.
func TestNormalizeGoDuration(t *testing.T) {
	for _, d := range []string{"250ms", "1.5s", "3m0s", "10m0s", "1h2m3s", "40µs", "2h0m0s"} {
		if got := NormalizeCause("a tela não apareceu em " + d); got != "a tela não apareceu em N" {
			t.Errorf("%s: %q", d, got)
		}
	}
	if got := NormalizeCause("limite de 10min e 3 minutos"); got != "limite de N e N" {
		t.Error(got)
	}
}
