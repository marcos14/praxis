package web

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// Every event the backend records has a title and an icon in the Histórico tab of the demand, instead
// of its raw name; guidance (the repository guidance of a stage) was the one missing.
func TestTimelineNamesEveryEvent(t *testing.T) {
	b, err := assets.ReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	block := func(name string) string {
		m := regexp.MustCompile(`const ` + name + `=\{([^}]*)\};`).FindStringSubmatch(js)
		if m == nil {
			t.Fatal(name, "not found")
		}
		return m[1]
	}
	titles, icons := block("eventTitles"), block("eventIcons")
	for _, kind := range []string{"guidance", "created", "edited", "control", "priority", "cycles", "limits", "rework", "cycle_limit", "error", "waiting", "waiting_resources", "recovery", "pr_open", "check", "vm_retry", "awaiting_approval", "proposal_approved", "proposal_returned", "rule_blocked", "rule_accepted", "converted", "rule_flag", "notice_sent", "notice_failed", "sources", "sources_frozen", "sources_used", "source_included", "guided", "moved", "closed", "ref", "card_linked", "card_link_failed", "card_link_retry", "card_refined", "card_refine_failed", "card_refine_retry", "triage_returned", "question_sent", "question_answered", "question_expired", "owner"} {
		if !strings.Contains(titles, kind+":'") || !strings.Contains(icons, kind+":'") {
			t.Error("event without title or icon:", kind)
		}
	}
	if !strings.Contains(titles, "guidance:'Orientação do repositório'") {
		t.Fatal("guidance title")
	}
}

// The CSP forbids style attributes (style-src 'self'): the marks of the visual proposal are placed
// by script, never by an inline style in the markup.
func TestPanelHasNoInlineStyleAttributes(t *testing.T) {
	b, _ := assets.ReadFile("app.js")
	if regexp.MustCompile(`\sstyle\s*=\s*["'\\]`).Match(b) {
		t.Fatal("inline style attribute in app.js")
	}
	if !strings.Contains(string(b), "p.style.left=p.dataset.x+'%'") {
		t.Fatal("marks are not placed by script")
	}
}

// The panel asks with a dialog of its own (confirmDialog, in <dialog id="ask">, stacked over the
// modal): the dialogs of the browser name nothing and say no consequence.
func TestPanelUsesNoBrowserDialogs(t *testing.T) {
	js, _ := assets.ReadFile("app.js")
	if m := regexp.MustCompile(`(?:^|[^A-Za-z0-9_$])(?:confirm|alert|prompt)\s*\(`).Find(js); m != nil {
		t.Fatalf("browser dialog in app.js: %q", m)
	}
	html, _ := assets.ReadFile("index.html")
	if !strings.Contains(string(html), `<dialog id="ask"`) || !strings.Contains(string(js), "function confirmDialog(") {
		t.Fatal("the confirmation dialog is missing")
	}
}

// Screens move to the Praxis 2 DS one at a time, so a px- class the markup names must exist in
// app.css. A name cut short by concatenation ('px-status--'+family, `px-card--${f}`) is a prefix
// that some class has to start with.
func TestPanelNamesOnlyDefinedDSClasses(t *testing.T) {
	css, err := assets.ReadFile("app.css")
	if err != nil {
		t.Fatal(err)
	}
	var defined []string
	for _, m := range regexp.MustCompile(`\.(px-[a-z0-9_-]+)`).FindAllStringSubmatch(string(css), -1) {
		defined = append(defined, m[1])
	}
	// The left boundary keeps out --px-lines and lengths such as 16px-; the tail marks concatenation.
	used := regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])(px-[a-z0-9_-]*)(\$\{|['"` + "`" + `]\s*\+)?`)
	for _, name := range []string{"app.js", "index.html"} {
		src, err := assets.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range used.FindAllStringSubmatch(string(src), -1) {
			class, prefix := m[1], m[2] != "" || strings.HasSuffix(m[1], "-") || strings.HasSuffix(m[1], "_")
			found := false
			for _, d := range defined {
				if d == class || prefix && strings.HasPrefix(d, class) {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s names %s, which app.css does not define", name, class)
			}
		}
	}
}

// The groups of the board (cardGroup) put each demand in exactly one tab of the list (a stop with
// another person, family them, in a tab of its own), the band and the open PRs sorted from the
// longest wait; the address of the list (listHref, listState) gives back the same tab, search,
// product and page, and a value it does not know falls back to the default.
// The functions run in node, when there is one.
func TestListGroupsAndAddress(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	b, _ := assets.ReadFile("app.js")
	// A Windows checkout brings CRLF, which the patterns anchored at the end of a line do not expect.
	js := strings.ReplaceAll(string(b), "\r\n", "\n")
	var code []string
	for _, name := range []string{"yourTurn", "byWait", "cardGroup", "groupCount", "inGroup", "listTabs", "listState", "listHref", "listMatch"} {
		m := regexp.MustCompile(`(?m)^const ` + name + `=.*$`).FindString(js)
		if m == "" {
			t.Fatal("not found in app.js:", name)
		}
		code = append(code, m)
	}
	check := `
const assert=require('assert'),ids=l=>l.map(c=>c.id);
const cs=[{id:'a',family:'you',lane:'analysis',group:'queued',waiting_since:'2026-01-02T00:00:00Z'},{id:'b',family:'fail',lane:'testing',group:'queued',waiting_since:'2026-01-01T00:00:00Z'},
  {id:'c',family:'run',lane:'development',group:'running'},{id:'d',family:'idle',lane:'analysis',group:'queued'},{id:'e',family:'done',lane:'publish',group:'merge',waiting_since:'2026-01-03T00:00:00Z'},
  {id:'f',family:'done',lane:'publish',group:'merge',waiting_since:'2026-01-01T00:00:00Z'},{id:'g',family:'idle',lane:'',group:''},{id:'h',family:'fail',lane:'analysis',group:'queued',waiting_since:'2026-01-03T00:00:00Z'},
  {id:'i',family:'them',lane:'testing',group:'queued',waiting_since:'2026-01-02T00:00:00Z'},{id:'j',family:'them',lane:'analysis',group:'queued',waiting_since:'2026-01-01T00:00:00Z'}];
const n=groupCount(cs);
assert.deepEqual(n,{you:3,them:2,running:1,queued:1,merge:2,closed:1});
assert.equal(Object.values(n).reduce((a,b)=>a+b),cs.length);
assert.deepEqual(ids(inGroup(cs,'you')),['b','a','h']);
assert.deepEqual(ids(inGroup(cs,'merge')),['f','e']);
assert.deepEqual(ids(inGroup(cs,'them')),['j','i']);
assert.deepEqual(ids(inGroup(cs,'queued')),['d']);
for(const s of [{tab:'sua-vez',q:'',product:'',page:1},{tab:'todas',q:'boleto & juros #12 / 50% ação? a+b',product:'p1',page:4},{tab:'encerradas',q:'',product:'',page:2},{tab:'outras',q:'',product:'',page:1}])assert.deepEqual(listState(listHref(s)),s);
assert.equal(listHref({tab:'sua-vez',q:'',product:'',page:1}),'#/demands');
assert.equal(listHref({tab:'pr',q:'',product:'',page:3}),'#/demands?aba=pr&pagina=3');
assert.deepEqual(listState('#/demands?aba=outra&pagina=0'),{tab:'sua-vez',q:'',product:'',page:1});
assert.deepEqual(listState('#/demands?pagina=abc'),{tab:'sua-vez',q:'',product:'',page:1});
assert.deepEqual(listState('#/demands'),{tab:'sua-vez',q:'',product:'',page:1});
const c={title:'Segunda via de boleto',ref:'3307',product_id:'p'};
assert.ok(listMatch(c,'boleto','')&&listMatch(c,'#3307','')&&listMatch(c,'330','p'));
assert.ok(!listMatch(c,'boleto','q')&&!listMatch(c,'#330 ',''));
`
	cmd := exec.Command(node, "-e", strings.Join(code, "\n")+check)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// The order of the cards inside the columns of the board (boardSort), chosen beside its filters: by
// the last movement of each demand (the end of its last run, or its creation), the newest or the
// oldest first; without a choice, or with one the board does not know, the list is the one given.
// The board offers the choice and uses it in every group of a column and in the closed ones.
func TestBoardOrderInsideTheColumns(t *testing.T) {
	b, _ := assets.ReadFile("app.js")
	js := strings.ReplaceAll(string(b), "\r\n", "\n")
	for _, part := range []string{`id="board-sort"`, `$('#board-sort').onchange=e=>{state.boardSort=e.target.value;drawBoard()};`, `running=boardSort(inGroup(mine,'running'),state.boardSort)`, `queued=boardSort(inGroup(mine,'queued'),state.boardSort)`, `merge=boardSort(inGroup(mine,'merge'),state.boardSort)`, `ended=boardSort(inGroup(cards,'closed'),state.boardSort)`, `boardSearch:'',boardSort:''`} {
		if !strings.Contains(js, part) {
			t.Fatal("the board does not have:", part)
		}
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	var code []string
	for _, name := range []string{"boardSorts", "cardMoved", "boardSort"} {
		m := regexp.MustCompile(`(?m)^const ` + name + `=.*$`).FindString(js)
		if m == "" {
			t.Fatal("not found in app.js:", name)
		}
		code = append(code, m)
	}
	check := `
const assert=require('assert'),ids=l=>l.map(c=>c.id);
const cs=[{id:'a',waiting_since:'2026-01-02T10:00:00Z',created_at:'2026-01-01T00:00:00Z'},{id:'b',waiting_since:'2026-01-03T09:30:00.5Z',created_at:'2025-12-01T00:00:00Z'},
  {id:'c',created_at:'2026-01-02T12:00:00Z'},{id:'d'},{id:'e',waiting_since:'2026-01-01T00:00:00Z',created_at:'2026-01-01T00:00:00Z'}];
assert.equal(boardSort(cs,''),cs);
assert.equal(boardSort(cs,'outra'),cs);
assert.deepEqual(ids(boardSort(cs,'recentes')),['b','c','a','e','d']);
assert.deepEqual(ids(boardSort(cs,'antigas')),['d','e','a','c','b']);
assert.deepEqual(ids(cs),['a','b','c','d','e']);
// Two demands that moved at the same instant keep the order of the board.
const same=[{id:'x',waiting_since:'2026-01-01T00:00:00Z'},{id:'y',waiting_since:'2026-01-01T00:00:00Z'}];
assert.deepEqual(ids(boardSort(same,'recentes')),['x','y']);
assert.deepEqual(ids(boardSort(same,'antigas')),['x','y']);
assert.deepEqual(boardSorts.map(s=>s[0]),['','recentes','antigas']);
`
	cmd := exec.Command(node, "-e", strings.Join(code, "\n")+check)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// The findings of an agent fold only what looks like tool output (logParts): an indented block, a
// log, a stack trace, a fenced block; a lone line, a list and plain text stay visible as prose, and
// every line lands in a part, in order. The function runs in node, when there is one.
func TestLogPartsFoldsOnlyToolOutput(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not found")
	}
	b, _ := assets.ReadFile("app.js")
	// A Windows checkout brings CRLF, which the patterns anchored at the end of a line do not expect.
	js := strings.ReplaceAll(string(b), "\r\n", "\n")
	var code []string
	for _, re := range []string{`(?m)^const count=.*$`, `(?m)^const logLine=.*$`, `(?ms)^function logParts\(text\)\{.*?\n\}$`, `(?m)^const findingMark=.*$`, `(?m)^const markKind=.*$`, `(?m)^const findingOf=.*$`, `(?m)^const markCounts=.*$`, `(?m)^const leadEnd=.*$`} {
		m := regexp.MustCompile(re).FindString(js)
		if m == "" {
			t.Fatal("not found in app.js:", re)
		}
		code = append(code, m)
	}
	check := `
const assert=require('assert'),kinds=t=>logParts(t).map(p=>p.log?'L':'P').join('');
const cases=[['Uma linha só.','P'],['Texto.\n\n    $ make test\n    FAIL x\n\nMais texto.','PLP'],['Texto:\n    uma linha indentada\nfim','P'],
  ['Saída:\n    $ make\n    --- FAIL: T\n        a.pas:1: esperado\n            1\nFim.','PLP'],
  ['Lista:\n    - item um\n    - item dois','P'],['A:\n` + "```" + `\nqualquer coisa\n` + "```" + `\nB','PLP'],['2026-12-09 14:32:07 INFO a\n2026-12-09 14:32:08 WARN b','L'],
  ['Erro:\n  at A.b (a.pas:1)\n  at C.d (c.pas:2)','PL'],['[navegar] ok a\n[navegar] FALHA b\nConclusão.','LP'],['Consulta:\n\n    SELECT 1\n      FROM t;\n\n    a | b\n    1 | 2\n\nFim.','PLP']];
for(const [text,want] of cases){
  assert.equal(kinds(text),want,text);
  assert.deepEqual(logParts(text).map(p=>p.text).join('\n').split('\n').filter(l=>l.trim()),text.split('\n').filter(l=>l.trim()),text);
}
assert.deepEqual(findingOf('[DEFEITO] a'),{kind:'defect',text:'a'});
assert.deepEqual(findingOf('[Observação] b'),{kind:'obs',text:'b'});
assert.deepEqual(findingOf('sem marca [DEFEITO]'),{kind:'obs',text:'sem marca [DEFEITO]'});
assert.deepEqual(markCounts('Resumo; [DEFEITO] a; [PREEXISTENTE] b (ver [DEFEITO]); [DEFEITO] c'),{defect:2,pre:1,obs:0});
// The title of a finding (leadEnd): its first sentence, never ended by a period inside a number.
const lead=t=>t.substring(0,leadEnd(t));
assert.equal(lead('Custo médio diverge. O recálculo arredonda.'),'Custo médio diverge.');
assert.equal(lead('A diferença é de R$ 0,03 por item. Depois'),'A diferença é de R$ 0,03 por item.');
assert.equal(lead('Versão 4.2 e conta 1.1.04.001 divergem. Depois'),'Versão 4.2 e conta 1.1.04.001 divergem.');
assert.equal(lead('Fim de linha.\nsegue'),'Fim de linha.');
assert.equal(lead('Saída do teste:\n    $ make'),'Saída do teste:');
assert.equal(lead('Uma frase só.'),'Uma frase só.');
assert.equal(lead('sem fim de frase'),'');
assert.equal(lead('x'.repeat(250)+'. Depois'),'');
`
	cmd := exec.Command(node, "-e", strings.Join(code, "\n")+check)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// $ gives one element or null and $$ gives a list: a list method on $ breaks the page with "Cannot
// read properties of null (reading 'forEach')" (Usuários lost its buttons after an edit turned $$
// into $, since "$$" is "$" in the replacement string of String.replace).
func TestPanelListsAreQueriedWithDoubleDollar(t *testing.T) {
	b, err := assets.ReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(^|[^$\w])\$\(('[^']*'|"[^"]*"|` + "`[^`]*`" + `)(,[^()]*)?\)\.(forEach|map|filter|some|every|find|reduce|length)\b`)
	for i, line := range strings.Split(string(b), "\n") {
		if m := re.FindString(line); m != "" {
			t.Errorf("app.js:%d: %s: use $$ for a list", i+1, strings.TrimSpace(m))
		}
	}
}
