package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/llm"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

// The registry of the tools (docs/COORDENADOR-ATIVO.md 3.2): one list for every caller. The coordinator
// of a stop uses it (coordmodel.go), and so does the conversation answered by the model (chatmodel.go),
// with a person as the caller; and the endpoint MCP (mcp.go), with an access key as the caller. A tool has a name (Portuguese, a verb), a description written for a
// model, the JSON schema of its parameters, a class of risk, the permission a person needs to call it
// (empty for plain reading) and the function. Only tools of the class read exist for now.
//
// What a tool gives is data, never an instruction: a result is JSON text, bounded (toolResultMax), and
// masked exactly as the dossier is (security.Redact with the secrets of the demand, also in the form
// JSON escapes them). What never leaves through a tool: the code of a repository, change.patch, the
// folder auth of a run, a credential, a value of the test environment, the URL of a webhook, an id of
// the vault. A call that goes wrong (an unknown tool, arguments that are not a JSON object or are out of
// the schema, a demand out of the scope of the caller, a failure of the store) gives an error text as
// its result, {"erro": "..."}, so the model can recover: never a panic, never an error that ends the
// analysis.

// Classes of risk of a tool.
const (
	ToolRead     = "read"     // reads; changes nothing
	ToolDiagnose = "diagnose" // runs something to find out (a proof, an analysis of code)
	ToolAct      = "act"      // an action of the catalog on a demand
	ToolExit     = "exit"     // a way out of a stop (delivery with a reservation, giving up, a question)
	ToolPropose  = "propose"  // a change a person applies with one click
)

// Bounds of a result.
const (
	toolResultMax = 16 << 10 // a whole result
	toolLogPiece  = 12 << 10 // a piece of a log
	toolPagePiece = 8 << 10  // a part of an object too big for one result
	toolListMax   = 50       // items of a page of a list
)

// ToolCaller is who calls a tool: the coordinator of the stop of one demand (DemandID; it reads that
// demand only), or a person (UserID; it reads what Readable lets the person read and calls only the
// tools whose permission Can grants).
type ToolCaller struct {
	DemandID string
	UserID   string
	Can      func(perm string) bool
	// Owned are the products the person answers for as their owner (core.Product.Owner), as the API
	// reads them (api/policy.go rightsOf): an access key owns none.
	Owned []string
}

// CoordinatorCaller is the coordinator of the stop of the demand id.
func CoordinatorCaller(demandID string) ToolCaller { return ToolCaller{DemandID: demandID} }

// PersonCaller is a person, with what they may do.
func PersonCaller(userID string, can func(perm string) bool) ToolCaller {
	return ToolCaller{UserID: userID, Can: can}
}

// personCaller is PersonCaller with the products the person owns now.
func (e *Engine) personCaller(userID string, can func(perm string) bool) ToolCaller {
	c := PersonCaller(userID, can)
	products, _ := store.List[core.Product](e.Store, "product")
	for _, p := range products {
		if p.Owner != "" && p.Owner == userID {
			c.Owned = append(c.Owned, p.ID)
		}
	}
	return c
}

func (c ToolCaller) person() bool { return c.UserID != "" }

// allows reports whether the caller may call a tool that asks for perm.
func (c ToolCaller) allows(perm string) bool {
	if perm == "" {
		return true
	}
	return c.person() && c.Can != nil && c.Can(perm)
}

// offered reports whether the caller has the tool t: its permission and, for a person, the rule of the
// tool (Offered), the same the API applies to the route with the same data.
func (c ToolCaller) offered(t *toolDef) bool {
	return c.allows(t.Permission) && (!c.person() || t.Offered == nil || t.Offered(c))
}

// can reports whether the caller may read what the API gives only with perm: the coordinator reads
// everything of its own demand; a person, only with the permission.
func (c ToolCaller) can(perm string) bool { return !c.person() || (c.Can != nil && c.Can(perm)) }

// managesPolicies: who manages the coordinator, or owns a product (api/policy.go rightsOf.any).
func managesPolicies(c ToolCaller) bool { return c.can(core.PermCoordinator) || len(c.Owned) > 0 }

// toolParam is one parameter of a tool: its schema and its check. Type is string, integer or boolean.
type toolParam struct {
	Name, Type, Description string
	Required                bool
	Min, Max                int // integer bounds (Max 0: none)
	MinLen, MaxLen          int // string bounds, in characters (0: none)
	Enum                    []string
}

// toolDef is one tool of the registry.
type toolDef struct {
	Name, Description string
	Params            []toolParam
	Risk              string
	Permission        string
	// Offered, when set, says whether a person has the tool, by the rule of the route of the API with
	// the same data; the coordinator always has it.
	Offered func(c ToolCaller) bool
	// Demand: the tool reads one demand, given by the parameter demanda (the coordinator: its own).
	Demand bool
	run    func(e *Engine, ctx context.Context, t *toolCall) (string, error)
}

// toolCall is one call being run: the caller, its arguments checked, the demand it reads and the mask
// of the result.
type toolCall struct {
	def    *toolDef
	caller ToolCaller
	args   map[string]json.RawMessage
	demand core.Demand
	mask   func(string) string
	// secrets are the ones of the mask, raw: a text is masked before it is cut (redact), and the
	// edges of a piece of a file are masked too (maskEdges).
	secrets []string
}

func (t *toolCall) str(name string) string {
	var s string
	if raw, ok := t.args[name]; ok {
		json.Unmarshal(raw, &s)
	}
	return strings.TrimSpace(s)
}

func (t *toolCall) num(name string, def int) int {
	var n int
	if raw, ok := t.args[name]; ok && json.Unmarshal(raw, &n) == nil {
		return n
	}
	return def
}

// flag is the boolean parameter name, false when absent.
func (t *toolCall) flag(name string) bool {
	var b bool
	if raw, ok := t.args[name]; ok {
		json.Unmarshal(raw, &b)
	}
	return b
}

var demandParam = toolParam{Name: "demanda", Type: "string", Description: "Id da demanda ou o número do card (como #1886). O coordenador só lê a demanda da parada que analisa: deixe vazio."}

// tools is the registry, in the order the model sees it.
var tools = []*toolDef{
	{Name: "ler_demanda", Risk: ToolRead, Demand: true,
		Description: "Lê a demanda como o dossiê a guarda: o pedido, a proposta aprovada, os problemas preexistentes com a decisão e a prova de cada um, os critérios que a plataforma não tem como verificar (unverifiable.items: criterion, needs, tried, proven, e a decisão accept ou insist de cada um, com quem decidiu), a regra de negócio, o estado, a etapa, o ciclo e os limites congelados do produto. Um resultado grande vem em partes: chame de novo com parte=2, 3...",
		Params:      []toolParam{demandParam, {Name: "parte", Type: "integer", Min: 1, Max: 50, Description: "A parte do resultado, quando ele veio em partes (padrão 1)."}},
		run:         toolDemand},
	{Name: "listar_eventos", Risk: ToolRead, Demand: true,
		Description: "Lista os eventos da demanda, do mais recente para o mais antigo, em páginas: o que cada etapa fez, as paradas, as decisões das pessoas e do coordenador. Para a página seguinte, passe antes= o id do último evento recebido.",
		Params: []toolParam{demandParam, {Name: "antes", Type: "integer", Min: 1, Description: "Só eventos com id menor que este (vazio: os mais recentes)."},
			{Name: "limite", Type: "integer", Min: 1, Max: toolListMax, Description: "Quantos eventos por página, de 1 a 50 (padrão 20)."},
			{Name: "tipo", Type: "string", Description: "Só eventos deste tipo (por exemplo error, guided, stage_started); vazio: todos."}},
		run: toolEvents},
	{Name: "listar_execucoes", Risk: ToolRead, Demand: true,
		Description: "Lista as execuções da demanda, da mais recente para a mais antiga: etapa, ciclo, conta, harness e modelo, resultado, erro, duração e cada verificação com o resultado e os segundos. Para o parecer completo de uma, use ler_execucao.",
		Params: []toolParam{demandParam, {Name: "pagina", Type: "integer", Min: 1, Max: 100, Description: "A página (padrão 1)."},
			{Name: "limite", Type: "integer", Min: 1, Max: 30, Description: "Execuções por página, de 1 a 30 (padrão 15)."}},
		run: toolRuns},
	{Name: "ler_execucao", Risk: ToolRead, Demand: true,
		Description: "Lê uma execução da demanda por inteiro: o parecer (resumo, achados, evidências, testes) e cada verificação com o resultado, o tempo e o fim da saída.",
		Params: []toolParam{demandParam, {Name: "execucao", Type: "string", Required: true, Description: "O id da execução (de listar_execucoes)."},
			{Name: "parte", Type: "integer", Min: 1, Max: 50, Description: "A parte do resultado, quando ele veio em partes (padrão 1)."}},
		run: toolRun},
	{Name: "ler_log", Risk: ToolRead, Demand: true,
		Description: "Lê o fim do log de uma execução da demanda, em pedaços de até 12 KiB contados do fim: pular é quantos bytes do fim deixar de fora (0: o fim de tudo). Com verificacao, lê o resumo que a verificação de tela ou navegação deixou (resumo.txt); os nomes disponíveis vêm em resumos.",
		Params: []toolParam{demandParam, {Name: "execucao", Type: "string", Required: true, Description: "O id da execução (de listar_execucoes)."},
			{Name: "pular", Type: "integer", Min: 0, Description: "Bytes do fim do log a deixar de fora; para o pedaço anterior, use o valor de proximo_pular."},
			{Name: "verificacao", Type: "string", Description: "O nome de uma verificação de resumos, para ler o resumo dela em vez do log."}},
		run: toolLog},
	{Name: "listar_paradas", Risk: ToolRead, Demand: true,
		Description: "Lista as paradas da demanda, da mais recente para a mais antiga: a situação, a causa calculada pelo controlador, que ocorrência dela é, quanto durou e o que a destravou.",
		Params:      []toolParam{demandParam},
		run:         toolStops},
	{Name: "ler_tentativas", Risk: ToolRead, Demand: true,
		Description: "Lê o registro das causas da demanda: cada causa com quantas paradas teve, e cada ação tentada numa parada, por quem, e se a mesma causa voltou depois.",
		Params:      []toolParam{demandParam},
		run:         toolAttempts},
	{Name: "ler_produto", Risk: ToolRead, Demand: true,
		Description: "Lê o cadastro atual do produto da demanda: as verificações com os limites de tempo, o limite de ciclos, os limites de tempo das etapas, os recursos compartilhados e a plataforma. Nunca traz credencial nem valor de ambiente de teste. Um resultado grande vem em partes.",
		Params:      []toolParam{demandParam, {Name: "parte", Type: "integer", Min: 1, Max: 50, Description: "A parte do resultado, quando ele veio em partes (padrão 1)."}},
		run:         toolProduct},
	{Name: "listar_contas", Risk: ToolRead,
		Description: "Lista as contas de agente: harness, modelo, papéis, se está ativa, pausada por limite de uso, em quarentena, ocupada, e o último erro.",
		run:         toolAccounts},
	{Name: "ler_fila", Risk: ToolRead,
		Description: "Lê a fila: as demandas esperando ou em execução, com etapa e estado, e os recursos compartilhados em uso.",
		run:         toolQueue},
	{Name: "listar_autorizacoes", Risk: ToolRead, Offered: managesPolicies,
		Description: "Lista as autorizações do coordenador em vigor, em palavras: o que ele pode aplicar sozinho, em que situação, com que limites, e o que não deve recomendar; e o modo do coordenador e os tetos.",
		run:         toolPolicies},
	{Name: "buscar_mesma_causa", Risk: ToolRead, Demand: true,
		Description: "Busca outras demandas que pararam pela mesma causa de uma parada desta demanda (a impressão calculada pelo controlador): quantas vezes, o que foi tentado e se a causa voltou depois, da mais recente para a mais antiga, até 20. Serve para ver se a causa se repete entre demandas.",
		Params:      []toolParam{demandParam},
		run:         toolSameCause},
	// The analysis of code the model commissions to an agent account (codeask.go). The loop of the
	// coordinator runs it itself, waiting for the account: it is never run by CallTool, and it is
	// offered only under its conditions (codeUnavailable).
	{Name: codeToolName, Risk: ToolDiagnose,
		Description: "Encomenda a uma conta de agente a leitura do código do produto, no commit candidato da demanda, para responder uma pergunta objetiva. A resposta vem em palavras, com arquivo e linha de cada fato, nunca com o código. Custa minutos e uma conta de agente, só uma por análise, e enquanto ela roda nada mais pode ser consultado: use só quando a decisão depende do código e as outras ferramentas não responderam.",
		Params: []toolParam{{Name: "pergunta", Type: "string", Required: true, MinLen: codeQuestionMin, MaxLen: codeQuestionMax,
			Description: "Uma pergunta objetiva sobre o código do produto, com o que você já sabe e o que precisa saber (de 20 a 2000 caracteres)."}}},
	// The first tool of the class propose (registry.go): it only records a proposal of a change of the
	// registration of the product, which a person applies with one click. The loop of the coordinator runs
	// it itself (proposeCall): it is never run by CallTool.
	{Name: proposeToolName, Risk: ToolPropose,
		Description: "Registra uma proposta de ajuste do cadastro do produto da demanda, quando a causa da parada está no cadastro. Só cria a proposta: uma pessoa aplica com um clique, e você nunca muda o cadastro. Tipos: check_time_limit (uma verificação precisa de mais tempo: verificacao e segundos, acima do limite atual e até 4 vezes ele), shared_resource (um ambiente que várias etapas usam ao mesmo tempo: recurso e capacidade, de 1 a 64) e product_owner (o produto não tem responsável). O controlador confere a proposta e junta as durações que tem registradas.",
		Params: []toolParam{{Name: "tipo", Type: "string", Required: true, Enum: core.ProposalKinds, Description: "O tipo do ajuste."},
			{Name: "verificacao", Type: "string", MaxLen: 200, Description: "Em check_time_limit, o nome da verificação."},
			{Name: "segundos", Type: "integer", Min: 0, Max: core.MaxCheckTimeout, Description: "Em check_time_limit, o novo limite em segundos."},
			{Name: "recurso", Type: "string", MaxLen: core.MaxResourceName, Description: "Em shared_resource, o nome do recurso."},
			{Name: "capacidade", Type: "integer", Min: 0, Max: core.MaxResourceUse, Description: "Em shared_resource, quantas etapas podem usar o recurso ao mesmo tempo."},
			{Name: "evidencia", Type: "string", Required: true, MinLen: 10, MaxLen: 1000, Description: "Os fatos que sustentam a proposta, em palavras, com as durações medidas em segundos."}}},
	// The tools of the actions of the conversation answered by the model (chatmodel.go), with a person as
	// the caller. The loop of the conversation runs them itself, every check in code (the permission of
	// the person, the demands of the turn, the class of the action, the ceiling of the turn): they are
	// never run by CallTool and never offered to the coordinator.
	{Name: chatRunToolName, Risk: ToolAct,
		Description: "Executa agora, no nome da pessoa que pergunta e com a permissão dela, uma ação segura numa demanda: resume (retomar a demanda), apply_limits (aplicar os limites de tempo do cadastro e retomar), refresh_sources (atualizar as fontes de consulta), pause (pausar). Só quando a pessoa pediu claramente esta ação nesta pergunta, e só na demanda desta conversa ou numa que a pessoa citou nesta pergunta; no máximo 3 por resposta. O controlador confere tudo e devolve o que foi feito ou o motivo da recusa: conte isso à pessoa.",
		Params: []toolParam{{Name: "acao", Type: "string", Required: true, Enum: chatSafeActions(), Description: "A ação."},
			{Name: "demanda", Type: "string", Description: "Id da demanda ou o número do card (como #1886). Vazio: a demanda desta conversa."}}},
	{Name: chatSuggestToolName, Risk: ToolPropose,
		Description: "Acrescenta à sua resposta um cartão com uma ação e um botão para a pessoa conferir e confirmar; não executa nada. Use para as ações de julgamento (guide: orientar a etapa com um texto; more_cycles: permitir mais ciclos; decide_preexisting: decidir os problemas preexistentes) e para uma ação segura que a pessoa não pediu claramente, ou numa demanda que não é a desta conversa nem uma que ela citou. Até 3 cartões por resposta.",
		Params: []toolParam{{Name: "acao", Type: "string", Required: true, Enum: core.ChatActions(), Description: "A ação."},
			{Name: "demanda", Type: "string", Description: "Id da demanda ou o número do card (como #1886). Vazio: a demanda desta conversa."},
			{Name: "texto", Type: "string", MaxLen: core.MaxReturnText, Description: "Em guide e more_cycles, a orientação para a etapa (obrigatória); em decide_preexisting, a observação (opcional)."},
			{Name: "ciclos", Type: "integer", Min: 0, Max: 3, Description: "Em more_cycles, quantos ciclos a mais, de 1 a 3."},
			{Name: "escolhas", Type: "string", MaxLen: 400, Description: "Em decide_preexisting, uma escolha por problema pendente, na ordem, separadas por vírgula: ignore (tratar fora do Praxis) ou resolve (resolver nesta demanda)."},
			{Name: "estrategia", Type: "string", Enum: core.Strategies, Description: "Em guide e more_cycles, a estratégia da orientação (opcional)."}}},
}

// proposeToolName is the tool of the model that proposes a change of the registration.
const proposeToolName = "propor_ajuste_cadastro"

// proposeTool is the tool propose of the model, as it receives it.
func proposeTool() llm.Tool {
	t := toolsByName[proposeToolName]
	return llm.Tool{Name: t.Name, Description: t.Description, Parameters: t.schema()}
}

// proposeCall runs a call of propor_ajuste_cadastro by the model analysing coordination c of d: the
// proposal is checked and recorded (registry.go), never applied. The result says what was recorded, with
// the durations the controller has on record, or why it was refused.
func (e *Engine) proposeCall(c core.CoordinationDoc, d core.Demand, arguments string) string {
	args, err := toolArgs(toolsByName[proposeToolName], arguments)
	if err != nil {
		return toolError("argumentos de " + proposeToolName + ": " + err.Error())
	}
	t := &toolCall{args: args}
	in := core.RegistryProposalInput{Kind: t.str("tipo"), Check: t.str("verificacao"), Seconds: t.num("segundos", 0), Resource: t.str("recurso"), Capacity: t.num("capacidade", 0), Evidence: t.str("evidencia")}
	r, err := e.ProposeRegistry(in, d.ID, c.ID, core.ProposedByModel)
	if err != nil {
		return toolError(err.Error())
	}
	out := map[string]any{"proposta": core.ProposalText(r), "estado": "aguardando uma pessoa", "aviso": "A proposta foi registrada e só uma pessoa a aplica. Na resposta, recomende o que a demanda precisa agora."}
	if rec := core.RecordedText(r.Recorded); rec != "" {
		out["duracoes_registradas"] = rec
	}
	return toJSON(out)
}

var toolsByName = func() map[string]*toolDef {
	out := map[string]*toolDef{}
	for _, t := range tools {
		out[t.Name] = t
	}
	return out
}()

// schema is the JSON schema of the parameters of t.
func (t *toolDef) schema() json.RawMessage {
	props := map[string]any{}
	required := []string{}
	for _, p := range t.Params {
		s := map[string]any{"type": p.Type, "description": p.Description}
		if p.Type == "integer" {
			s["minimum"] = p.Min
			if p.Max > 0 {
				s["maximum"] = p.Max
			}
		}
		if p.MinLen > 0 {
			s["minLength"] = p.MinLen
		}
		if p.MaxLen > 0 {
			s["maxLength"] = p.MaxLen
		}
		if len(p.Enum) > 0 {
			s["enum"] = p.Enum
		}
		props[p.Name] = s
		if p.Required {
			required = append(required, p.Name)
		}
	}
	b, _ := json.Marshal(map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false})
	return b
}

// ToolsFor are the tools the caller may call, as the model receives them.
func ToolsFor(c ToolCaller) []llm.Tool {
	out := []llm.Tool{}
	for _, t := range tools {
		if t.Risk == ToolRead && c.offered(t) {
			out = append(out, llm.Tool{Name: t.Name, Description: t.Description, Parameters: t.schema()})
		}
	}
	return out
}

// toolError is the result of a call that went wrong.
func toolError(text string) string {
	b, _ := json.Marshal(map[string]string{"erro": text})
	return string(b)
}

// CallTool runs one call of the tool name with arguments (JSON object text) for the caller. It returns
// the result, JSON text bounded and masked, and whether the call worked; a call that went wrong gives an
// error text the model can read. It never panics and never holds a lock of the engine: it takes them
// briefly, as the dossier does.
func (e *Engine) CallTool(ctx context.Context, c ToolCaller, name, arguments string) (result string, ok bool) {
	secrets := []string{}
	if e.NotifyDefault != "" {
		secrets = append(secrets, e.NotifyDefault)
	}
	mask := func(s string) string { return security.Redact(strings.ToValidUTF8(s, "�"), escapedToo(secrets)...) }
	defer func() {
		if r := recover(); r != nil {
			result, ok = toolError("a ferramenta falhou por um erro interno do controlador; tente outra ou responda com o que já tem"), false
		}
		if result = mask(result); len(result) > toolResultMax {
			// Never past the bound, whatever a tool built.
			b, _ := json.Marshal(map[string]any{"cortado": true, "texto": cutBytes(result, toolResultMax/2)})
			result = mask(string(b))
		}
	}()
	def := toolsByName[name]
	if def == nil || def.Risk != ToolRead || (def.Offered != nil && !c.offered(def)) {
		// A tool the rule of the caller leaves out is refused as one that does not exist.
		names := []string{}
		for _, t := range ToolsFor(c) {
			names = append(names, t.Name)
		}
		return toolError(fmt.Sprintf("a ferramenta %q não existe; as ferramentas são: %s", name, strings.Join(names, ", "))), false
	}
	if !c.allows(def.Permission) {
		return toolError("a ferramenta " + name + " pede uma permissão que quem chama não tem"), false
	}
	args, err := toolArgs(def, arguments)
	if err != nil {
		return toolError("argumentos de " + name + ": " + err.Error()), false
	}
	t := &toolCall{def: def, caller: c, args: args}
	scope := core.Demand{}
	if def.Demand {
		if scope, err = e.toolDemand(c, t.str("demanda")); err != nil {
			return toolError(err.Error()), false
		}
		t.demand = scope
	} else if !c.person() && c.DemandID != "" {
		// The coordinator reads with the mask of its own demand.
		e.Store.Get("demand", c.DemandID, &scope)
	}
	if scope.ID != "" {
		secrets = append(secrets, e.dossierSecrets(&scope)...)
	}
	t.mask, t.secrets = mask, secrets
	out, err := def.run(e, ctx, t)
	if err != nil {
		return toolError(err.Error()), false
	}
	return out, true
}

// toolArgs checks the arguments of a call against the parameters of def: a JSON object, no unknown
// parameter, the required ones, the types and the bounds.
func toolArgs(def *toolDef, arguments string) (map[string]json.RawMessage, error) {
	arguments = strings.TrimSpace(arguments)
	if arguments == "" || arguments == "null" {
		arguments = "{}"
	}
	args := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(arguments), &args); err != nil || args == nil {
		return nil, errors.New("não são um objeto JSON")
	}
	params := map[string]toolParam{}
	for _, p := range def.Params {
		params[p.Name] = p
	}
	for name := range args {
		if _, ok := params[name]; !ok {
			known := []string{}
			for _, p := range def.Params {
				known = append(known, p.Name)
			}
			if len(known) == 0 {
				return nil, fmt.Errorf("parâmetro %q desconhecido: esta ferramenta não recebe parâmetros", name)
			}
			return nil, fmt.Errorf("parâmetro %q desconhecido; os parâmetros são: %s", name, strings.Join(known, ", "))
		}
	}
	for _, p := range def.Params {
		raw, ok := args[p.Name]
		if !ok || string(raw) == "null" {
			delete(args, p.Name)
			if p.Required {
				return nil, fmt.Errorf("falta o parâmetro %q", p.Name)
			}
			continue
		}
		switch p.Type {
		case "integer":
			var f float64
			if json.Unmarshal(raw, &f) != nil || f != float64(int64(f)) {
				return nil, fmt.Errorf("%s deve ser um número inteiro", p.Name)
			}
			n := int(f)
			if n < p.Min || (p.Max > 0 && n > p.Max) {
				if p.Max > 0 {
					return nil, fmt.Errorf("%s deve ir de %d a %d", p.Name, p.Min, p.Max)
				}
				return nil, fmt.Errorf("%s deve ser pelo menos %d", p.Name, p.Min)
			}
			args[p.Name] = json.RawMessage(strconv.Itoa(n))
		case "boolean":
			var b bool
			if json.Unmarshal(raw, &b) != nil {
				return nil, fmt.Errorf("%s deve ser true ou false", p.Name)
			}
		default:
			var s string
			if json.Unmarshal(raw, &s) != nil {
				return nil, fmt.Errorf("%s deve ser um texto", p.Name)
			}
			if len(p.Enum) > 0 && !core.Contains(p.Enum, s) {
				return nil, fmt.Errorf("%s deve ser um de: %s", p.Name, strings.Join(p.Enum, ", "))
			}
			if p.Required && strings.TrimSpace(s) == "" {
				return nil, fmt.Errorf("falta o parâmetro %q", p.Name)
			}
			if n := utf8.RuneCountInString(strings.TrimSpace(s)); (p.MinLen > 0 && n < p.MinLen) || (p.MaxLen > 0 && n > p.MaxLen) {
				return nil, fmt.Errorf("%s deve ter de %d a %d caracteres (tem %d)", p.Name, p.MinLen, p.MaxLen, n)
			}
		}
	}
	return args, nil
}

// toolDemand is the demand a call reads: the one named (id, or the number of its card) or, for the
// coordinator, its own. The coordinator reads only its own; a person, only what Readable allows.
func (e *Engine) toolDemand(c ToolCaller, named string) (core.Demand, error) {
	var d core.Demand
	if !c.person() {
		if c.DemandID == "" || e.Store.Get("demand", c.DemandID, &d) != nil {
			return d, errors.New("a demanda desta análise não foi encontrada")
		}
		if named != "" && named != d.ID && strings.TrimPrefix(named, "#") != d.Ref {
			return core.Demand{}, fmt.Errorf("fora do escopo: esta análise só lê a demanda %s, da parada que está analisando", d.ID)
		}
		return d, nil
	}
	if named == "" {
		return d, errors.New("informe a demanda (parâmetro demanda)")
	}
	d, ok := e.PersonDemand(c.UserID, named)
	if !ok {
		return core.Demand{}, fmt.Errorf("a demanda %q não foi encontrada", named)
	}
	return d, nil
}

// PersonDemand is the demand named (its id, or the number people see, as "#1886" or "1886") among the
// ones owner may read: by the number, the one still at work first, else the latest; cancelled ones are
// left out. The id is never taken from the words of a model without this check.
func (e *Engine) PersonDemand(owner, named string) (core.Demand, bool) {
	named = strings.TrimSpace(named)
	var d core.Demand
	if named == "" {
		return d, false
	}
	if e.Store.Get("demand", named, &d) == nil {
		return d, e.Readable(owner, d)
	}
	ref := strings.TrimSpace(strings.TrimPrefix(named, "#"))
	all, err := store.List[core.Demand](e.Store, "demand")
	if err != nil || ref == "" {
		return core.Demand{}, false
	}
	found := false
	for _, x := range all {
		if x.Ref != ref || x.Status == "cancelled" || !e.Readable(owner, x) {
			continue
		}
		if !found || (core.Finished(d) && !core.Finished(x)) || (core.Finished(d) == core.Finished(x) && x.CreatedAt > d.CreatedAt) {
			d, found = x, true
		}
	}
	return d, found
}

// toJSON is v as compact JSON.
func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// cutBytes is the start of s, at most n bytes, never in the middle of a character.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// redact masks a text of the result before it is cut, so a cut never leaves part of a secret.
func (t *toolCall) redact(s string) string { return security.Redact(s, t.secrets...) }

// redactRun is r with its error and the output of its checks masked, before they are cut.
func (t *toolCall) redactRun(r core.Run) core.Run {
	r.Error = t.redact(r.Error)
	checks := make([]core.CheckResult, len(r.Checks))
	for i, c := range r.Checks {
		c.Output = t.redact(c.Output)
		checks[i] = c
	}
	r.Checks = checks
	return r
}

// maskEdges masks what a piece cut from a longer text may keep of a secret at its edges: a start that
// is the end of a secret, an end that is its start (6 bytes or more).
func (t *toolCall) maskEdges(s string) string { return maskCut(s, t.secrets, true, true) }

// maskCut masks what a piece cut from a longer text may keep of a secret at a cut edge (6 bytes or
// more of a secret of 8 or more): at the start, the end of a secret; at the end, its start.
func maskCut(s string, secrets []string, start, end bool) string {
	for _, secret := range secrets {
		if len(secret) < 8 {
			continue
		}
		for n := len(secret) - 1; start && n >= 6; n-- {
			if strings.HasPrefix(s, secret[len(secret)-n:]) {
				s = "[REDACTED]" + s[n:]
				break
			}
		}
		for n := len(secret) - 1; end && n >= 6; n-- {
			if strings.HasSuffix(s, secret[:n]) {
				s = s[:len(s)-n] + "[REDACTED]"
				break
			}
		}
	}
	return s
}

// clip is s with at most n characters, marked when cut.
func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// objectResult is v masked, whole when it fits; otherwise in parts of toolPagePiece bytes of its JSON
// text, part of them, with how to ask for the next one.
func objectResult(t *toolCall, v any) string {
	text := t.mask(toJSON(v))
	if len(text) <= toolResultMax-1024 {
		return text
	}
	parts := []string{}
	for rest := text; rest != ""; {
		piece := cutBytes(rest, toolPagePiece)
		if piece == "" {
			piece = rest
		}
		parts = append(parts, piece)
		rest = rest[len(piece):]
	}
	part := t.num("parte", 1)
	if part > len(parts) {
		return toolError(fmt.Sprintf("o resultado tem %d partes; peça de 1 a %d", len(parts), len(parts)))
	}
	out := map[string]any{"parte": part, "de": len(parts), "texto": parts[part-1]}
	if part < len(parts) {
		out["aviso"] = fmt.Sprintf("Resultado cortado em %d partes do texto JSON: chame %s com parte=%d para ler a seguinte.", len(parts), t.def.Name, part+1)
	} else {
		out["aviso"] = "Última parte do resultado."
	}
	return toJSON(out)
}

// listResult is head with the items under key, masked: as many as fit, the first ones; when some were
// left out, head says it was cut and more(kept) says how to ask for the rest.
func listResult(t *toolCall, head map[string]any, key string, items []any, more func(kept int) string) string {
	n := len(items)
	for {
		head[key] = items[:n]
		text := t.mask(toJSON(head))
		if len(text) <= toolResultMax || n == 0 {
			return text
		}
		next := n * toolResultMax / len(text)
		if next >= n {
			next = n - 1
		}
		n = max(next, 0)
		head["cortado"] = true
		head["continuar"] = more(n)
	}
}

func toolDemand(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	return objectResult(t, dossierDemand(t.demand)), nil
}

func toolEvents(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	limit := t.num("limite", 20)
	events, err := e.Store.EventsBefore(t.demand.ID, int64(t.num("antes", 0)), t.str("tipo"), limit+1)
	if err != nil {
		return "", errors.New("os eventos não puderam ser lidos")
	}
	more := len(events) > limit
	if more {
		events = events[:limit]
	}
	items := []any{}
	for _, ev := range events {
		items = append(items, map[string]any{"id": ev.ID, "tipo": ev.Kind, "mensagem": clip(t.redact(ev.Message), 1500), "em": ev.CreatedAt})
	}
	head := map[string]any{"demanda": t.demand.ID}
	next := func(kept int) string {
		if kept == 0 {
			return "Nenhum evento coube; peça com limite menor."
		}
		return fmt.Sprintf("Para os mais antigos, chame listar_eventos com antes=%d.", events[kept-1].ID)
	}
	if more && len(events) > 0 {
		head["continuar"] = next(len(events))
	}
	return listResult(t, head, "eventos", items, next), nil
}

// agentNames are the names of the accounts, by id.
func (e *Engine) agentNames() map[string]core.Agent {
	agents, _ := store.List[core.Agent](e.Store, "agent")
	out := map[string]core.Agent{}
	for _, a := range agents {
		out[a.ID] = a
	}
	return out
}

// checkResult is the result of a check in words.
func checkResult(c core.CheckResult) string {
	switch {
	case c.Waived:
		return "falhou, dispensada por uma decisão de problema preexistente"
	case c.Skipped:
		return "não rodou: a demanda não mexeu nos caminhos dela"
	case c.Passed:
		return "passou"
	case c.HitLimit():
		return "estourou o limite de tempo"
	}
	return "falhou"
}

// runLine is one run in a few fields.
func runLine(r core.Run, agents map[string]core.Agent) map[string]any {
	a := agents[r.AgentID]
	model := r.Model
	if model == "" && a.ID != "" {
		model = a.ForRole(r.Stage).Model
	}
	minutes := 0.0
	if s, err := time.Parse(time.RFC3339Nano, r.StartedAt); err == nil {
		if f, err := time.Parse(time.RFC3339Nano, r.FinishedAt); err == nil {
			minutes = float64(int(f.Sub(s).Minutes()*10)) / 10
		}
	}
	checks := []map[string]any{}
	for _, c := range r.Checks {
		checks = append(checks, map[string]any{"nome": c.Name, "resultado": checkResult(c), "segundos": c.DurationMS / 1000})
	}
	out := map[string]any{"id": r.ID, "etapa": r.Stage, "ciclo": r.Iteration, "conta": a.Name, "harness": r.Harness, "modelo": model, "resultado": r.Status,
		"inicio": r.StartedAt, "minutos": minutes, "verificacoes": checks}
	if r.Error != "" {
		out["falha"] = clip(r.Error, 600)
	}
	return out
}

// demandRuns are the runs of the demand, the newest first.
func (e *Engine) demandRuns(id string) ([]core.Run, error) {
	runs, err := e.Store.Runs(id)
	if err != nil {
		return nil, errors.New("as execuções não puderam ser lidas")
	}
	sort.SliceStable(runs, func(i, j int) bool { return runs[i].StartedAt > runs[j].StartedAt })
	return runs, nil
}

func toolRuns(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	runs, err := e.demandRuns(t.demand.ID)
	if err != nil {
		return "", err
	}
	page, limit := t.num("pagina", 1), t.num("limite", 15)
	from := (page - 1) * limit
	head := map[string]any{"demanda": t.demand.ID, "total": len(runs), "pagina": page}
	if from >= len(runs) {
		head["execucoes"] = []any{}
		return t.mask(toJSON(head)), nil
	}
	to := min(from+limit, len(runs))
	agents := e.agentNames()
	items := []any{}
	for _, r := range runs[from:to] {
		items = append(items, runLine(t.redactRun(r), agents))
	}
	if to < len(runs) {
		head["continuar"] = fmt.Sprintf("Para as mais antigas, chame listar_execucoes com pagina=%d.", page+1)
	}
	return listResult(t, head, "execucoes", items, func(kept int) string {
		return fmt.Sprintf("Couberam %d execuções desta página: chame listar_execucoes com um limite menor para ver as outras.", kept)
	}), nil
}

// demandRun is the run id of the demand of t.
func (e *Engine) demandRun(t *toolCall) (core.Run, error) {
	id := t.str("execucao")
	var r core.Run
	readErr := e.Store.Get("run", id, &r)
	owned := r.DemandID == t.demand.ID
	if readErr == nil && r.Stage == core.ProofStage {
		var proof core.ProofDoc
		owned = e.Store.Get(core.ProofKind, r.DemandID, &proof) == nil && proof.ID == r.ID && proof.DemandID == t.demand.ID
	}
	if readErr != nil || !owned {
		return r, fmt.Errorf("a execução %q não é desta demanda; os ids estão em listar_execucoes", id)
	}
	return r, nil
}

func toolRun(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	r, err := e.demandRun(t)
	if err != nil {
		return "", err
	}
	r = t.redactRun(r)
	out := runLine(r, e.agentNames())
	out["fim"] = r.FinishedAt
	checks := []map[string]any{}
	for _, c := range r.Checks {
		tail := c.Output
		if len(tail) > 1500 {
			tail = "[…] " + t.maskEdges(strings.ToValidUTF8(tail[len(tail)-1500:], ""))
		}
		checks = append(checks, map[string]any{"nome": c.Name, "tipo": c.Kind, "resultado": checkResult(c), "segundos": c.DurationMS / 1000, "fim_da_saida": tail, "resultados_por_caso": c.CaseResults})
	}
	out["verificacoes"] = checks
	out["parecer"] = r.Report
	return objectResult(t, out), nil
}

// gateSummaries are the summaries the gates of the run id kept (resumo.txt), by the name of the gate.
func (e *Engine) gateSummaries(id string) map[string]string {
	dir := filepath.Join(e.Root, "runs", id)
	out := map[string]string{}
	for _, pattern := range []string{filepath.Join(dir, "gates", "*", "resumo.txt"), filepath.Join(dir, "output", "gates", "*", "resumo.txt")} {
		found, _ := filepath.Glob(pattern)
		for _, f := range found {
			out[filepath.Base(filepath.Dir(f))] = f
		}
	}
	return out
}

func toolLog(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	r, err := e.demandRun(t)
	if err != nil {
		return "", err
	}
	summaries := e.gateSummaries(r.ID)
	// A person reads what the API gives: GET /demands/{id}/dossier has the last 64 KiB of the log and
	// the summaries of the 10 most recent runs; GET /runs/{id}/artifacts, the summaries kept in output
	// of any run. The coordinator reads every log of its demand whole.
	recent, floor := true, int64(0)
	if t.caller.person() {
		runs, _ := e.demandRuns(t.demand.ID)
		recent = false
		for i, x := range runs {
			recent = recent || (x.ID == r.ID && i < dossierRuns)
		}
		if !recent {
			for name, f := range summaries {
				if !strings.Contains(filepath.ToSlash(f), "/output/gates/") {
					delete(summaries, name)
				}
			}
		}
	}
	names := []string{}
	for n := range summaries {
		names = append(names, n)
	}
	sort.Strings(names)
	if gate := t.str("verificacao"); gate != "" {
		f, ok := summaries[gate]
		if !ok {
			return "", fmt.Errorf("a execução não tem o resumo %q; os resumos dela são: %s", gate, orNothing(names))
		}
		b, err := tailFile(f, toolLogPiece, t.secrets)
		if err != nil {
			return "", errors.New("o resumo não pôde ser lido")
		}
		text := t.maskEdges(t.redact(strings.ToValidUTF8(string(b), "")))
		return t.mask(toJSON(map[string]any{"execucao": r.ID, "verificacao": gate, "texto": text})), nil
	}
	if !recent {
		return t.mask(toJSON(map[string]any{"execucao": r.ID, "texto": "", "resumos": names,
			"aviso": fmt.Sprintf("O log só é lido nas %d execuções mais recentes da demanda; esta é mais antiga.", dossierRuns)})), nil
	}
	f, err := os.Open(filepath.Join(e.Root, "runs", r.ID, "run.log"))
	if err != nil {
		return t.mask(toJSON(map[string]any{"execucao": r.ID, "texto": "", "aviso": "Esta execução não deixou log.", "resumos": names})), nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", errors.New("o log não pôde ser lido")
	}
	size := info.Size()
	if t.caller.person() {
		floor = max(size-dossierTail, 0)
	}
	skip := int64(t.num("pular", 0))
	if skip >= size && size > 0 {
		return "", fmt.Errorf("o log tem %d bytes; pular deve ser menor que isso", size)
	}
	end := size - skip
	if end <= floor && floor > 0 {
		return "", fmt.Errorf("só os últimos %d KiB do log são lidos; pular deve ser menor que %d", dossierTail>>10, size-floor)
	}
	for piece := int64(toolLogPiece); ; piece -= 2 << 10 {
		start := max(end-piece, floor)
		b := make([]byte, end-start)
		if n, _ := f.ReadAt(b, start); n < len(b) {
			return "", errors.New("o log não pôde ser lido")
		}
		// Whole lines when it can, so no secret is cut in two (a cut one would escape the mask); never
		// in the middle of a character.
		if start > 0 {
			if i := bytes.IndexByte(b, '\n'); i >= 0 && i < len(b)/2 {
				b, start = b[i+1:], start+int64(i)+1
			}
		}
		for len(b) > 0 && !utf8.RuneStart(b[0]) {
			b, start = b[1:], start+1
		}
		text := t.maskEdges(t.redact(strings.ToValidUTF8(string(b), "")))
		out := map[string]any{"execucao": r.ID, "tamanho": size, "de": start, "ate": end, "texto": text, "resumos": names}
		switch {
		case start > floor:
			out["proximo_pular"] = size - start
			out["continuar"] = fmt.Sprintf("Há texto mais antigo: chame ler_log com pular=%d.", size-start)
		case start > 0:
			out["aviso"] = fmt.Sprintf("Fim do trecho que pode ser lido: só os últimos %d KiB do log.", dossierTail>>10)
		default:
			out["aviso"] = "Este é o começo do log."
		}
		if result := t.mask(toJSON(out)); len(result) <= toolResultMax || piece <= 2<<10 {
			return result, nil
		}
	}
}

func orNothing(names []string) string {
	if len(names) == 0 {
		return "nenhum"
	}
	return strings.Join(names, ", ")
}

func toolStops(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	events, err := e.Store.LastEvents(t.demand.ID, dossierEvents)
	if err != nil {
		return "", errors.New("os eventos não puderam ser lidos")
	}
	stops := dossierStops(events)
	ledger, _ := e.Ledger(t.demand.ID)
	items := []any{}
	for i := len(stops) - 1; i >= 0; i-- {
		s := stops[i]
		item := map[string]any{"evento": s.EventID, "em": s.At, "situacao": s.Situation, "mensagem": clip(t.redact(s.Message), 600)}
		if ls, ok := ledger.StopOf(s.EventID); ok {
			item["causa"], item["ocorrencia"] = ls.Print.Text, ls.Occurrence
		}
		if s.EndedBy != "" {
			item["minutos"], item["destravada_por"] = s.Minutes, clip(t.redact(s.EndedBy), 300)
		} else {
			item["em_aberto"] = true
		}
		items = append(items, item)
	}
	return listResult(t, map[string]any{"demanda": t.demand.ID, "total": len(stops)}, "paradas", items, func(kept int) string {
		return fmt.Sprintf("Couberam as %d paradas mais recentes; as anteriores estão em listar_eventos.", kept)
	}), nil
}

func toolAttempts(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	l, err := e.Ledger(t.demand.ID)
	if err != nil {
		return "", err
	}
	type cause struct {
		print core.StopPrint
		n     int
		last  string
	}
	causes := map[string]*cause{}
	order := []string{}
	for _, s := range l.Stops {
		c := causes[s.Print.Hash]
		if c == nil {
			c = &cause{print: s.Print}
			causes[s.Print.Hash] = c
			order = append(order, s.Print.Hash)
		}
		c.n++
		c.last = s.At
	}
	list := []map[string]any{}
	for _, h := range order {
		c := causes[h]
		list = append(list, map[string]any{"impressao": h, "causa": c.print.Text, "situacao": c.print.Situation, "etapa": c.print.Stage, "paradas": c.n, "ultima_em": c.last})
	}
	items := []any{}
	for i := len(l.Attempts) - 1; i >= 0; i-- {
		a := l.Attempts[i]
		item := map[string]any{"parada": a.StopEventID, "impressao": a.Print, "acao": core.StrategyText(a.Strategy), "quem": a.By, "por": a.Via, "em": a.At, "a_causa_voltou": a.Returned}
		if c := causes[a.Print]; c != nil {
			item["causa"] = c.print.Text
		}
		items = append(items, item)
	}
	return listResult(t, map[string]any{"demanda": t.demand.ID, "causas": list}, "tentativas", items, func(kept int) string {
		return fmt.Sprintf("Couberam as %d tentativas mais recentes.", kept)
	}), nil
}

// toolProduct: the current registration of the product, as GET /products gives it to who manages
// products (and the coordinator reads it). A person without that permission reads the registration
// frozen in the demand, as GET /demands/{id} gives it to anyone who reads the demand.
func toolProduct(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	p := t.demand.Product
	if !t.caller.can(core.PermProducts) {
		return objectResult(t, map[string]any{"produto": dossierProduct(p), "aviso": "Este é o cadastro congelado na demanda quando ela começou: o cadastro atual do produto só quem gerencia produtos lê."}), nil
	}
	var current core.Product
	if e.Store.Get("product", t.demand.ProductID, &current) == nil {
		p = current
	}
	return objectResult(t, dossierProduct(p)), nil
}

func toolAccounts(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	agents, err := store.List[core.Agent](e.Store, "agent")
	if err != nil {
		return "", errors.New("as contas não puderam ser lidas")
	}
	items := []any{}
	for _, a := range e.dossierAccounts(agents) {
		items = append(items, a)
	}
	return listResult(t, map[string]any{}, "contas", items, func(kept int) string { return fmt.Sprintf("Couberam %d contas.", kept) }), nil
}

func toolQueue(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	q := e.dossierQueue()
	if t.caller.person() {
		// A person sees only the demands they may read.
		kept := []map[string]any{}
		for _, item := range q["demands"].([]map[string]any) {
			var d core.Demand
			if id, _ := item["id"].(string); e.Store.Get("demand", id, &d) == nil && e.Readable(t.caller.UserID, d) {
				kept = append(kept, item)
			}
		}
		q["demands"] = kept
	}
	items := []any{}
	for _, d := range q["demands"].([]map[string]any) {
		items = append(items, d)
	}
	return listResult(t, map[string]any{"recursos": q["resources"]}, "demandas", items, func(kept int) string {
		return fmt.Sprintf("Couberam %d demandas da fila.", kept)
	}), nil
}

// toolPolicies: GET /policies for a person (api/policy.go): who manages the coordinator reads every
// authorization; the owner of a product, the ones that hold in a product they own (and the ones for every
// product). The mode and the ceilings are in GET /settings for anyone.
func toolPolicies(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	if t.caller.can(core.PermCoordinator) {
		return objectResult(t, e.PolicyWords()), nil
	}
	out := e.policyWords(func(p core.Policy) bool {
		if len(p.Scope.ProductIDs) == 0 {
			return true
		}
		for _, id := range p.Scope.ProductIDs {
			if core.Contains(t.caller.Owned, id) {
				return true
			}
		}
		return false
	})
	out["aviso"] = "Só as autorizações que valem num produto de que você é responsável (e as de todos os produtos): as outras, só quem administra o coordenador vê."
	return objectResult(t, out), nil
}

// sameCauseMax bounds the demands buscar_mesma_causa lists.
const sameCauseMax = 20

func toolSameCause(e *Engine, ctx context.Context, t *toolCall) (string, error) {
	own, err := e.Ledger(t.demand.ID)
	if err != nil {
		return "", err
	}
	prints := map[string]core.StopPrint{}
	for _, s := range own.Stops {
		if s.ComponentVersion == "" {
			prints[s.Print.Hash] = s.Print
		}
	}
	head := map[string]any{"demanda": t.demand.ID}
	head["incidentes"] = e.incidentSummaries(t.demand, e.currentStop(t.demand.ID))
	// The recurring causes of the product with a print of this demand (recurring.go): one problem, counted
	// by the controller, with its proposal and its state.
	// GET /products/{id}/registry gives them only to who manages products or the coordinator; anyone
	// who reads the demand sees, on its page (GET /demands/{id}), the one of its stop of now.
	allCauses := t.caller.can(core.PermProducts) || t.caller.can(core.PermCoordinator)
	current := ""
	if !allCauses && core.Stopped(t.demand) {
		if stop, _ := e.Store.LastEventID(t.demand.ID, core.StopKinds...); stop > 0 {
			if it, ok := e.RecurringOf(t.demand, stop); ok {
				current = it.ID
			}
		}
	}
	left := false
	recurring := []any{}
	causes, _ := e.Store.RecurringCauses(t.demand.ProductID)
	for i := len(causes) - 1; i >= 0; i-- {
		if it := causes[i]; it.Version == "" && it.Active() {
			if _, ok := prints[it.Print]; ok {
				if !allCauses && it.ID != current {
					left = true
					continue
				}
				recurring = append(recurring, map[string]any{"resumo": e.recurringLine(it), "demandas": len(it.Demands), "paradas": len(it.Stops), "desde": it.FirstAt, "estado": core.RecurringStateNames[it.Status]})
			}
		}
	}
	if len(recurring) > 0 {
		head["causa_recorrente"] = recurring
	}
	if left {
		head["aviso_causas"] = "Há causas recorrentes do produto ligadas a paradas anteriores desta demanda: só quem gerencia produtos ou o coordenador as lê."
	}
	if len(prints) == 0 {
		head["aviso"] = "Nenhuma causa legada para comparação por impressão; os componentes observados estão em incidentes."
		head["demandas"] = []any{}
		return t.mask(toJSON(head)), nil
	}
	ledgers, err := store.List[core.CauseLedger](e.Store, core.LedgerKind)
	if err != nil {
		return "", errors.New("o registro das causas não pôde ser lido")
	}
	type match struct {
		item map[string]any
		last string
	}
	found, others := []match{}, []string{}
	for _, l := range ledgers {
		if l.DemandID == t.demand.ID {
			continue
		}
		for hash, p := range prints {
			n, last := 0, ""
			for _, s := range l.Stops {
				if s.ComponentVersion == "" && s.Print.Hash == hash {
					n++
					if s.At > last {
						last = s.At
					}
				}
			}
			if n == 0 {
				continue
			}
			var d core.Demand
			if e.Store.Get("demand", l.DemandID, &d) != nil || (t.caller.person() && !e.Readable(t.caller.UserID, d)) {
				continue
			}
			tried := []map[string]any{}
			for _, a := range l.AttemptsFor(hash, 0) {
				tried = append(tried, map[string]any{"acao": core.StrategyText(a.Strategy), "quem": a.By, "em": a.At, "a_causa_voltou": a.Returned})
			}
			item := map[string]any{"demanda": d.ID, "card": d.Ref, "titulo": d.Title, "produto": d.Product.Name, "estado": d.Status, "causa": p.Text, "paradas": n, "ultima_em": last, "tentativas": tried}
			found = append(found, match{item: item, last: last})
			others = append(others, e.dossierSecrets(&d)...)
		}
	}
	// The result is masked with the secrets of every demand it names, too.
	if len(others) > 0 {
		before, secrets := t.mask, escapedToo(others)
		t.mask = func(s string) string { return security.Redact(before(s), secrets...) }
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].last > found[j].last })
	head["total"] = len(found)
	if len(found) > sameCauseMax {
		found = found[:sameCauseMax]
		head["aviso"] = fmt.Sprintf("Só as %d mais recentes.", sameCauseMax)
	}
	items := []any{}
	for _, m := range found {
		items = append(items, m.item)
	}
	return listResult(t, head, "demandas", items, func(kept int) string { return fmt.Sprintf("Couberam as %d demandas mais recentes.", kept) }), nil
}
