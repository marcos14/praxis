package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/monitor"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Server struct {
	Store     *store.Store
	Vault     *security.Vault
	Engine    *engine.Engine
	PublicURL string
	Web       http.Handler
	Screens   *runner.ScreenHub // Windows VMs in progress, watchable from the panel; nil: none
	Monitor   *monitor.Monitor  // server and container consumption; nil: not measured
	// Push delivers to the devices of the people (push.go); nil: the key of the push could not be
	// read, and "Meus aparelhos" says the notifications are unavailable.
	Push *notify.Pusher
	// Execution limits (settings.go): Defaults are the values while none was saved in the
	// panel; Apply puts saved ones in force in the engine, the VMs and the guard of the server.
	Defaults   core.Settings
	Apply      func(core.Settings)
	settingsMu sync.Mutex
	productMu  sync.Mutex // serializes product saves: unique slug, sources pointing to registered products
	// Forge reads the cards of external boards (cards.go); nil: the default client. importMu
	// makes one import at a time, so that a card never becomes two demands.
	Forge    *forge.Client
	importMu sync.Mutex
	// modelMu makes one test of the model at a time (model.go).
	modelMu  sync.Mutex
	loginMu  sync.Mutex
	attempts map[string][]time.Time
	// mcpLimit counts the calls of each access key to the endpoint MCP (mcp.go).
	mcpLimit mcpLimiter
	// closing ends the open streams of demand pages (stream.go) when the server stops.
	closing   chan struct{}
	closeOnce sync.Once
}
type authKey struct{}

func respond(w http.ResponseWriter, status int, v any) {
	b, err := publicResponseJSON(v)
	if err != nil {
		status, b = http.StatusInternalServerError, []byte(`{"error":"resposta indisponível"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(append(b, '\n'))
}
func problem(w http.ResponseWriter, status int, err error) {
	respond(w, status, map[string]string{"error": security.Redact(err.Error())})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		problem(w, 400, errors.New("JSON inválido ou campos desconhecidos"))
		return false
	}
	if err := d.Decode(&struct{}{}); err != io.EOF {
		problem(w, 400, errors.New("envie apenas um objeto JSON"))
		return false
	}
	return true
}
func who(r *http.Request) store.Actor { return r.Context().Value(authKey{}).(store.Actor) }
func (s *Server) Handler() http.Handler {
	s.attempts = map[string][]time.Time{}
	s.closing = make(chan struct{})
	// The automatic import of cards creates its demands by the path of the import of a person
	// (cards.go, decision 117).
	if s.Engine != nil && s.Engine.ImportCard == nil {
		s.Engine.ImportCard = s.autoCardDemand
	}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, map[string]string{"status": "ok"}) })
	m.HandleFunc("POST /api/v1/session", s.login)
	m.Handle("DELETE /api/v1/session", s.auth("", http.HandlerFunc(s.logout)))
	m.Handle("GET /api/v1/me", s.auth("", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { respond(w, 200, who(r)) })))
	m.Handle("PUT /api/v1/me/password", s.auth("", http.HandlerFunc(s.changePassword)))
	m.Handle("GET /api/v1/roles", s.auth(core.PermUsers+"|"+core.PermIntegrations, http.HandlerFunc(s.roles)))
	m.Handle("POST /api/v1/roles", s.auth(core.PermUsers, http.HandlerFunc(s.saveRole)))
	m.Handle("PUT /api/v1/roles/{id}", s.auth(core.PermUsers, http.HandlerFunc(s.saveRole)))
	m.Handle("DELETE /api/v1/roles/{id}", s.auth(core.PermUsers, http.HandlerFunc(s.deleteRole)))
	m.Handle("GET /api/v1/users", s.auth(core.PermUsers, http.HandlerFunc(s.users)))
	m.Handle("POST /api/v1/users", s.auth(core.PermUsers, http.HandlerFunc(s.saveUser)))
	m.Handle("PUT /api/v1/users/{id}", s.auth(core.PermUsers, http.HandlerFunc(s.saveUser)))
	m.Handle("DELETE /api/v1/users/{id}", s.auth(core.PermUsers, http.HandlerFunc(s.deleteUser)))
	m.Handle("GET /api/v1/products", s.auth("", http.HandlerFunc(s.products)))
	m.Handle("POST /api/v1/products", s.auth(core.PermProducts, http.HandlerFunc(s.saveProduct)))
	m.Handle("PUT /api/v1/products/{id}", s.auth(core.PermProducts, http.HandlerFunc(s.saveProduct)))
	m.Handle("GET /api/v1/products/{id}/health", s.auth("", http.HandlerFunc(s.productHealth)))
	m.Handle("POST /api/v1/registry/proposals/{id}/measure", s.auth(core.PermProducts, http.HandlerFunc(s.measureProposal)))
	m.Handle("POST /api/v1/products/{id}/notify/test", s.auth(core.PermProducts, http.HandlerFunc(s.testNotice)))
	m.Handle("GET /api/v1/products/{id}/cards", s.auth(core.PermDemandsCreate, http.HandlerFunc(s.listCards)))
	m.Handle("POST /api/v1/products/{id}/cards/import", s.auth(core.PermDemandsCreate, http.HandlerFunc(s.importCards)))
	m.Handle("GET /api/v1/products/{id}/auto-import", s.auth("", http.HandlerFunc(s.autoImportState)))
	m.Handle("POST /api/v1/products/{id}/auto-import/run", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.autoImportRun)))
	m.Handle("POST /api/v1/products/{id}/triage/capture", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.captureCards)))
	m.Handle("GET /api/v1/products/{id}/triage/cards", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.triageCards)))
	m.Handle("POST /api/v1/products/{id}/triage/import", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.importTriageCards)))
	m.Handle("GET /api/v1/intakes", s.auth("", http.HandlerFunc(s.intakes)))
	m.Handle("GET /api/v1/intakes/{id}", s.auth("", http.HandlerFunc(s.intake)))
	m.Handle("POST /api/v1/intakes/{id}/approve", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.approveIntake)))
	m.Handle("POST /api/v1/intakes/{id}/reject", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.rejectIntake)))
	m.Handle("POST /api/v1/intakes/{id}/grades", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.gradeIntake)))
	m.Handle("POST /api/v1/intakes/{id}/retriage", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.retriage)))
	m.Handle("POST /api/v1/intakes/{id}/deepen", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.deepenIntake)))
	m.Handle("POST /api/v1/intakes/{id}/conclude", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.concludeIntake)))
	m.Handle("POST /api/v1/intakes/{id}/stop", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.stopIntake)))
	m.Handle("POST /api/v1/intakes/{id}/write", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.retryCardWrite)))
	m.Handle("POST /api/v1/demands/{id}/card-link", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.retryCardLink)))
	m.Handle("POST /api/v1/demands/{id}/card-refinement", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.retryCardRefinement)))
	m.Handle("GET /api/v1/products/{id}/board-columns", s.auth(core.PermProducts, http.HandlerFunc(s.boardColumns)))
	m.Handle("POST /api/v1/demands/{id}/card-move", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.retryCardMove)))
	m.Handle("POST /api/v1/demands/{id}/pull-request/check", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.checkPullRequest)))
	m.Handle("GET /api/v1/agents", s.auth(core.PermAgents, http.HandlerFunc(s.agents)))
	m.Handle("POST /api/v1/agents", s.auth(core.PermAgents, http.HandlerFunc(s.saveAgent)))
	m.Handle("PUT /api/v1/agents/{id}", s.auth(core.PermAgents, http.HandlerFunc(s.saveAgent)))
	m.Handle("POST /api/v1/agents/{id}/reactivate", s.auth(core.PermAgents, http.HandlerFunc(s.reactivateAgent)))
	m.Handle("POST /api/v1/agents/{id}/quota/check", s.auth(core.PermAgents, http.HandlerFunc(s.checkAgentQuota)))
	m.Handle("GET /api/v1/demands", s.auth("", http.HandlerFunc(s.demands)))
	m.Handle("POST /api/v1/demands", s.auth(core.PermDemandsCreate, http.HandlerFunc(s.createDemand)))
	m.Handle("GET /api/v1/demands/{id}", s.auth("", http.HandlerFunc(s.demand)))
	m.Handle("GET /api/v1/demands/{id}/stream", s.auth("", http.HandlerFunc(s.demandStream)))
	m.Handle("PUT /api/v1/demands/{id}", s.auth(core.PermDemandsCreate, http.HandlerFunc(s.editDemand)))
	m.Handle("POST /api/v1/demands/{id}/cycles", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.moreCycles)))
	m.Handle("POST /api/v1/demands/{id}/limits", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.applyLimits)))
	m.Handle("POST /api/v1/demands/{id}/sources", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.refreshSources)))
	m.Handle("POST /api/v1/demands/{id}/sources/include", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.includeSource)))
	m.Handle("POST /api/v1/demands/{id}/proposal/approve", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.approveProposal)))
	m.Handle("POST /api/v1/demands/{id}/contract", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.answerContract)))
	m.Handle("POST /api/v1/demands/{id}/scope/accept", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.acceptScope)))
	m.Handle("POST /api/v1/demands/{id}/proposal/return", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.returnProposal)))
	m.Handle("GET /api/v1/demands/{id}/proposal/returns/{rid}/{name}", s.auth("", http.HandlerFunc(s.returnImage)))
	m.Handle("POST /api/v1/demands/{id}/rule/accept", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.acceptRule)))
	m.Handle("POST /api/v1/demands/{id}/preexisting", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.decidePreexisting)))
	m.Handle("GET /api/v1/demands/{id}/preexisting/decisions", s.auth("", http.HandlerFunc(s.preexistingDecisions)))
	m.Handle("POST /api/v1/demands/{id}/preexisting/decisions", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.createPreexistingDecision)))
	m.Handle("POST /api/v1/demands/{id}/preexisting/decisions/{decision}/revoke", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.revokePreexistingDecision)))
	m.Handle("POST /api/v1/demands/{id}/unverifiable", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.decideUnverifiable)))
	m.Handle("POST /api/v1/demands/{id}/rule/convert", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.convertRule)))
	m.Handle("POST /api/v1/demands/{id}/link/create", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.createLinked)))
	m.Handle("POST /api/v1/demands/{id}/link/skip", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.skipLinked)))
	m.Handle("POST /api/v1/demands/{id}/guide", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.guide)))
	// The two exits of a stop (engine/giveup.go): end it without conclusion, and reopen it (a person).
	m.Handle("POST /api/v1/demands/{id}/give-up", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.giveUp)))
	m.Handle("POST /api/v1/demands/{id}/bench/reset", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.resetBench)))
	m.Handle("POST /api/v1/demands/{id}/reopen", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.reopen)))
	m.Handle("POST /api/v1/demands/{id}/next-route", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.nextRoute)))
	m.Handle("POST /api/v1/demands/{id}/move", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.move)))
	m.Handle("GET /api/v1/demands/{id}/attachment", s.auth("", http.HandlerFunc(s.downloadAttachment)))
	m.Handle("PUT /api/v1/demands/{id}/attachment", s.auth(core.PermDemandsCreate, http.HandlerFunc(s.replaceAttachment)))
	m.Handle("DELETE /api/v1/demands/{id}/attachment", s.auth(core.PermDemandsCreate, http.HandlerFunc(s.removeAttachment)))
	m.Handle("GET /api/v1/demands/{id}/prerequisites", s.auth("", http.HandlerFunc(s.prerequisites)))
	m.Handle("POST /api/v1/demands/{id}/prerequisites/supplements", s.auth(core.PermDemandsCreate, http.HandlerFunc(s.appendPrerequisiteSupplement)))
	m.Handle("GET /api/v1/demands/{id}/prerequisites/supplements/{supplementID}", s.auth("", http.HandlerFunc(s.downloadPrerequisiteSupplement)))
	m.Handle("POST /api/v1/demands/{id}/prerequisites/recheck", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.recheckPrerequisites)))
	m.Handle("POST /api/v1/demands/{id}/prerequisites/dismiss", s.auth(core.PermDemandsDecide, http.HandlerFunc(s.dismissPrerequisites)))
	m.Handle("GET /api/v1/limits", s.auth("", http.HandlerFunc(s.limits)))
	m.Handle("GET /api/v1/board", s.auth("", http.HandlerFunc(s.board)))
	m.Handle("GET /api/v1/metrics/flow", s.auth("", http.HandlerFunc(s.flowMetrics)))
	m.Handle("GET /api/v1/runs/{id}/artifacts", s.auth("", http.HandlerFunc(s.artifacts)))
	m.Handle("GET /api/v1/runs/{id}/artifacts/{path...}", s.auth("", http.HandlerFunc(s.artifact)))
	m.Handle("GET /api/v1/runs/{id}/activity", s.auth("", http.HandlerFunc(s.activity)))
	m.Handle("GET /api/v1/team", s.auth("", http.HandlerFunc(s.team)))
	m.Handle("GET /api/v1/resources", s.auth("", http.HandlerFunc(s.resources)))
	m.Handle("GET /api/v1/environments", s.auth("", http.HandlerFunc(s.environments)))
	m.Handle("POST /api/v1/demands/{id}/environment/remove", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.removeEnvironment)))
	m.Handle("POST /api/v1/demands/{id}/environment/restart", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.repairEnvironment)))
	m.Handle("POST /api/v1/demands/{id}/environment/restore", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.repairEnvironment)))
	m.Handle("GET /api/v1/settings", s.auth("", http.HandlerFunc(s.settings)))
	m.Handle("PUT /api/v1/settings", s.auth(core.PermSettings, http.HandlerFunc(s.saveSettings)))
	m.Handle("GET /api/v1/screens/{id}/frame", s.auth(core.PermScreen, http.HandlerFunc(s.screenFrame)))
	// The coordinator (coordination.go): applying or declining a recommendation asks the permission
	// of the recommended action, checked by the engine (Execute).
	m.Handle("GET /api/v1/demands/{id}/dossier", s.auth("", http.HandlerFunc(s.dossier)))
	m.Handle("GET /api/v1/demands/{id}/attempts", s.auth("", http.HandlerFunc(s.demandAttempts)))
	m.Handle("GET /api/v1/demands/{id}/coordination", s.auth("", http.HandlerFunc(s.demandCoordination)))
	m.Handle("POST /api/v1/demands/{id}/coordination/apply", s.auth("", http.HandlerFunc(s.applyRecommendation)))
	m.Handle("POST /api/v1/demands/{id}/coordination/accept", s.auth("", http.HandlerFunc(s.acceptRecommendation)))
	m.Handle("POST /api/v1/demands/{id}/coordination/decline", s.auth("", http.HandlerFunc(s.declineRecommendation)))
	m.Handle("GET /api/v1/coordinator", s.auth(core.PermCoordinator, http.HandlerFunc(s.coordinator)))
	m.Handle("PUT /api/v1/coordinator", s.auth(core.PermCoordinator, http.HandlerFunc(s.saveCoordinator)))
	m.Handle("POST /api/v1/coordinator/waiting", s.auth(core.PermCoordinator, http.HandlerFunc(s.analyzeWaiting)))
	m.Handle("POST /api/v1/coordinator/model/test", s.auth(core.PermCoordinator, http.HandlerFunc(s.testModel)))
	// The authorizations of the coordinator (policy.go): coordinator.manage for any product, the
	// owner of a product only for it; checked by the handlers. The proof of a preexisting problem asks
	// to conduct the demand, checked by the engine (Execute).
	m.Handle("GET /api/v1/policies", s.auth("", http.HandlerFunc(s.policies)))
	m.Handle("GET /api/v1/policies/form", s.auth("", http.HandlerFunc(s.policyFormFor)))
	m.Handle("POST /api/v1/policies", s.auth("", http.HandlerFunc(s.savePolicy)))
	m.Handle("PUT /api/v1/policies/{id}", s.auth("", http.HandlerFunc(s.savePolicy)))
	m.Handle("POST /api/v1/policies/{id}/revoke", s.auth("", http.HandlerFunc(s.revokePolicy)))
	m.Handle("POST /api/v1/demands/{id}/preexisting/prove", s.auth("", http.HandlerFunc(s.provePreexisting)))
	// The chat (chat.go): the conversations of a person with chat.use; an action of an answer asks
	// the permission of the action itself, checked by the engine (Execute). The audit reads them all.
	m.Handle("POST /api/v1/rooms", s.auth(core.PermChat, http.HandlerFunc(s.openRoom)))
	m.Handle("GET /api/v1/rooms/context", s.auth(core.PermChat, http.HandlerFunc(s.roomContext)))
	m.Handle("GET /api/v1/rooms/{id}", s.auth(core.PermChat, http.HandlerFunc(s.room)))
	m.Handle("GET /api/v1/rooms/{id}/audit", s.auth(core.PermUsers, http.HandlerFunc(s.roomAudit)))
	m.Handle("POST /api/v1/rooms/{id}/messages", s.auth(core.PermChat, http.HandlerFunc(s.sendRoomMessage)))
	m.Handle("GET /api/v1/rooms/{id}/participants", s.auth(core.PermChat, http.HandlerFunc(s.getRoomParticipants)))
	m.Handle("PUT /api/v1/rooms/{id}/participants", s.auth(core.PermChat, http.HandlerFunc(s.setRoomParticipants)))
	m.Handle("GET /api/v1/rooms/{id}/candidates", s.auth(core.PermChat, http.HandlerFunc(s.roomCandidates)))
	m.Handle("POST /api/v1/rooms/{id}/decisions", s.auth(core.PermChat, http.HandlerFunc(s.prepareRoomDecision)))
	m.Handle("GET /api/v1/rooms/{id}/decisions", s.auth(core.PermChat, http.HandlerFunc(s.roomDecisionHistory)))
	m.Handle("POST /api/v1/rooms/{id}/decisions/{decision}/confirm", s.auth(core.PermChat, http.HandlerFunc(s.confirmRoomDecision)))
	m.Handle("GET /api/v1/rooms/{id}/questions/{demand}", s.auth(core.PermChat, http.HandlerFunc(s.roomQuestionDetail)))
	m.Handle("GET /api/v1/rooms/{id}/questions", s.auth(core.PermChat, http.HandlerFunc(s.roomQuestionsPage)))
	m.Handle("GET /api/v1/rooms/{id}/reviews", s.auth(core.PermChat, http.HandlerFunc(s.roomReviewHistory)))
	m.Handle("POST /api/v1/rooms/{id}/reviews/{review}/reply", s.auth(core.PermChat, http.HandlerFunc(s.replyRoomReview)))
	m.Handle("GET /api/v1/room-reviews", s.auth(core.PermChat, http.HandlerFunc(s.roomReviewInbox)))
	m.Handle("POST /api/v1/chat", s.auth(core.PermChat, http.HandlerFunc(s.openChat)))
	m.Handle("GET /api/v1/chat", s.auth(core.PermChat, http.HandlerFunc(s.chats)))
	m.Handle("GET /api/v1/chat/audit", s.auth(core.PermUsers, http.HandlerFunc(s.chatAudit)))
	m.Handle("GET /api/v1/chat/audit/{id}", s.auth(core.PermUsers, http.HandlerFunc(s.chatAuditOne)))
	m.Handle("GET /api/v1/chat/{id}", s.auth(core.PermChat, http.HandlerFunc(s.chat)))
	// The stream of the turn open in a conversation (chatstream.go), for its owner. Not under
	// /chat/{id}/: that would be ambiguous with /chat/audit/{id}.
	m.Handle("GET /api/v1/chat/stream/{id}", s.auth(core.PermChat, http.HandlerFunc(s.chatStream)))
	m.Handle("POST /api/v1/chat/{id}/messages", s.auth(core.PermChat, http.HandlerFunc(s.ask)))
	m.Handle("POST /api/v1/chat/{id}/cancel", s.auth(core.PermChat, http.HandlerFunc(s.cancelTurn)))
	m.Handle("POST /api/v1/chat/{id}/retry", s.auth(core.PermChat, http.HandlerFunc(s.retryTurn)))
	m.Handle("POST /api/v1/chat/{id}/actions/{msg}/{n}", s.auth("", http.HandlerFunc(s.chatAction)))
	m.Handle("GET /api/v1/chat/{id}/policy/{msg}", s.auth(core.PermChat, http.HandlerFunc(s.chatPolicyForm)))
	// Questions, owners, bells, availability and news (questions.go, news.go). Answering a
	// question asks the permission of the action and a place in the product, checked by the engine.
	m.Handle("GET /api/v1/questions", s.auth("", http.HandlerFunc(s.questions)))
	m.Handle("GET /api/v1/questions/{id}", s.auth("", http.HandlerFunc(s.question)))
	m.Handle("POST /api/v1/questions/{id}/answer", s.auth("", http.HandlerFunc(s.answerQuestion)))
	m.Handle("GET /api/v1/demands/{id}/question", s.auth("", http.HandlerFunc(s.demandQuestion)))
	m.Handle("PUT /api/v1/demands/{id}/owner", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.demandOwner)))
	m.Handle("GET /api/v1/people", s.auth(core.PermProducts+"|"+core.PermDemandsOperate, http.HandlerFunc(s.people)))
	m.Handle("GET /api/v1/products/owners", s.auth("", http.HandlerFunc(s.productOwners)))
	m.Handle("GET /api/v1/products/{id}/subscription", s.auth("", http.HandlerFunc(s.subscription)))
	m.Handle("PUT /api/v1/products/{id}/subscription", s.auth("", http.HandlerFunc(s.subscription)))
	// The level of trust of the coordinator per product (trust.go): who manages it, or the owner and
	// the backup of the product.
	m.Handle("PUT /api/v1/products/{id}/trust", s.auth("", http.HandlerFunc(s.saveTrust)))
	m.Handle("GET /api/v1/coordinator/trust", s.auth("", http.HandlerFunc(s.coordinatorTrust)))
	// The proposals of a change of the registration and the recurring causes (registry.go): only a
	// person who edits products applies or dismisses a proposal; who manages the coordinator dismisses a
	// recurring cause.
	m.Handle("GET /api/v1/products/{id}/registry", s.auth(core.PermProducts+"|"+core.PermCoordinator, http.HandlerFunc(s.productRegistry)))
	m.Handle("GET /api/v1/registry/proposals", s.auth(core.PermProducts+"|"+core.PermCoordinator, http.HandlerFunc(s.listProposals)))
	m.Handle("POST /api/v1/registry/proposals/{id}/apply", s.auth(core.PermProducts, http.HandlerFunc(s.applyProposal)))
	m.Handle("POST /api/v1/registry/proposals/{id}/dismiss", s.auth(core.PermProducts, http.HandlerFunc(s.dismissProposal)))
	m.Handle("POST /api/v1/registry/recurring/{id}/dismiss", s.auth(core.PermCoordinator, http.HandlerFunc(s.dismissRecurring)))
	m.Handle("POST /api/v1/registry/recurring/{id}/state", s.auth(core.PermProducts, http.HandlerFunc(s.updateIncident)))
	m.Handle("GET /api/v1/me/subscriptions", s.auth("", http.HandlerFunc(s.mySubscriptions)))
	m.Handle("GET /api/v1/me/availability", s.auth("", http.HandlerFunc(s.availability)))
	m.Handle("PUT /api/v1/me/availability", s.auth("", http.HandlerFunc(s.availability)))
	m.Handle("GET /api/v1/me/news", s.auth("", http.HandlerFunc(s.news)))
	m.Handle("PUT /api/v1/me/news/read", s.auth("", http.HandlerFunc(s.readNews)))
	// The devices of the person and the key of the push (push.go); the administrator of the users
	// removes the devices of someone.
	m.Handle("GET /api/v1/push/key", s.auth("", http.HandlerFunc(s.pushKey)))
	m.Handle("GET /api/v1/me/devices", s.auth("", http.HandlerFunc(s.myDevices)))
	m.Handle("POST /api/v1/me/devices", s.auth("", http.HandlerFunc(s.addDevice)))
	m.Handle("DELETE /api/v1/me/devices/{id}", s.auth("", http.HandlerFunc(s.removeDevice)))
	m.Handle("POST /api/v1/me/devices/{id}/test", s.auth("", http.HandlerFunc(s.testDevice)))
	m.Handle("DELETE /api/v1/users/{id}/devices", s.auth(core.PermUsers, http.HandlerFunc(s.removeUserDevices)))
	m.Handle("POST /api/v1/demands/{id}/{action}", s.auth(core.PermDemandsOperate, http.HandlerFunc(s.control)))
	m.Handle("GET /api/v1/tokens", s.auth(core.PermIntegrations, http.HandlerFunc(s.tokens)))
	m.Handle("POST /api/v1/tokens", s.auth(core.PermIntegrations, http.HandlerFunc(s.createToken)))
	m.Handle("DELETE /api/v1/tokens/{id}", s.auth(core.PermIntegrations, http.HandlerFunc(s.deleteToken)))
	// The endpoint MCP (mcp.go): who manages the access keys turns it on.
	m.Handle("GET /api/v1/integrations/mcp", s.auth(core.PermIntegrations, http.HandlerFunc(s.mcpSettings)))
	m.Handle("PUT /api/v1/integrations/mcp", s.auth(core.PermIntegrations, http.HandlerFunc(s.saveMCPSettings)))
	m.Handle("GET /api/v1/system", s.auth("", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]any{"harnesses": []string{"claude", "codex"}, "platforms": []string{"linux", "windows"}, "stages": core.AgentStages, "version": productVersion, "execution": "docker", "approval": "pull_request_only", "drain": s.Engine.Draining(),
			// The ladder of the strategy (core/ladder.go): the strategies of a guidance, the fields of an
			// authorization template, the attempts per cause and the stages with an escalation route.
			"strategies": strategyChoices(), "template_fields": templateFieldChoices(),
			"attempts": map[string]int{"min": core.MinAttempts, "max": core.MaxAttempts, "default": core.DefaultAttempts}, "route_stages": core.RouteStages, "route_rungs": core.MaxRouteRungs,
			// What an account without a model runs with (core/model.go).
			"default_models": core.DefaultModels, "default_effort": core.DefaultEffort})
	})))
	// The drain for a deployment (settings.go, engine/drain.go).
	m.Handle("POST /api/v1/system/drain", s.auth(core.PermSettings, http.HandlerFunc(s.drain)))
	m.Handle("DELETE /api/v1/system/drain", s.auth(core.PermSettings, http.HandlerFunc(s.resumeDrain)))
	m.Handle("/api/", http.NotFoundHandler())
	m.Handle("/", s.Web)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		// The service worker (web/sw.js) and the manifest of the installed app come only from here.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		// The endpoint MCP, when it is on, checks the Origin itself (it also accepts the configured
		// ones); off, /mcp is no route and goes on as any other path.
		if r.URL.Path == "/mcp" && s.mcpOn() {
			s.mcp(w, r)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Header.Get("Origin") != "" {
			origin, err := url.Parse(r.Header.Get("Origin"))
			allowed := r.Header.Get("Origin") == strings.TrimRight(s.PublicURL, "/")
			if err == nil && origin.Host == r.Host && (origin.Scheme == "http" || origin.Scheme == "https") {
				allowed = true
			}
			if !allowed {
				problem(w, 403, errors.New("origem não autorizada"))
				return
			}
		}
		m.ServeHTTP(w, r)
	})
}
func (s *Server) products(w http.ResponseWriter, r *http.Request) {
	ps, err := store.List[core.Product](s.Store, "product")
	if err != nil {
		problem(w, 500, err)
		return
	}
	if !who(r).Can(core.PermProducts) {
		byID := map[string]core.Product{}
		for _, p := range ps {
			byID[p.ID] = p
		}
		out := []map[string]any{}
		for _, p := range ps {
			if !p.Enabled {
				continue
			}
			// The sources only as the request needs them to mention one (@slug): slug, name, mode
			// and use; never the URL, the branch, the folders or the path of a repository.
			sources := []map[string]string{}
			for _, src := range p.Sources {
				mode, use := src.Mode, src.Use
				if mode == "" {
					mode = core.SourceAlways
				}
				if use == "" {
					use = core.SourceConsult
				}
				sources = append(sources, map[string]string{"product_id": src.ProductID, "slug": byID[src.ProductID].Slug, "name": byID[src.ProductID].Name, "mode": mode, "use": use})
			}
			// card_import: the cards of the board of the product can be imported (cards.go). mine: the
			// person answers for the product (owner or backup), for the page Coordenador (trust.go).
			me := ownerOf(r)
			out = append(out, map[string]any{"id": p.ID, "name": p.Name, "description": p.Description, "enabled": p.Enabled, "slug": p.Slug, "reference_only": p.ReferenceOnly, "sources": sources, "card_import": p.Provider == "azure" && p.CredentialID != "", "triage": p.Triaging(),
				"mine": me != "" && (p.Owner == me || p.OwnerBackup == me)})
		}
		respond(w, 200, out)
		return
	}
	respond(w, 200, ps)
}
func (s *Server) saveProduct(w http.ResponseWriter, r *http.Request) {
	var in struct {
		core.Product
		Credential            string                       `json:"credential"`
		TestEnvValues         map[string]string            `json:"test_env_values"` // write-only; see prepareTestEnv
		DatabaseProfileValues map[string]map[string]string `json:"database_profile_values"`
		// The values of the variables of the service of the environment of the demands (decision 101),
		// write-only as the ones of the test environment; remove takes the registration away.
		DemandEnvironmentValues map[string]string `json:"demand_environment_values"`
		DemandEnvironmentRemove bool              `json:"demand_environment_remove"`
		// The webhook for notices is write-only too: empty keeps the current one, remove clears it.
		NotifyWebhook       string `json:"notify_webhook"`
		NotifyWebhookRemove bool   `json:"notify_webhook_remove"`
		// Answerers says the form sends who answers (owner, owner_backup, ladder): without it, the
		// saved ones are kept, so a client that does not know them never clears them.
		Answerers bool `json:"answerers"`
		// Escalation says the form sends the attempts per cause and the escalation routes
		// (attempts_per_cause, routes): without it, the saved ones are kept.
		Escalation bool `json:"escalation"`
		// WaitDeadline says the form sends the deadline of a wait for a person (wait_deadline_days):
		// without it, the saved one is kept.
		WaitDeadline bool `json:"wait_deadline"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.NotifyWebhook = strings.TrimSpace(in.NotifyWebhook)
	if in.NotifyWebhook != "" {
		err := notify.ValidateGoogleChat(in.NotifyWebhook)
		if err == nil && in.NotifyWebhookRemove {
			err = errors.New("informe um webhook novo ou peça a remoção, não os dois")
		}
		if err != nil {
			problem(w, 400, err)
			return
		}
	}
	p := in.Product
	p.ID = r.PathValue("id")
	p.CredentialID = ""
	p.NotifyWebhookID = ""
	p.CreatedAt = core.Now()
	// The slug is unique and the sources point to registered products: saves are serialized so
	// that two of them never take the same slug.
	s.productMu.Lock()
	defer s.productMu.Unlock()
	var old core.Product
	failureStatus := 500
	persist := func() error {
		if p.ID != "" {
			if err := s.Store.Get("product", p.ID, &old); err != nil {
				failureStatus = 404
				return errors.New("produto não encontrado")
			}
			p.CreatedAt = old.CreatedAt
			p.CredentialID = old.CredentialID
			p.NotifyWebhookID = old.NotifyWebhookID
			if p.RepoURL != old.RepoURL {
				failureStatus = 400
				return errors.New("repositório é imutável; cadastre outro produto para trocar a origem")
			}
		} else {
			p.ID = core.ID()
		}
		products, err := store.List[core.Product](s.Store, "product")
		if err != nil {
			failureStatus = 500
			return err
		}
		// Empty slug: the current one when editing (it is stable), one generated from the name otherwise.
		if p.Slug = strings.TrimSpace(p.Slug); p.Slug == "" {
			p.Slug = old.Slug
		}
		if p.Slug == "" {
			taken := map[string]bool{}
			for _, other := range products {
				if other.ID != p.ID {
					taken[other.Slug] = true
				}
			}
			p.Slug = core.UniqueSlug(p.Name, taken)
		}
		// Who answers is kept from the registration when the form does not know it (a client of before);
		// the owner that left is only cleared by choosing another.
		if !in.Answerers {
			p.Owner, p.OwnerBackup, p.Ladder = old.Owner, old.OwnerBackup, old.Ladder
		}
		if !in.Escalation {
			p.AttemptsPerCause, p.Routes = old.AttemptsPerCause, old.Routes
		}
		// The level of trust of the coordinator and its ceilings change only through PUT
		// /products/{id}/trust (trust.go): a save of the product keeps them; a new product has none (the
		// level with authorization).
		p.Trust, p.TrustCeilings = old.Trust, old.TrustCeilings
		// An older client does not revoke a health policy accidentally. Disabling is
		// explicit: health: {enabled:false}; a new product stays off.
		if p.Health == nil {
			p.Health = old.Health
		}
		p.OwnerGone = old.OwnerGone
		if p.Owner != "" {
			p.OwnerGone = nil
		}
		// The deadline of a wait for a person (engine/waitdeadline.go): kept unless the form sends it; the
		// moment it was turned on is the controller's, so turning it on never ends a demand that waited
		// before; another number of days keeps it.
		if !in.WaitDeadline {
			p.WaitDeadlineDays = old.WaitDeadlineDays
		}
		p.WaitDeadlineAt = old.WaitDeadlineAt
		if p.WaitDeadlineDays > 0 && old.WaitDeadlineDays <= 0 {
			p.WaitDeadlineAt = core.Now()
		}
		// A client that does not know the environment of the demands keeps it.
		keepDemandEnv(&p, old, in.DemandEnvironmentRemove)
		// The privacy section (decision 109): omitted, the saved one is kept; both options off is no
		// section, as a registration from before it existed.
		if p.Privacy == nil {
			p.Privacy = old.Privacy
		}
		core.CleanPrivacy(&p)
		// The automatic import of cards and the refusal of the analysis (decision 117): omitted, the
		// saved ones are kept; the refusal turned off is no section.
		if p.AutoImport == nil {
			p.AutoImport = old.AutoImport
		}
		if p.Reach == nil {
			p.Reach = old.Reach
		}
		core.CleanReach(&p)
		// The deep triage (decision 114): omitted, the saved one is kept.
		core.KeepDeepTriage(&p, old)
		// The move of the card in the boards (decision 112): omitted, the saved one is kept; a section
		// without a place is no section. Checked below with the rest (validateProduct). A product
		// that leaves Azure DevOps has no boards: the section it did not send goes away with them.
		if p.CardFlow == nil && p.Provider == "azure" {
			p.CardFlow = old.CardFlow
		} else if p.CardFlow != nil && p.CardFlow.Types == nil && old.CardFlow != nil && p.Provider == "azure" {
			// A client from before the flows by type of card (decision 113) sends only the general
			// flow: the saved ones by type are kept. An empty list takes them away.
			p.CardFlow.Types = old.CardFlow.Types
		}
		if err := s.validateProduct(&p, products); err != nil {
			failureStatus = 400
			return err
		}
		secretWrites, status, err := s.prepareTestEnv(&p, old, in.TestEnvValues)
		if err != nil {
			failureStatus = status
			return err
		}
		if secretWrites == nil {
			secretWrites = map[string]string{}
		}
		profileWrites, status, err := s.prepareDatabaseProfiles(&p, old, in.DatabaseProfileValues)
		if err != nil {
			failureStatus = status
			return err
		}
		for key, value := range profileWrites {
			secretWrites[key] = value
		}
		serviceWrites, status, err := s.prepareServiceEnv(&p, old, in.DemandEnvironmentValues)
		if err != nil {
			failureStatus = status
			return err
		}
		for key, value := range serviceWrites {
			secretWrites[key] = value
		}
		if in.Credential != "" {
			if p.CredentialID == "" {
				p.CredentialID = core.ID()
			}
			secretWrites[p.CredentialID] = in.Credential
		}
		if in.NotifyWebhook != "" {
			if p.NotifyWebhookID == "" {
				p.NotifyWebhookID = core.ID()
			}
			secretWrites[p.NotifyWebhookID] = in.NotifyWebhook
		} else if in.NotifyWebhookRemove {
			p.NotifyWebhookID = ""
		}
		if err := s.Vault.PutDocumentSecrets("product", p.ID, p, secretWrites); err != nil {
			failureStatus = 500
			return err
		}
		if old.NotifyWebhookID != "" && p.NotifyWebhookID == "" {
			s.Vault.Delete(old.NotifyWebhookID)
		}
		if old.DemandEnvironment != nil && old.DemandEnvironment.ServiceEnvID != "" && (p.DemandEnvironment == nil || p.DemandEnvironment.ServiceEnvID == "") {
			s.Vault.Delete(old.DemandEnvironment.ServiceEnvID)
		}
		return nil

	}
	var saveErr error
	if s.Engine != nil {
		saveErr = s.Engine.WithProductRegistration(persist, p.ID)
	} else {
		saveErr = persist()
	}
	if saveErr != nil {
		if errors.Is(saveErr, engine.ErrDecisionPublicationBusy) {
			failureStatus = http.StatusConflict
		}
		problem(w, failureStatus, saveErr)
		return
	}
	// New weights or scales give a new score to the cards still waiting for a decision, without
	// running the agent again (decision 39). The product is saved either way.
	if s.Engine != nil && old.ID != "" {
		if _, err := s.Engine.RescoreIntakes(old, p, who(r).Name); err != nil {
			slog.Warn("triagem: cards não recalculados", "produto", p.Name, "erro", err)
		}
	}
	saved := who(r).Name + " · " + p.Name
	if changes := core.PrivacyChanges(old, p); len(changes) > 0 {
		saved += " · privacidade: " + strings.Join(changes, ", ")
	}
	if changes := core.CardFlowChanges(old, p); len(changes) > 0 {
		saved += " · movimentação do card: " + strings.Join(changes, ", ")
	}
	if changes := core.IntakeChanges(old, p); len(changes) > 0 {
		saved += " · entrada de cards: " + strings.Join(changes, ", ")
	}
	s.Store.Event("", "product_saved", saved)
	// A limit raised or a shared resource changed by hand: the proposals it does are applied, the
	// recurring causes it answers resolved, and the stops it affects answered by rule
	// (engine/registry.go).
	if s.Engine != nil && old.ID != "" {
		s.Engine.RegistryChanged(old, p, who(r).Name, "")
	}
	// The deadline turned on, changed or turned off takes effect at the next tick (engine/waitdeadline.go).
	if s.Engine != nil && old.WaitDeadlineDays != p.WaitDeadlineDays {
		s.Engine.WaitDeadlineSaved()
	}
	respond(w, 200, p)
}

// validateProduct runs the validations of the form of the product on p (normalizing it), against the
// other products: the ones of a save, and of a proposal of a change of the registration applied.
func (s *Server) validateProduct(p *core.Product, products []core.Product) error {
	for _, err := range []error{core.ValidateProduct(p), gitops.ValidateRepo(p.RepoURL), gitops.ValidateBranch(p.BaseBranch), gitops.ValidateBranch(p.TargetBranch), forge.Validate(*p), core.CheckSources(*p, products), sourceBranches(*p), triageFilter(*p), autoImportFilter(*p), s.checkOwners(*p)} {
		if err != nil {
			return err
		}
	}
	// The places of the card in the boards (decision 112): the section normalized, then each board
	// checked against the organization of the product.
	if err := core.CleanCardFlow(p); err != nil {
		return err
	}
	return cardFlow(*p)
}

// sourceBranches checks the branch names typed in the sources of a product.
func sourceBranches(p core.Product) error {
	for _, src := range p.Sources {
		if src.Branch == "" {
			continue
		}
		if err := gitops.ValidateBranch(src.Branch); err != nil {
			return errors.New("branch inválida numa fonte de consulta: " + src.Branch)
		}
	}
	return nil
}

// testNotice sends a test message to the webhook the product's notices go to and answers with
// the result; neither the response nor the event carries the URL.
func (s *Server) testNotice(w http.ResponseWriter, r *http.Request) {
	destination, err := s.Engine.TestNotice(r.Context(), r.PathValue("id"), who(r).Name)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("produto não encontrado"))
	case errors.Is(err, engine.ErrNoWebhook):
		problem(w, 409, err)
	case err != nil:
		problem(w, 502, err)
	default:
		respond(w, 200, map[string]any{"ok": true, "destination": destination})
	}
}
func (s *Server) agents(w http.ResponseWriter, r *http.Request) {
	snapshot, err := s.Engine.SnapshotAgents()
	if err != nil {
		problem(w, 500, err)
		return
	}
	out := []map[string]any{}
	checks := snapshot.Quota
	for _, a := range snapshot.Agents {
		var m map[string]any
		json.Unmarshal([]byte(core.JSON(a)), &m)
		m["busy"] = snapshot.Busy[a.ID]
		// The pause of an account without use left, in the words of every screen.
		if until, err := time.Parse(time.RFC3339Nano, a.CooldownUntil); err == nil && until.After(time.Now()) {
			m["wait"] = core.NoQuota(until, time.Now())
		}
		// The check of its franchise a person asked: running, or how the latest ended (engine/quota.go).
		if c, ok := checks[a.ID]; ok {
			m["quota_check"] = c
		}
		out = append(out, m)
	}
	respond(w, 200, out)
}
func (s *Server) saveAgent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		core.Agent
		Credential string `json:"credential"`
	}
	if !decode(w, r, &in) {
		return
	}
	a := in.Agent
	a.ID = r.PathValue("id")
	a.CreatedAt = core.Now()
	a.CredentialID = ""
	a.LastError = ""
	a.CooldownUntil = ""
	a.Quarantine = nil
	existing := a.ID != ""
	if !existing {
		a.ID = core.ID()
	}
	a.Model = strings.TrimSpace(a.Model)
	a.RoleModels = core.CleanRoleModels(a)
	if err := core.ValidateAgent(a); err != nil {
		problem(w, 400, err)
		return
	}
	if in.Credential != "" && a.AuthMode == "codex_auth_json" {
		var data map[string]json.RawMessage
		if json.Unmarshal([]byte(in.Credential), &data) != nil || data["tokens"] == nil {
			problem(w, 400, errors.New("importe o auth.json completo gerado pelo login do Codex; não use o código temporário de dispositivo"))
			return
		}
	}
	status := http.StatusInternalServerError
	err := s.Engine.UpdateAgent(a.ID, func() error {
		if existing {
			var old core.Agent
			if err := s.Store.Get("agent", a.ID, &old); err != nil {
				status = http.StatusNotFound
				return errors.New("agente não encontrado")
			}
			a.CreatedAt = old.CreatedAt
			if a.Harness == old.Harness && a.AuthMode == old.AuthMode {
				a.CredentialID = old.CredentialID
				// A refused credential stays out of the draw until a new one is saved: editing the
				// name or the roles does not renew it (decision 41, phase 0).
				if in.Credential == "" && old.Quarantine != nil {
					a.Quarantine, a.LastError = old.Quarantine, old.LastError
				}
			}
		}
		if in.Credential != "" {
			id, err := s.Vault.Put(a.CredentialID, in.Credential)
			if err != nil {
				return err
			}
			a.CredentialID = id
		}
		if a.Enabled && a.CredentialID == "" {
			status = http.StatusBadRequest
			return errors.New("cadastre uma credencial para ativar o agente")
		}
		return s.Store.Put("agent", a.ID, a)
	})
	if err != nil {
		if errors.Is(err, engine.ErrAgentBusy) {
			status = http.StatusConflict
		}
		problem(w, status, err)
		return
	}
	s.Store.Event("", "agent_saved", who(r).Name+" · "+a.Name)
	// An account of coordination usable again: the stops that waited for one are looked at now.
	s.Engine.AgentSaved(a, who(r).Name)
	respond(w, 200, a)
}

// reactivateAgent brings back to the draw an account a refused credential took out of it, without
// testing the credential: there is no test that does not spend the use of the account. If it is
// still refused, the next stage takes it out again.
func (s *Server) reactivateAgent(w http.ResponseWriter, r *http.Request) {
	a, err := s.Engine.ReactivateAgent(r.PathValue("id"), who(r).Name)
	switch {
	case errors.Is(err, engine.ErrNotQuarantined):
		problem(w, 409, err)
	case errors.Is(err, engine.ErrAgentBusy):
		problem(w, 409, err)
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("agente não encontrado"))
	case err != nil:
		problem(w, 500, err)
	default:
		respond(w, 200, a)
	}
}

// checkAgentQuota asks the controller to check whether an account paused for its limit of use has use
// again (engine/quota.go): whoever administers the account may have reset its franchise or bought
// credits, and the pause only ends by itself at the moment the provider gave. The check is one small
// run of the harness with the account, started by the next round of the queue; the answer here is
// only that it was asked (202), and GET /agents and GET /team tell how it goes and how it ended.
func (s *Server) checkAgentQuota(w http.ResponseWriter, r *http.Request) {
	err := s.Engine.CheckQuota(r.PathValue("id"), who(r).Name)
	switch {
	case errors.Is(err, engine.ErrNotPaused), errors.Is(err, engine.ErrQuotaRunning), errors.Is(err, engine.ErrQuotaBusy), errors.Is(err, engine.ErrQuotaDraining):
		problem(w, 409, err)
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, errors.New("agente não encontrado"))
	case err != nil:
		problem(w, 500, err)
	default:
		respond(w, 202, map[string]any{"quota_check": engine.QuotaState{Running: true}})
	}
}
func (s *Server) demands(w http.ResponseWriter, r *http.Request) {
	ds, err := store.List[core.Demand](s.Store, "demand")
	if err != nil {
		problem(w, 500, err)
		return
	}
	on := engine.LoadSettings(s.Store, s.Defaults).CostCeilingOn()
	for i := range ds {
		ds[i] = core.CostPreview(ds[i], on)
	}
	respond(w, 200, ds)
}
func (s *Server) createDemand(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProductID    string                `json:"product_id"`
		Title        string                `json:"title"`
		Description  string                `json:"description"`
		Acceptance   string                `json:"acceptance"`
		StageHarness map[core.Stage]string `json:"stage_harness"`
		Paused       bool                  `json:"paused"`   // created on hold: no agent takes it until released
		Priority     bool                  `json:"priority"` // scheduled before demands without priority

		Kind           string `json:"kind"`            // bug, improvement or test, required
		VisualProposal bool   `json:"visual_proposal"` // improvements only
		// TestBranch, required in a demand of kind test and refused in the others, is the branch of
		// the repository of the product the card was developed on (core.TestScope).
		TestBranch string `json:"test_branch"`
		// Mentions are slugs of sources of the product the request asks for, besides the
		// @slug found in the text (core.ResolveMentions).
		Mentions []string `json:"mentions"`
		// Ref is the internal ID of the demand, required: the number of the board card or
		// another unique identifier. It names the branch (core.BranchName).
		Ref string `json:"ref"`
	}
	// With an attachment the request is multipart: the same JSON in "demand", the zip in "attachment".
	var up *upload
	if multipartRequest(r) {
		var body []byte
		var ok bool
		if up, body, ok = s.receive(w, r, true); !ok {
			return
		}
		defer up.discard()
		r.Body = io.NopCloser(bytes.NewReader(body))
	}
	if !decode(w, r, &in) {
		return
	}
	if err := cleanRequest(&in.Title, &in.Description, in.StageHarness); err != nil {
		problem(w, 400, err)
		return
	}
	if err := core.ValidateRequestKind(in.Kind, in.VisualProposal, in.TestBranch); err != nil {
		problem(w, 400, err)
		return
	}
	ref, err := core.CleanRef(in.Ref)
	if err != nil {
		problem(w, 400, err)
		return
	}
	in.Ref = ref
	var p core.Product
	if err := s.Store.Get("product", in.ProductID, &p); err != nil || !p.Enabled {
		problem(w, 400, errors.New("produto não encontrado ou inativo"))
		return
	}
	if p.ReferenceOnly {
		problem(w, 400, fmt.Errorf("o produto %s é só de referência: serve de fonte de consulta para outros produtos e não recebe demandas", p.Name))
		return
	}
	branch := ""
	if in.Kind == core.Test {
		if branch, err = core.CleanTestBranch(p, in.TestBranch); err != nil {
			problem(w, 400, err)
			return
		}
		in.TestBranch = branch
	}
	mentions, err := s.mentions(p, in.Mentions, nil, in.Title, in.Description, in.Acceptance)
	if err != nil {
		problem(w, mentionStatus(err), err)
		return
	}
	d := newDemand(p, in.Title, in.Description, in.Acceptance, in.Kind, in.VisualProposal, routing(p, in.StageHarness), mentions, who(r).Name, in.Paused, in.Priority)
	d.Owner = ownerOf(r)
	d.Ref = in.Ref
	d.SetTestBranch(branch)
	key := r.Header.Get("Idempotency-Key")
	if len(key) > 200 {
		problem(w, 400, errors.New("Idempotency-Key excede 200 caracteres"))
		return
	}
	if key != "" {
		key = who(r).ID + ":" + key
	}
	hash := security.Hash(core.JSON(in))
	if up != nil {
		// The zip is in place before the demand exists: no agent can take it without the file.
		hash = security.Hash(core.JSON(in) + "\nattachment " + up.meta.SHA256)
		if err := s.attach(&d, up, who(r).Name); err != nil {
			problem(w, 500, err)
			return
		}
	}
	dir := filepath.Dir(core.AttachmentPath(s.Engine.Root, d))
	// The ref is unique among the demands of the product: the check and the creation are one
	// step (importMu, shared with the import of cards). An idempotent repetition is not a conflict.
	s.importMu.Lock()
	if other, err := s.refInUse(p.ID, d.Ref, "", d.Kind); err != nil || other != nil {
		if err == nil && key != "" {
			if id, _ := s.Store.IdempotentDemand(key); id == other.ID {
				other = nil
			}
		}
		if err != nil || other != nil {
			s.importMu.Unlock()
			if up != nil {
				os.RemoveAll(dir)
			}
			if err != nil {
				problem(w, 500, err)
			} else {
				problem(w, 409, refConflict(d.Ref, *other))
			}
			return
		}
	}
	d, reused, err := s.Store.CreateDemand(d, key, hash)
	s.importMu.Unlock()
	if up != nil && (err != nil || reused) {
		os.RemoveAll(dir) // not created, or an idempotent repetition of an existing demand
	}
	if err != nil {
		if errors.Is(err, store.ErrIdempotency) {
			problem(w, 409, err)
		} else {
			problem(w, 500, err)
		}
		return
	}
	status := 201
	if reused {
		status = 200
	} else {
		message := "Demanda recebida de " + who(r).Name + ", " + kindNames[in.Kind]
		if d.Test != nil {
			message += " na branch " + d.Test.Branch
		}
		if in.VisualProposal {
			message += " com pedido de proposta visual"
		}
		if in.Paused {
			message += ", em espera"
		}
		if in.Priority {
			message += ", com prioridade"
		}
		if d.Attachment != nil {
			message += fmt.Sprintf(", com anexo %s (%d arquivo(s))", d.Attachment.Name, d.Attachment.Files)
		}
		if len(d.Mentions) > 0 {
			message += ", mencionando as fontes de consulta " + core.MentionList(d.Mentions)
		}
		s.Store.Event(d.ID, "created", message+".")
	}
	respond(w, status, d)
}

// newDemand is a demand as it enters the backlog of product p, on hold when paused.
func newDemand(p core.Product, title, description, acceptance, kind string, visual bool, harness map[core.Stage]string, mentions []core.SourceMention, by string, paused, priority bool) core.Demand {
	d := core.Demand{ID: core.ID(), ProductID: p.ID, Product: p, Title: title, Description: description, Acceptance: acceptance, StageHarness: harness, Status: "queued", Stage: core.Analysis, Iteration: 1, CreatedAt: core.Now(), UpdatedAt: core.Now(), RequestedBy: by, Feedback: []string{}, Authors: []string{}, Testers: []string{}, Reviewers: []string{}, Priority: priority, Kind: kind, VisualProposal: visual, Mentions: mentions}
	// A test has only the testing: it waits in the backlog already in that stage.
	d.Stage = core.FirstStage(d)
	if paused {
		d.Status = "paused"
		d.Error = "Criada em espera; nenhum agente assume até ser liberada."
	}
	return d
}

// mentions resolves the sources a request mentions (the structured field and the @slug of the
// texts) against the sources of its product p, as frozen in the demand, with the current
// registration translating slugs to products (core.ResolveMentions).
func (s *Server) mentions(p core.Product, explicit []string, previous []core.SourceMention, texts ...string) ([]core.SourceMention, error) {
	products, err := store.List[core.Product](s.Store, "product")
	if err != nil {
		return nil, err
	}
	return core.ResolveMentions(p, explicit, previous, products, texts...)
}

// mentionStatus is 400 for a mention refused by the rules and 500 for anything else.
func mentionStatus(err error) int {
	var refused *core.MentionError
	if errors.As(err, &refused) {
		return 400
	}
	return 500
}

// kindNames are the labels of the kinds of demand in events.
var kindNames = map[string]string{core.Bug: "correção (bug)", core.Improvement: "melhoria", core.Test: "teste de card já desenvolvido"}

// cleanRequest trims and validates the fields of a request shared by creation
// and backlog edition.
func cleanRequest(title, description *string, stageHarness map[core.Stage]string) error {
	*title = strings.TrimSpace(*title)
	*description = strings.TrimSpace(*description)
	if *title == "" || *description == "" || len(*title) > 180 || len(*description) > 80000 {
		return errors.New("informe título (até 180 caracteres) e descrição (até 80.000 caracteres)")
	}
	return core.Routing(stageHarness)
}

// routing applies the requested harness per stage over the product defaults.
func routing(p core.Product, requested map[core.Stage]string) map[core.Stage]string {
	out := map[core.Stage]string{}
	for _, st := range core.AgentStages {
		out[st] = p.StageHarness[st]
		if h, ok := requested[st]; ok {
			out[st] = h
		}
	}
	return out
}

// editDemand changes the request while the demand is in the backlog.
func (s *Server) editDemand(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title        string                `json:"title"`
		Description  string                `json:"description"`
		Acceptance   string                `json:"acceptance"`
		StageHarness map[core.Stage]string `json:"stage_harness"`

		Kind           string `json:"kind"`
		VisualProposal bool   `json:"visual_proposal"`
		// TestBranch is the branch of a demand of kind test, required with that kind.
		TestBranch string `json:"test_branch"`
		// Mentions replace the structured mentions; the @slug of the texts are added to them.
		Mentions []string `json:"mentions"`
		// Ref, when sent, replaces the internal ID (not of a demand imported from a card, whose
		// ref is the card number); unique in the product like at creation.
		Ref *string `json:"ref"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Ref != nil {
		ref, err := core.CleanRef(*in.Ref)
		if err != nil {
			problem(w, 400, err)
			return
		}
		in.Ref = &ref
	}
	// The uniqueness of the ref is checked and saved in one step with the creations (importMu).
	s.importMu.Lock()
	defer s.importMu.Unlock()
	if err := cleanRequest(&in.Title, &in.Description, in.StageHarness); err != nil {
		problem(w, 400, err)
		return
	}
	if err := core.ValidateRequestKind(in.Kind, in.VisualProposal, in.TestBranch); err != nil {
		problem(w, 400, err)
		return
	}
	if in.Kind == core.Test {
		// The form of the name is checked here (400); against the product of the demand, below.
		if _, err := core.CleanTestBranch(core.Product{}, in.TestBranch); err != nil {
			problem(w, 400, err)
			return
		}
	}
	d, err := s.Engine.EditBacklog(r.PathValue("id"), who(r).Name, func(d *core.Demand) ([]string, error) {
		changed := []string{}
		// Checked against the sources of the product frozen in the demand, under the engine
		// lock like the rest of the request. Without the field, the structured mentions stay:
		// the ones the current text does not carry.
		explicit := in.Mentions
		if explicit == nil {
			inText := map[string]bool{}
			for _, slug := range core.ExtractMentions(d.Title, d.Description, d.Acceptance) {
				inText[slug] = true
			}
			for _, m := range d.Mentions {
				if !inText[m.Slug] {
					explicit = append(explicit, m.Slug)
				}
			}
		}
		mentions, err := s.mentions(d.Product, explicit, d.Mentions, in.Title, in.Description, in.Acceptance)
		if err != nil {
			return nil, err
		}
		if !core.SameMentions(mentions, d.Mentions) {
			changed = append(changed, "fontes mencionadas ("+core.MentionList(mentions)+")")
		}
		d.Mentions = mentions
		branch, was := "", ""
		if in.Kind == core.Test {
			if branch, err = core.CleanTestBranch(d.Product, in.TestBranch); err != nil {
				return nil, refError{err}
			}
		}
		if d.Test != nil {
			was = d.Test.Branch
		}
		if d.Kind != in.Kind {
			// The ID a test took from a demand that ended is not free for another kind.
			if in.Ref == nil || *in.Ref == d.Ref {
				other, err := s.refInUse(d.ProductID, d.Ref, d.ID, in.Kind)
				if err != nil {
					return nil, err
				}
				if other != nil {
					return nil, refConflict(d.Ref, *other)
				}
			}
			d.Kind = in.Kind
			d.SetTestBranch(branch)
			// A test waits in the backlog in the testing; the other kinds, in the analysis.
			d.Stage = core.FirstStage(*d)
			changed = append(changed, "tipo ("+kindNames[in.Kind]+")")
		}
		if branch != was {
			d.SetTestBranch(branch)
			if branch != "" {
				changed = append(changed, "branch do card ("+branch+")")
			}
		}
		if in.Ref != nil && *in.Ref != d.Ref {
			// The ID of a demand of a card is the number of the card; a linked demand carries the
			// card of its origin and its ID only when its product does not use it.
			if d.External != nil && d.LinkedFrom == nil {
				return nil, errRefFromCard
			}
			other, err := s.refInUse(d.ProductID, *in.Ref, d.ID, d.Kind)
			if err != nil {
				return nil, err
			}
			if other != nil {
				return nil, refConflict(*in.Ref, *other)
			}
			d.Ref = *in.Ref
			d.NameBranch()
			changed = append(changed, "ID interno ("+d.Ref+", branch "+d.Branch+")")
		}
		if d.VisualProposal != in.VisualProposal {
			d.VisualProposal = in.VisualProposal
			changed = append(changed, map[bool]string{true: "proposta visual pedida", false: "proposta visual retirada"}[in.VisualProposal])
		}
		if d.Title != in.Title {
			d.Title = in.Title
			changed = append(changed, "título")
		}
		if d.Description != in.Description {
			d.Description = in.Description
			changed = append(changed, "descrição")
		}
		if d.Acceptance != in.Acceptance {
			d.Acceptance = in.Acceptance
			changed = append(changed, "critérios de aceite")
		}
		// "" and "random" both mean a draw; only a real change is recorded.
		draw := func(m map[core.Stage]string) string {
			out := map[core.Stage]string{}
			for _, st := range core.AgentStages {
				out[st] = m[st]
				if out[st] == "" {
					out[st] = "random"
				}
			}
			return core.JSON(out)
		}
		if next := routing(d.Product, in.StageHarness); draw(next) != draw(d.StageHarness) {
			d.StageHarness = next
			changed = append(changed, "preferência de harness")
		}
		return changed, nil
	})
	if err != nil {
		switch {
		case errors.Is(err, sql.ErrNoRows):
			problem(w, 404, errors.New("demanda não encontrada"))
		case errors.Is(err, engine.ErrNotBacklog), errors.As(err, new(refError)):
			problem(w, 409, err)
		default:
			problem(w, mentionStatus(err), err)
		}
		return
	}
	respond(w, 200, d)
}

// moreCycles grants extra rework cycles to a demand stopped by the cycle limit.
func (s *Server) moreCycles(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Additional int `json:"additional"`
		// Hours are the hours of execution more, only at the cost ceiling (decision 97).
		Hours int `json:"hours"`
		// Text, optional, guides the stages from now on; required to settle an impasse.
		Text string `json:"text"`
		// Strategy, optional, is the strategy of the guidance (core.Strategies).
		Strategy string `json:"strategy"`
	}
	if !decode(w, r, &in) {
		return
	}
	if _, err := core.CleanStrategy(in.Strategy, false); err != nil {
		problem(w, 400, err)
		return
	}
	// Opened from an action of the chat, it goes by the way of the chat (chat.go).
	a, done, ok := s.decisionActor(w, r, core.ActMoreCycles)
	if !ok {
		return
	}
	act := engine.Action{Kind: core.ActMoreCycles, Demand: r.PathValue("id"), N: in.Additional, Hours: in.Hours, Text: in.Text, Strategy: in.Strategy}
	d, err := s.Engine.Execute(r.Context(), act, a)
	if err == nil {
		decision := core.Decision(act.Kind, act.Demand, act.N, act.Text, nil)
		decision.Strategy = in.Strategy
		done(decision)
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	respond(w, 200, d)
}

// approveProposal approves the proposal of an improvement waiting for a human.
// The body is optional: preexisting carries, in order, the decision on each preexisting problem
// the analysis declared (ignore or resolve; decision 35).
func (s *Server) approveProposal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Preexisting []string `json:"preexisting"`
	}
	// The approval always ignored its body: other fields stay accepted and ignored.
	if body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20)); err != nil || (len(bytes.TrimSpace(body)) > 0 && json.Unmarshal(body, &in) != nil) {
		problem(w, 400, errors.New("JSON inválido"))
		return
	}
	var d core.Demand
	err := s.decideAround(r, core.ActApproveProposal, func() (err error) {
		d, err = s.Engine.ApproveProposal(r.PathValue("id"), who(r).Name, in.Preexisting)
		return err
	})
	proposalResult(w, d, err)
}

// acceptRule accepts the business rule change of a blocked bug; the text is optional.
func (s *Server) acceptRule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text        string   `json:"text"`
		Preexisting []string `json:"preexisting"`
	}
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return
	}
	text, err := core.CleanDecisionText(in.Text, false)
	if err != nil {
		problem(w, 400, err)
		return
	}
	var d core.Demand
	err = s.decideAround(r, core.ActAcceptRule, func() (err error) {
		d, err = s.Engine.AcceptRule(r.PathValue("id"), text, who(r).Name, in.Preexisting)
		return err
	})
	proposalResult(w, d, err)
}

// decidePreexisting decides the preexisting problems of a bug held after its analysis
// (decision 35): preexisting has one choice per undecided problem, in order; text is optional.
func (s *Server) decidePreexisting(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text        string   `json:"text"`
		Preexisting []string `json:"preexisting"`
	}
	if !decode(w, r, &in) {
		return
	}
	text, err := core.CleanDecisionText(in.Text, false)
	if err != nil {
		problem(w, 400, err)
		return
	}
	a, done, ok := s.decisionActor(w, r, core.ActDecidePreexisting)
	if !ok {
		return
	}
	d, err := s.Engine.Execute(r.Context(), engine.Action{Kind: core.ActDecidePreexisting, Demand: r.PathValue("id"), Choices: in.Preexisting, Text: text}, a)
	if err == nil {
		done(core.Decision(core.ActDecidePreexisting, d.ID, 0, text, in.Preexisting))
	}
	proposalResult(w, d, err)
}

// decideUnverifiable decides the criteria a stage declared it cannot verify on the platform
// (core/unverifiable.go): unverifiable has one choice per pending criterion, in order (accept or
// insist); text is required when one insists, and goes to the stage as its guidance.
func (s *Server) decideUnverifiable(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text         string   `json:"text"`
		Unverifiable []string `json:"unverifiable"`
	}
	if !decode(w, r, &in) {
		return
	}
	text, err := core.CleanUnverifiableText(in.Text, in.Unverifiable)
	if err != nil {
		problem(w, 400, err)
		return
	}
	a, done, ok := s.decisionActor(w, r, core.ActDecideUnverifiable)
	if !ok {
		return
	}
	d, err := s.Engine.Execute(r.Context(), engine.Action{Kind: core.ActDecideUnverifiable, Demand: r.PathValue("id"), Choices: in.Unverifiable, Text: text}, a)
	if err == nil {
		done(core.Decision(core.ActDecideUnverifiable, d.ID, 0, text, in.Unverifiable))
	}
	proposalResult(w, d, err)
}

// convertRule turns a blocked bug into an improvement. keep is required when the block is in
// the review (after development); the text is required.
func (s *Server) convertRule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Keep *bool  `json:"keep"`
		Text string `json:"text"`
	}
	if !decode(w, r, &in) {
		return
	}
	text, err := core.CleanDecisionText(in.Text, true)
	if err != nil {
		problem(w, 400, err)
		return
	}
	var d core.Demand
	err = s.decideAround(r, core.ActConvertRule, func() (err error) {
		d, err = s.Engine.ConvertRule(r.PathValue("id"), in.Keep, text, who(r).Name)
		return err
	})
	if errors.Is(err, engine.ErrKeepRequired) {
		problem(w, 400, err)
		return
	}
	proposalResult(w, d, err)
}

func proposalResult(w http.ResponseWriter, d core.Demand, err error) {
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	respond(w, 200, d)
}

// applyLimits brings the time limits of the current product registration to one demand.
func (s *Server) applyLimits(w http.ResponseWriter, r *http.Request) {
	d, err := s.Engine.Execute(r.Context(), engine.Action{Kind: core.ActApplyLimits, Demand: r.PathValue("id")}, actor(r))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	respond(w, 200, d)
}

// refreshSources resolves again the commits of the sources of consultation of one demand from
// the current registration (engine.RefreshSources). Without a new commit it answers 409 saying
// that nothing changed.
func (s *Server) refreshSources(w http.ResponseWriter, r *http.Request) {
	// Not tied to the request: the fetch is not cut halfway by a client that leaves, and the
	// result reaches the timeline even when it outlasts the response deadline.
	d, err := s.Engine.Execute(context.WithoutCancel(r.Context()), engine.Action{Kind: core.ActRefreshSources, Demand: r.PathValue("id")}, actor(r))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	respond(w, 200, d)
}

// includeSource includes in a demand that left the backlog one "on demand" source of its
// product that it did not receive (engine.IncludeSource). The source is named by product_id or
// by its current slug.
func (s *Server) includeSource(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProductID string `json:"product_id"`
		Slug      string `json:"slug"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := strings.TrimSpace(in.ProductID)
	if slug := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.Slug), "@")); id == "" && slug != "" {
		products, err := store.List[core.Product](s.Store, "product")
		if err != nil {
			problem(w, 500, err)
			return
		}
		for _, p := range products {
			if p.Slug == slug {
				id = p.ID
			}
		}
		if id == "" {
			problem(w, 400, fmt.Errorf("@%s não é o identificador curto de nenhum produto cadastrado", slug))
			return
		}
	}
	if id == "" {
		problem(w, 400, errors.New("informe a fonte a incluir: product_id ou slug"))
		return
	}
	d, err := s.Engine.Execute(context.WithoutCancel(r.Context()), engine.Action{Kind: core.ActIncludeSource, Demand: r.PathValue("id"), Product: id}, actor(r))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	respond(w, 200, d)
}
func (s *Server) demand(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64)
	view, err := s.demandView(r.PathValue("id"), after)
	// The question of the stop as the person sees it (questions.go): only where someone answers for
	// the demand, so a product without an owner gets the page of before; or where the coordinator asked a
	// person a question (engine/giveup.go), which goes first wherever the stop is shown.
	if err == nil {
		if list, _ := s.Store.Questions(r.PathValue("id")); len(list) > 0 && (view["owner"] != nil || list[len(list)-1].Ask != nil) {
			view["question"] = s.Engine.QuestionView(list[len(list)-1], viewer(r), time.Now())
		}
	}
	// The authorizations (policy.go): whether the person may save one for the product of the demand,
	// and the actions the coordinator took by itself, by event, with the rule that allowed each.
	if d, ok := view["demand"].(core.Demand); err == nil && ok {
		if s.coordinatorOn() {
			view["authorize"] = s.rightsOf(r).onProduct(d.ProductID)
		}
		if uses := s.policyUsesOfDemand(r, d); uses != nil {
			view["policy_uses"] = uses
		}
		// The recurring cause of its stop and the deadline of its wait (registry.go).
		s.demandRegistry(r, view, d)
		if decisions, decisionErr := s.exactDecisions(r, d); decisionErr == nil {
			view["preexisting_decisions"] = decisions
		} else {
			view["preexisting_decisions_error"] = "As decisões não puderam ser atualizadas. Atualize a demanda antes de confirmar outra decisão."
		}
	}
	switch {
	case errors.Is(err, errNoDemand):
		problem(w, 404, err)
	case err != nil:
		problem(w, 500, err)
	default:
		respond(w, 200, view)
	}
}
func (s *Server) control(w http.ResponseWriter, r *http.Request) {
	// The controls of the catalog go through the engine (Execute), which records who acted and the
	// outcome of a coordination; any other name gets the answer of Control, as before.
	run := func() error { return s.Engine.Control(r.PathValue("id"), r.PathValue("action"), who(r).Name) }
	if act := engine.ControlAction(r.PathValue("action")); act != "" {
		run = func() error {
			// Who releases a demand created on hold answers for it (questions.go), unless it has
			// a responsible person already.
			var before core.Demand
			release := act == core.ActResume && s.Store.Get("demand", r.PathValue("id"), &before) == nil && before.Status == "paused" && before.StartedAt == ""
			_, err := s.Engine.Execute(r.Context(), engine.Action{Kind: act, Demand: r.PathValue("id")}, actor(r))
			if err == nil && release {
				s.Engine.ClaimDemand(r.PathValue("id"), ownerOf(r))
			}
			return err
		}
	}
	if err := run(); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			problem(w, 404, errors.New("demanda não encontrada"))
		} else {
			problem(w, 409, err)
		}
		return
	}
	respond(w, 200, map[string]bool{"ok": true})
}
