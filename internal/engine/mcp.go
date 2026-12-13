package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/security"
)

// The endpoint MCP (api/mcp.go; docs/REFERENCIA.md "Endpoint MCP"; decision 55, phase E2): an external
// client (an editor, a desktop assistant, another agent) lists and calls the tools of the registry
// (tools.go) with an access key of the platform. The key is the caller, as a person is in the
// conversation (PersonCaller with the owner "key:<id>", the owner of the conversations of a key): it
// reads only what the key may read, and acts only with the permissions of its role.
//
//   - The read tools of the registry, the same list, schemas, bounds and masks as for a person.
//   - executar_acao: exactly the closed list of actions the conversation runs or suggests
//     (core.ChatActions). The safe ones run with the permission of the key; the judgment ones run only
//     with the permission of that action AND confirmar: true (a client has no card to click); without
//     it the call says what the action would do. The same checks as the conversation: the arguments
//     (core.ChatActionProblem, with the strategy of a guidance required) and whether the action is
//     possible now (chatActionPossible). The events say "<name of the key>, por MCP". It is never an
//     action of the coordinator: no authorization, no ceiling of the coordinator, no policy_use.
//   - Never offered: sugerir_acao (no card to click), propor_ajuste_cadastro (the coordinator's) and
//     analisar_codigo (it runs for minutes and belongs to a coordination or a turn of the conversation;
//     a stateless request has nowhere to keep it).

// MCPKey is the access key of a request of the endpoint MCP: its id, its name and the permissions of
// its role.
type MCPKey struct {
	ID, Name    string
	Permissions []string
}

// Owner is the key as the reading rule and the conversations name it.
func (k MCPKey) Owner() string { return "key:" + k.ID }

func (k MCPKey) can(perm string) bool { return core.Contains(k.Permissions, perm) }

func (k MCPKey) caller() ToolCaller { return PersonCaller(k.Owner(), k.can) }

// MCPActionTool is the name of the action tool of the endpoint, the one of the conversation.
const MCPActionTool = chatRunToolName

// MCPActionsPerMinute is the ceiling of the calls of executar_acao of one key per minute, said in the
// description of the tool; the API counts them (api/mcp.go).
const MCPActionsPerMinute = 10

// mcpActionDef is executar_acao as the endpoint offers it. It is not in the registry list: CallTool never
// runs it, and the coordinator and the conversation never see it.
var mcpActionDef = &toolDef{Name: MCPActionTool, Risk: ToolAct,
	Description: "Executa uma ação numa demanda, no nome desta chave de acesso e com a permissão do papel dela. Só estas ações, as mesmas que a conversa do Praxis oferece: " +
		"seguras, que rodam na hora: resume (retomar a demanda), apply_limits (aplicar os limites de tempo do cadastro e retomar), refresh_sources (atualizar as fontes de consulta), pause (pausar); " +
		"de julgamento, que só rodam com confirmar: true: guide (orientar a etapa: texto e estrategia obrigatórios), more_cycles (permitir de 1 a 3 ciclos a mais: ciclos, texto e estrategia obrigatórios), decide_preexisting (decidir os problemas preexistentes: escolhas, uma por problema pendente, e texto opcional). " +
		"Sem confirmar: true, uma ação de julgamento não roda e a resposta diz o que ela faria: confira com quem pediu antes de confirmar. " +
		"O resto não está aqui e é feito no painel ou pela API REST: cancelar, encerrar sem conclusão, reabrir, aprovar ou devolver uma proposta, trocar a rota, decidir os critérios que a plataforma não verifica, mover um card e mudar cadastros. " +
		"O controlador confere a permissão, a demanda e se a ação cabe agora, e devolve o que foi feito ou o motivo da recusa. O histórico da demanda registra a ação como \"<nome da chave>, por MCP\". No máximo 10 ações por minuto por chave.",
	Params: []toolParam{{Name: "acao", Type: "string", Required: true, Enum: core.ChatActions(), Description: "A ação."},
		{Name: "demanda", Type: "string", Required: true, Description: "Id da demanda ou o número do card (como #1886)."},
		{Name: "texto", Type: "string", MaxLen: core.MaxReturnText, Description: "Em guide e more_cycles, a orientação para a etapa (obrigatória); em decide_preexisting, a observação (opcional)."},
		{Name: "ciclos", Type: "integer", Min: 0, Max: 3, Description: "Em more_cycles, quantos ciclos a mais, de 1 a 3."},
		{Name: "escolhas", Type: "string", MaxLen: 400, Description: "Em decide_preexisting, uma escolha por problema pendente, na ordem, separadas por vírgula: ignore (tratar fora do Praxis) ou resolve (resolver nesta demanda)."},
		{Name: "estrategia", Type: "string", Enum: core.Strategies, Description: "Em guide e more_cycles, a estratégia da orientação (obrigatória)."},
		{Name: "confirmar", Type: "boolean", Description: "true executa uma ação de julgamento (guide, more_cycles, decide_preexisting). Sem ele, a resposta só diz o que ela faria."}}}

// mcpActions are the actions of executar_acao the key has the permission for, in the fixed order.
func mcpActions(k MCPKey) []string {
	out := []string{}
	for _, a := range core.ChatActions() {
		if k.can(core.ActionPerm[a]) {
			out = append(out, a)
		}
	}
	return out
}

// MCPTool is a tool as tools/list gives it: ReadOnly says it changes nothing (the class read).
type MCPTool struct {
	Name, Description string
	InputSchema       json.RawMessage
	ReadOnly          bool
}

// MCPTools are the tools the key may call, in a fixed order: the read tools of the registry, then
// executar_acao when the key may run at least one of its actions (its list of actions only with them).
func MCPTools(k MCPKey) []MCPTool {
	out := []MCPTool{}
	// The demand parameter of the registry speaks to the coordinator; a client has no demand of its
	// own, so it always names one.
	coordinatorOnly := strings.TrimPrefix(demandParam.Description, "Id da demanda ou o número do card (como #1886).")
	for _, t := range ToolsFor(k.caller()) {
		schema := json.RawMessage(strings.Replace(string(t.Parameters), coordinatorOnly, " Obrigatório aqui.", 1))
		out = append(out, MCPTool{Name: t.Name, Description: t.Description, InputSchema: schema, ReadOnly: true})
	}
	if acts := mcpActions(k); len(acts) > 0 {
		def := *mcpActionDef
		def.Params = append([]toolParam{}, def.Params...)
		def.Params[0].Enum = acts
		out = append(out, MCPTool{Name: def.Name, Description: def.Description, InputSchema: def.schema()})
	}
	return out
}

// MCPResult is the outcome of one call of the endpoint.
type MCPResult struct {
	// Known: the key may call the tool; false is an unknown tool (a protocol error, nothing ran).
	Known bool
	// OK: the call worked; false is a failure of the tool (isError), the reason in Text.
	OK bool
	// Text is the result (JSON text) or the reason of the failure, bounded and masked.
	Text string
	// For the audit: the demand the call named, when the key may read it; the action of executar_acao;
	// the outcome in words. Never a free text of the arguments.
	DemandID, Action, Outcome string
}

// MCPCall runs one call of the tool name with arguments (JSON object text) for the key.
func (e *Engine) MCPCall(ctx context.Context, k MCPKey, name, arguments string) MCPResult {
	if name == MCPActionTool {
		if len(mcpActions(k)) == 0 {
			return MCPResult{}
		}
		return e.mcpAction(ctx, k, arguments)
	}
	known := false
	for _, t := range ToolsFor(k.caller()) {
		known = known || t.Name == name
	}
	if !known {
		return MCPResult{}
	}
	text, ok := e.CallTool(ctx, k.caller(), name, arguments)
	res := MCPResult{Known: true, OK: ok, Text: text, Outcome: "concluída"}
	if d, found := e.PersonDemand(k.Owner(), namedDemand(arguments)); found {
		res.DemandID = d.ID
	}
	if !ok {
		res.Text, res.Outcome = errorText(text), "recusada"
	}
	return res
}

// namedDemand is the parameter demanda of arguments, read leniently.
func namedDemand(arguments string) string {
	var in struct {
		Demanda any `json:"demanda"`
	}
	json.Unmarshal([]byte(strings.TrimSpace(arguments)), &in)
	s, _ := in.Demanda.(string)
	return strings.TrimSpace(s)
}

// errorText is the reason of a result {"erro": "..."} of the registry; the result itself otherwise.
func errorText(result string) string {
	var out struct {
		Erro string `json:"erro"`
	}
	if json.Unmarshal([]byte(result), &out) == nil && out.Erro != "" {
		return out.Erro
	}
	return result
}

// mcpAction runs a call of executar_acao: every check in code, then Execute in the name of the key.
func (e *Engine) mcpAction(ctx context.Context, k MCPKey, arguments string) MCPResult {
	res := MCPResult{Known: true, Outcome: "recusada"}
	secrets := []string{}
	if e.NotifyDefault != "" {
		secrets = append(secrets, e.NotifyDefault)
	}
	finish := func(ok bool, text string) MCPResult {
		res.OK = ok
		res.Text = security.Redact(strings.ToValidUTF8(text, "�"), escapedToo(secrets)...)
		if len(res.Text) > toolResultMax {
			res.Text = cutBytes(res.Text, toolResultMax)
		}
		return res
	}
	args, err := toolArgs(mcpActionDef, arguments)
	if err != nil {
		return finish(false, "argumentos de "+MCPActionTool+": "+err.Error())
	}
	t := &toolCall{args: args}
	action := t.str("acao")
	res.Action = action
	// A demand the key cannot read is not found, the same as one that does not exist.
	d, ok := e.PersonDemand(k.Owner(), t.str("demanda"))
	if !ok {
		return finish(false, fmt.Sprintf("a demanda %q não foi encontrada", clip(t.str("demanda"), 60)))
	}
	res.DemandID = d.ID
	secrets = append(secrets, e.dossierSecrets(&d)...)
	where := demandWords(d)
	if perm := core.ActionPerm[action]; !k.can(perm) {
		return finish(false, "esta chave de acesso não tem a permissão "+permLabel(perm)+", que esta ação pede")
	}
	act := core.CoordAction{Action: action, DemandID: d.ID, N: t.num("ciclos", 0), Text: t.str("texto"), Strategy: t.str("estrategia")}
	if s := t.str("escolhas"); s != "" {
		for _, c := range strings.Split(s, ",") {
			act.Choices = append(act.Choices, strings.TrimSpace(c))
		}
	}
	judgment := core.RiskOf(action) == core.RiskJudgment
	if (action == core.ActGuide || action == core.ActMoreCycles) && act.Strategy == "" {
		return finish(false, "informe a estratégia da orientação (estrategia): "+strings.Join(core.Strategies, ", "))
	}
	if problem := core.ChatActionProblem(&act, func(id string) bool { return e.readableID(k.Owner(), id) }, e.pendingPreexisting); problem != "" {
		return finish(false, problem)
	}
	if why := chatActionPossible(d, action); why != "" {
		return finish(false, "a ação não cabe agora na demanda "+where+": "+why)
	}
	if judgment && !t.flag("confirmar") {
		res.Outcome = "confirmação pedida"
		return finish(false, "Nada foi executado: esta é uma ação de julgamento e só roda com confirmar: true. Na demanda "+where+", ela vai "+mcpWould(act, d)+
			". Confira com quem pediu e chame de novo com os mesmos argumentos e confirmar: true.")
	}
	if ctx.Err() != nil {
		return finish(false, "o pedido foi cancelado antes da ação")
	}
	actor := Actor{Kind: ActorHuman, Name: k.Name, Via: core.ViaMCP, Permissions: k.Permissions}
	// The action itself is not cut in the middle by the end of the request.
	if _, err := e.Execute(context.WithoutCancel(ctx), Action{Kind: action, Demand: d.ID, N: act.N, Text: act.Text, Choices: act.Choices, Strategy: act.Strategy}, actor); err != nil {
		return finish(false, "a ação não foi executada: "+security.Redact(err.Error()))
	}
	res.Outcome = "executada"
	done := chatDone[action]
	if action == core.ActMoreCycles {
		done = fmt.Sprintf("mais %d %s permitidos", act.N, plural(act.N, "ciclo", "ciclos"))
		if act.N == 1 {
			done = "mais 1 ciclo permitido"
		}
	}
	if done == "" {
		done = "ação executada"
	}
	return finish(true, toJSON(map[string]string{"feito": upperFirst(done) + ".", "acao": action, "demanda": where,
		"historico": "A ação está no histórico da demanda como feita por “" + actor.By() + "”."}))
}

// mcpWould says what a judgment action would do, for the call without confirmar.
func mcpWould(act core.CoordAction, d core.Demand) string {
	stage := strings.ToLower(core.StageNames[d.Stage])
	strategy := ""
	if n := core.StrategyNames[act.Strategy]; n != "" {
		strategy = " (estratégia: " + n + ")"
	}
	switch act.Action {
	case core.ActGuide:
		return fmt.Sprintf("orientar a etapa de %s com o texto “%s”%s e retomar a demanda", stage, clip(act.Text, 300), strategy)
	case core.ActMoreCycles:
		return fmt.Sprintf("permitir mais %d %s, com a orientação “%s”%s, e retomar a demanda", act.N, plural(act.N, "ciclo", "ciclos"), clip(act.Text, 300), strategy)
	case core.ActDecidePreexisting:
		words := []string{}
		for i, c := range act.Choices {
			w := "resolver nesta demanda"
			if c == core.PreexistingIgnore {
				w = "ignorar (tratar fora do Praxis)"
			}
			words = append(words, fmt.Sprintf("%d: %s", i+1, w))
		}
		out := "decidir os problemas preexistentes pendentes, na ordem (" + strings.Join(words, "; ") + ")"
		if act.Text != "" {
			out += ", com a observação “" + clip(act.Text, 300) + "”"
		}
		return out
	}
	return "executar " + actionWords(act.Action)
}
