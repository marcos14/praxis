package core

import "errors"

// Permissions of the access control. Reading (demands, board, team, artifacts, activity,
// limits, the reduced list of products) is open to anyone authenticated and has none.
const (
	PermUsers          = "users.manage"
	PermIntegrations   = "integrations.manage"
	PermProducts       = "products.manage"
	PermAgents         = "agents.manage"
	PermDemandsCreate  = "demands.create"
	PermDemandsOperate = "demands.operate"
	PermDemandsDecide  = "demands.decide"
	PermScreen         = "screen.view"
	PermSettings       = "settings.manage"
	PermCoordinator    = "coordinator.manage"
	// PermCoresponsible lets a person be co-responsible for a product: called by the ladder of its
	// questions after the owner and the backup (question.go). Following a product needs none.
	PermCoresponsible = "products.coresponsible"
	// PermChat lets a person talk to the chat of the coordinator (chat.go): ask about a demand or
	// the board. Every action the chat suggests still asks for the permission of its own route.
	PermChat = "chat.use"
)

// AdminRole is the factory role that always holds every permission, computed here and never
// read from the database; it cannot be edited or deleted.
const AdminRole = "admin"

type Permission struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// Permissions is the catalog, in the order the API lists and stores them.
var Permissions = []Permission{
	{PermUsers, "Usuários e papéis", "Cadastra, altera e desativa usuários e define os papéis e suas permissões."},
	{PermIntegrations, "Chaves de acesso", "Emite e revoga chaves de acesso para integrações pela API."},
	{PermProducts, "Produtos", "Cadastra e altera produtos, testa o aviso e vê o cadastro completo."},
	{PermAgents, "Agentes", "Vê, cadastra e altera as contas de agente."},
	{PermDemandsCreate, "Abrir demandas", "Abre demandas, edita o pedido no Backlog e troca ou remove o anexo."},
	{PermDemandsOperate, "Conduzir demandas", "Pausa, retoma, cancela e prioriza demandas, concede ciclos e aplica limites; lê o quadro da triagem e pede nova triagem de um card."},
	{PermDemandsDecide, "Decidir demandas", "Aprova ou devolve propostas, aceita ou converte mudanças de regra de negócio, e aprova ou rejeita cards da triagem."},
	{PermScreen, "Assistir à tela", "Assiste à tela das VMs e do navegador dos testes em andamento."},
	{PermSettings, "Limites de execução", "Altera quantas demandas e VMs rodam ao mesmo tempo e a reserva de recursos do servidor, e põe o controlador em dreno para uma implantação."},
	{PermCoordinator, "Coordenador", "Liga e desliga o coordenador, define os tetos dele e vê as recomendações, a concordância e os problemas da plataforma."},
	{PermChat, "Conversa com o Praxis", "Pergunta ao Praxis sobre uma demanda ou o quadro; as ações sugeridas na conversa pedem a permissão de cada uma."},
	{PermCoresponsible, "Corresponsável de produto", "Torna-se corresponsável por um produto e passa a ser chamado nas perguntas dele depois do responsável e do substituto."},
}

// AllPermissions returns the ids of the whole catalog.
func AllPermissions() []string {
	out := make([]string, len(Permissions))
	for i, p := range Permissions {
		out[i] = p.ID
	}
	return out
}

// NormalizePermissions validates a set of permissions and returns it without repetition, in
// the catalog order.
func NormalizePermissions(in []string) ([]string, error) {
	for _, p := range in {
		if !Contains(AllPermissions(), p) {
			return nil, errors.New("permissão desconhecida: " + p)
		}
	}
	return KnownPermissions(in), nil
}

// KnownPermissions keeps only the permissions of the catalog, in its order.
func KnownPermissions(in []string) []string {
	out := []string{}
	for _, p := range Permissions {
		if Contains(in, p.ID) {
			out = append(out, p.ID)
		}
	}
	return out
}

// Subset reports whether every permission in sub is also in set.
func Subset(sub, set []string) bool {
	for _, p := range sub {
		if !Contains(set, p) {
			return false
		}
	}
	return true
}
