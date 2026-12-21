package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Delivery with a reservation (docs/COORDENADOR-ATIVO.md 3.5). Some acceptance criteria cannot be
// verified by the platform at all: they need a physical peripheral, a device, a certificate, an
// external system or data that only exists in production. Development, testing and review declare
// such a criterion in their report (unverifiable), from a closed list of what is missing, after
// doing everything else, with verdict blocked: the demand stops in UnverifiablePending and a
// person (or the coordinator, under an authorization) decides each item: accept (go on without
// proving it; a person checks it) or insist (prove it another way). Either way the demand goes
// back to the stage that declared; every later stage receives the accepted items and must prove
// everything else. The gates are not relaxed. The pull request of such a demand is marked for a
// human check (title, section, draft) and so is the card it came from.

// UnverifiablePending is the status of a demand whose stage declared criteria the platform cannot
// verify, waiting for a decision. The scheduler never takes it.
const UnverifiablePending = "unverifiable_pending"

// What a criterion needs that the platform does not have: the closed list of the declaration.
const (
	NeedPeripheral     = "physical_peripheral"
	NeedDevice         = "device"
	NeedCredential     = "certificate_or_credential"
	NeedExternalSystem = "external_system"
	NeedProductionData = "production_data"
)

// UnverifiableNeeds is the closed list, in the order the screens show it.
var UnverifiableNeeds = []string{NeedPeripheral, NeedDevice, NeedCredential, NeedExternalSystem, NeedProductionData}

// NeedNames say what is missing, in words.
var NeedNames = map[string]string{
	NeedPeripheral:     "periférico físico (impressora, balança, leitor)",
	NeedDevice:         "aparelho (celular, coletor)",
	NeedCredential:     "certificado ou credencial que a plataforma não tem",
	NeedExternalSystem: "sistema externo indisponível no ambiente de teste",
	NeedProductionData: "dado que só existe em produção",
}

// needHolders say who can check a criterion, by what it needs ("Como conferir").
var needHolders = map[string]string{
	NeedPeripheral:     "Quem tem o periférico",
	NeedDevice:         "Quem tem o aparelho",
	NeedCredential:     "Quem tem o certificado ou a credencial",
	NeedExternalSystem: "Quem tem acesso ao sistema externo",
	NeedProductionData: "Quem tem acesso aos dados de produção",
}

// Decisions on an item.
const (
	UnverifiableAccept = "accept" // go on without proving it here; a person checks it
	UnverifiableInsist = "insist" // prove it another way (simulator, unit test, a double)
)

// UnverifiableDecisionNames are the decisions as the panel and the events show them.
var UnverifiableDecisionNames = map[string]string{UnverifiableAccept: "aceitar sem verificação nesta plataforma", UnverifiableInsist: "insistir: comprovar por outro caminho"}

// Limits of the declaration.
const (
	MaxUnverifiable     = 10
	MaxUnverifiableText = 4000 // characters of each text field
)

// HumanCheckMark is the mark of a demand delivered with accepted items, on every screen.
const HumanCheckMark = "Finalizado, precisa de conferência e testes humanos"

// HumanCheckTag is the tag of the card of such a demand (no comma nor semicolon: Azure DevOps
// splits tags on them).
const HumanCheckTag = "Praxis: conferência humana"

// HumanCheckTitle prefixes the title of the pull request of such a demand.
const HumanCheckTitle = "[Conferência humana] "

// NoticeHumanCheck is the notice of a PR/MR opened (or a branch closed) with accepted items: it
// needs a human check, not only a merge. It is sent instead of the notice pr_open.
const NoticeHumanCheck = "human_check"

// Unverifiable is one criterion a stage declares it cannot verify here.
type Unverifiable struct {
	Criterion string `json:"criterion"`
	Needs     string `json:"needs"`
	Tried     string `json:"tried"`
	Proven    string `json:"proven"`
}

// UnverifiableItem is a declared criterion with the decision on it.
type UnverifiableItem struct {
	Unverifiable
	Decision string `json:"decision,omitempty"`
	By       string `json:"by,omitempty"`
	At       string `json:"at,omitempty"`
	Text     string `json:"text,omitempty"`
	// Stage is the stage that declared the item.
	Stage Stage `json:"stage,omitempty"`
}

// UnverifiableBlock is every criterion declared in the demand, with the decisions, and the
// latest declaration (stage, run, account, moment).
type UnverifiableBlock struct {
	Items     []UnverifiableItem `json:"items"`
	Stage     Stage              `json:"stage"`
	RunID     string             `json:"run_id"`
	AgentID   string             `json:"agent_id"`
	CreatedAt string             `json:"created_at"`
}

// DeclaresUnverifiable reports whether a stage may declare criteria it cannot verify.
func DeclaresUnverifiable(s Stage) bool { return s == Development || s == Testing || s == Review }

// ValidateUnverifiable checks a declaration: the closed list, the texts and the limits. It writes
// each needs as the list has it (the agent may change its case or add spaces). Over a limit is
// refused, never cut.
func ValidateUnverifiable(list []Unverifiable) error {
	if len(list) > MaxUnverifiable {
		return fmt.Errorf("parecer declara %d critérios não verificáveis; o máximo é %d", len(list), MaxUnverifiable)
	}
	for i := range list {
		u := &list[i]
		need := strings.ToLower(strings.TrimSpace(u.Needs))
		if !Contains(UnverifiableNeeds, need) {
			return fmt.Errorf("critério não verificável %d: needs %q fora da lista (%s)", i+1, u.Needs, strings.Join(UnverifiableNeeds, ", "))
		}
		u.Needs = need
		for _, f := range []struct{ name, value string }{{"criterion", u.Criterion}, {"tried", u.Tried}} {
			if strings.TrimSpace(f.value) == "" {
				return fmt.Errorf("critério não verificável %d sem %s", i+1, f.name)
			}
		}
		for _, v := range []string{u.Criterion, u.Tried, u.Proven} {
			if utf8.RuneCountInString(v) > MaxUnverifiableText {
				return fmt.Errorf("critério não verificável %d com texto acima de %d caracteres", i+1, MaxUnverifiableText)
			}
		}
	}
	return nil
}

// normalCriterion is a criterion compared with another: lower case, one space, no final period.
func normalCriterion(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	return strings.TrimRightFunc(s, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) })
}

// SameUnverifiable reports whether two declarations are the same criterion: the same needs and
// the same criterion, normalized.
func SameUnverifiable(a, b Unverifiable) bool {
	return strings.EqualFold(strings.TrimSpace(a.Needs), strings.TrimSpace(b.Needs)) && normalCriterion(a.Criterion) == normalCriterion(b.Criterion)
}

// AcceptedUnverifiable are the items a decision accepted, in the order they were declared.
func AcceptedUnverifiable(d Demand) []UnverifiableItem {
	out := []UnverifiableItem{}
	if d.Unverifiable == nil {
		return out
	}
	for _, it := range d.Unverifiable.Items {
		if it.Decision == UnverifiableAccept {
			out = append(out, it)
		}
	}
	return out
}

// InsistedUnverifiable are the items a decision sent back to be proven another way.
func InsistedUnverifiable(d Demand) []UnverifiableItem {
	out := []UnverifiableItem{}
	if d.Unverifiable == nil {
		return out
	}
	for _, it := range d.Unverifiable.Items {
		if it.Decision == UnverifiableInsist {
			out = append(out, it)
		}
	}
	return out
}

// UnverifiableUndecided reports whether the demand has a declared item without a decision.
func UnverifiableUndecided(d Demand) bool { return len(PendingUnverifiable(d)) > 0 }

// PendingUnverifiable are the items without a decision, in order.
func PendingUnverifiable(d Demand) []UnverifiableItem {
	out := []UnverifiableItem{}
	if d.Unverifiable == nil {
		return out
	}
	for _, it := range d.Unverifiable.Items {
		if it.Decision == "" {
			out = append(out, it)
		}
	}
	return out
}

// HumanCheck reports whether the demand goes on with a criterion accepted without verification:
// its pull request (or closed branch) needs a human check.
func HumanCheck(d Demand) bool {
	return len(AcceptedUnverifiable(d)) > 0 || len(ReservedCriteria(d)) > 0 || len(WholeCovered(d)) > 0
}

// NotAccepted are the items of a report that no decision accepted (SameUnverifiable): in a
// passed report they are a new declaration, never an approval.
func NotAccepted(d Demand, list []Unverifiable) []Unverifiable {
	accepted := AcceptedUnverifiable(d)
	out := []Unverifiable{}
	for _, u := range list {
		found := false
		for _, a := range accepted {
			if SameUnverifiable(a.Unverifiable, u) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, u)
		}
	}
	return out
}

// DeclareUnverifiable records the new items of a stage: the accepted items stay accepted, an item
// declared again after an insist (or still undecided) is replaced by the new one, without a
// decision. It returns the items added.
func DeclareUnverifiable(d *Demand, stage Stage, runID, agentID string, list []Unverifiable) []UnverifiableItem {
	if d.Unverifiable == nil {
		d.Unverifiable = &UnverifiableBlock{}
	}
	added := []UnverifiableItem{}
	for _, u := range NotAccepted(*d, list) {
		kept := d.Unverifiable.Items[:0]
		for _, it := range d.Unverifiable.Items {
			if it.Decision != UnverifiableAccept && SameUnverifiable(it.Unverifiable, u) {
				continue
			}
			kept = append(kept, it)
		}
		d.Unverifiable.Items = kept
		it := UnverifiableItem{Unverifiable: u, Stage: stage}
		d.Unverifiable.Items = append(d.Unverifiable.Items, it)
		added = append(added, it)
	}
	d.Unverifiable.Stage, d.Unverifiable.RunID, d.Unverifiable.AgentID, d.Unverifiable.CreatedAt = stage, runID, agentID, Now()
	return added
}

// ValidateUnverifiableChoices checks the choices of a decision against the pending items: one per
// item, in order, accept or insist, and a text when one insists.
func ValidateUnverifiableChoices(pending int, choices []string, text string) error {
	if len(choices) != pending {
		return fmt.Errorf("decida cada critério não verificável: %d aguardam decisão (accept ou insist), %d recebidos", pending, len(choices))
	}
	insist := false
	for _, c := range choices {
		if c != UnverifiableAccept && c != UnverifiableInsist {
			return fmt.Errorf("decisão inválida sobre critério não verificável: %q (use accept ou insist)", c)
		}
		insist = insist || c == UnverifiableInsist
	}
	if insist && strings.TrimSpace(text) == "" {
		return ErrInsistWithoutPath
	}
	return nil
}

// ErrInsistWithoutPath is the message of a decision that insists on a criterion without the guidance:
// the path the stage must try is what insisting means.
var ErrInsistWithoutPath = errors.New("ao escolher “insistir” num critério, a orientação é obrigatória: escreva o caminho que a etapa deve tentar para comprovar esse critério")

// CleanUnverifiableText cleans the text of a decision on the unverifiable criteria: required, with
// ErrInsistWithoutPath, when one of the choices insists.
func CleanUnverifiableText(text string, choices []string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" && Contains(choices, UnverifiableInsist) {
		return text, ErrInsistWithoutPath
	}
	return CleanDecisionText(text, false)
}

// DecideUnverifiable records the choices, one per pending item in order, with the text (required
// when one insists). It returns the part of the event that describes them, with who decided each.
func DecideUnverifiable(d *Demand, choices []string, text, by string) (string, error) {
	pending := PendingUnverifiable(*d)
	if len(pending) == 0 {
		return "", errors.New("a demanda não tem critério não verificável aguardando decisão")
	}
	if err := ValidateUnverifiableChoices(len(pending), choices, text); err != nil {
		return "", err
	}
	at, parts, k := Now(), []string{}, 0
	for i := range d.Unverifiable.Items {
		it := &d.Unverifiable.Items[i]
		if it.Decision != "" {
			continue
		}
		it.Decision, it.By, it.At, it.Text = choices[k], by, at, text
		k++
		parts = append(parts, fmt.Sprintf("“%s” (%s): %s por %s", firstSentence(it.Criterion), NeedNames[it.Needs], UnverifiableDecisionNames[it.Decision], by))
	}
	message := "Critérios não verificáveis decididos: " + strings.Join(parts, "; ") + "."
	if text != "" {
		message += " Orientação: " + text
	}
	return message, nil
}

// HowToCheck is the instruction of "Como conferir" for an item.
func HowToCheck(it Unverifiable) string {
	who := needHolders[it.Needs]
	if who == "" {
		who = "Quem tem o que falta"
	}
	return who + " executa o critério “" + strings.Join(strings.Fields(it.Criterion), " ") + "” e confirma o resultado no PR/MR antes do merge."
}

// UnverifiableNeedsOf is the set of needs of a list, sorted: the cause of the stop, without the
// free text.
func UnverifiableNeedsOf(items []UnverifiableItem) []string {
	out := []string{}
	for _, it := range items {
		if !Contains(out, it.Needs) {
			out = append(out, it.Needs)
		}
	}
	sort.Strings(out)
	return out
}

// needsMarker opens, in the message of the stop, the list of needs the cause print reads.
const needsMarker = "Falta: "

// UnverifiableMessage is the message of the stop: the stage, the items in quotes and, outside the
// quotes, the needs (the cause print reads them, never the free text).
func UnverifiableMessage(d Demand) string {
	pending := PendingUnverifiable(d)
	items := []string{}
	for _, it := range pending {
		items = append(items, "“"+quoteSafe(firstSentence(it.Criterion))+"”")
	}
	stage := Stage("")
	if d.Unverifiable != nil {
		stage = d.Unverifiable.Stage
	}
	names := []string{}
	for _, n := range UnverifiableNeedsOf(pending) {
		names = append(names, NeedNames[n])
	}
	return fmt.Sprintf("A etapa de %s não tem como verificar nesta plataforma %d critério(s): %s. %s%s. Um humano decide, para cada um, aceitar (segue sem verificar aqui e o PR/MR sai marcado para conferência humana) ou insistir (a etapa comprova por outro caminho).",
		strings.ToLower(StageNames[stage]), len(pending), strings.Join(items, "; "), needsMarker, strings.Join(names, "; "))
}

// quoteSafe keeps the quotes of the message balanced: a quote inside a criterion becomes a plain one.
func quoteSafe(s string) string {
	return strings.NewReplacer("“", "\"", "”", "\"").Replace(s)
}

// NeedsInMessage reads the needs of the message of a stop (UnverifiableMessage), for a stop whose
// demand is no longer at hand. Quoted text is never read.
func NeedsInMessage(message string) []string {
	_, rest, ok := strings.Cut(causeQuoted.ReplaceAllString(message, ""), needsMarker)
	if !ok {
		return nil
	}
	out := []string{}
	for _, n := range UnverifiableNeeds {
		if strings.Contains(rest, NeedNames[n]) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// UnverifiableSection is the part of the prompt of a stage about the criteria the platform cannot
// verify: the accepted ones (never a reason to fail or block, repeated in the report) and the ones
// a person insisted on (prove them another way).
func UnverifiableSection(d Demand, s Stage) string {
	if !DeclaresUnverifiable(s) || d.Unverifiable == nil {
		return ""
	}
	b := strings.Builder{}
	if accepted := AcceptedUnverifiable(d); len(accepted) > 0 {
		b.WriteString("\n\nCRITÉRIOS ACEITOS SEM VERIFICAÇÃO NESTA PLATAFORMA\nUm humano aceitou que os critérios abaixo não podem ser verificados aqui; uma pessoa vai conferi-los no PR/MR. Não reprove nem bloqueie a demanda por não comprová-los. Comprove todo o resto normalmente, e repita cada um destes itens, com o mesmo criterion e o mesmo needs, em unverifiable do seu parecer (com o que tentou e o que comprovou nesta execução).\n")
		for i, it := range accepted {
			fmt.Fprintf(&b, "%d. criterion: %s\n   needs: %s (%s)\n   aceito por %s em %s", i+1, oneLine(it.Criterion), it.Needs, NeedNames[it.Needs], it.By, it.At)
			if it.Text != "" {
				fmt.Fprintf(&b, "; nota: %s", oneLine(it.Text))
			}
			b.WriteString("\n")
		}
	}
	if insisted := InsistedUnverifiable(d); len(insisted) > 0 && (s == d.Unverifiable.Stage || stageAfter(s, d.Unverifiable.Stage)) {
		b.WriteString("\n\nCRITÉRIOS EM QUE UM HUMANO INSISTIU\nA etapa declarou que não tinha como verificar os critérios abaixo, e um humano pediu que sejam comprovados por outro caminho (simulador, teste unitário da rotina, um dublê do periférico ou do sistema). Siga a orientação. Declare de novo em unverifiable só se, mesmo assim, for impossível; diga o que tentou.\n")
		for i, it := range insisted {
			fmt.Fprintf(&b, "%d. %s (falta: %s). Decidido por %s. Orientação: %s\n", i+1, oneLine(it.Criterion), NeedNames[it.Needs], it.By, oneLine(it.Text))
		}
	}
	return b.String()
}

// stageAfter reports whether a comes after b in the flow.
func stageAfter(a, b Stage) bool {
	order := map[Stage]int{Analysis: 1, Development: 2, Testing: 3, Review: 4, Publish: 5}
	return order[a] > order[b]
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// stalledOnly says that every check that goes on with a reservation on the candidate of d is one of
// decision 106: the words that open the section then never say the failures are older than the demand.
func stalledOnly(d Demand) bool {
	list := WholeCovered(d)
	for _, w := range list {
		if !w.Stalled {
			return false
		}
	}
	return len(list) > 0
}

// HumanCheckSection is the list of the accepted items, in Markdown, for the PR/MR and the card.
func HumanCheckSection(d Demand) string {
	accepted := AcceptedUnverifiable(d)
	reserved := append(reservationLines(d), wholeLines(d)...)
	if len(accepted) == 0 && len(reserved) == 0 {
		return ""
	}
	b := strings.Builder{}
	b.WriteString("## Não verificado pela plataforma\n\n")
	if len(accepted) > 0 {
		b.WriteString("**" + HumanCheckMark + ".** Os critérios abaixo não puderam ser verificados pela plataforma e foram aceitos por decisão humana: confira cada um antes do merge.\n\n")
	} else if len(ReservedCriteria(d)) > 0 {
		b.WriteString("**" + HumanCheckMark + ".** Os critérios abaixo não puderam ser provados por causa de um problema anterior à demanda: confira cada um antes do merge.\n\n")
	} else if stalledOnly(d) {
		// Decision 106: reproved, and never said to be older than the demand.
		b.WriteString("**" + HumanCheckMark + ".** As verificações abaixo reprovaram e seguiram com ressalva, sem que a plataforma soubesse dizer se a falha é desta demanda: confira cada uma à mão antes do merge.\n\n")
	} else {
		b.WriteString("**" + HumanCheckMark + ".** As verificações abaixo não mostraram nada sobre esta demanda, porque já falhavam antes dela: confira à mão o que elas verificariam antes do merge.\n\n")
	}
	for i, it := range accepted {
		fmt.Fprintf(&b, "%d. **%s**\n", i+1, oneLine(it.Criterion))
		for _, line := range humanCheckLines(it) {
			b.WriteString("   - " + line + "\n")
		}
	}
	// The criteria with a reservation (decision 95, autonomy.go): not proved because of a problem older
	// than the demand, decided without a person.
	for i, line := range reserved {
		fmt.Fprintf(&b, "%d. %s\n", len(accepted)+i+1, line)
	}
	return b.String()
}

// humanCheckLines say, for one accepted item, why, what was tried, what was proven, how to check and
// who accepted.
func humanCheckLines(it UnverifiableItem) []string {
	proven := oneLine(it.Proven)
	if proven == "" {
		proven = "nada pôde ser comprovado sem o que falta."
	}
	out := []string{"Por quê: falta " + NeedNames[it.Needs] + ".", "O que foi tentado: " + oneLine(it.Tried), "O que foi comprovado: " + proven, "Como conferir: " + HowToCheck(it.Unverifiable)}
	if it.By != "" {
		out = append(out, "Aceito por "+it.By+".")
	}
	return out
}

// HumanCheckText is the comment of the card of such a demand, in plain text: the mark, the link of
// the PR/MR (or the branch, when it closed without one) and the list.
func HumanCheckText(d Demand, name, where string) string {
	b := strings.Builder{}
	fmt.Fprintf(&b, "Praxis 2: %s. A demanda %s terminou com critérios que a plataforma não tem como verificar.\n%s\n\nNão verificado pela plataforma (aceito por decisão humana):\n", HumanCheckMark, name, where)
	accepted := AcceptedUnverifiable(d)
	for i, it := range accepted {
		fmt.Fprintf(&b, "\n%d. %s\n", i+1, oneLine(it.Criterion))
		for _, line := range humanCheckLines(it) {
			b.WriteString("- " + line + "\n")
		}
	}
	for i, r := range ShownReservations(d) {
		fmt.Fprintf(&b, "\n%d. %s: %s\n- Por quê: um problema anterior à demanda impede prová-lo aqui (decidido sem uma pessoa; veja o PR/MR).\n", len(accepted)+i+1, r.Criterion, oneLine(r.Text))
	}
	n := len(accepted) + len(ShownReservations(d))
	for i, w := range WholeCovered(d) {
		if w.Stalled {
			fmt.Fprintf(&b, "\n%d. Verificação %s\n- Por quê: ela reprovou de novo as mesmas falhas no mesmo código, que o desenvolvimento devolveu sem ter o que mudar, e o commit de destino, sem a demanda, não as explicou; a conferência dessas falhas foi pedida aos testes e à homologação (decidido sem uma pessoa; veja o PR/MR).\n", n+i+1, w.Check)
			continue
		}
		fmt.Fprintf(&b, "\n%d. Verificação %s\n- Por quê: ela falha inteira com e sem a demanda (também no commit de destino) e não separa casos, então não mostrou nada sobre esta demanda; a comparação das duas saídas foi pedida aos testes e à homologação (decidido sem uma pessoa; veja o PR/MR).\n", n+i+1, w.Check)
	}
	return strings.TrimSpace(b.String())
}
