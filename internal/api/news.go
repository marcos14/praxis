package api

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/store"
)

// The news of a person (Praxis 2 DS, Novidades; docs/COORDENADOR.md 8.9): what happened in the last
// days in the products the person follows or answers for, without asking anything of the person: a
// PR opened, a demand concluded without a PR, a stop that ended by itself, a question of the person
// answered by someone else; and, for who manages the products, a product left without an owner. The
// person marks them read; the menu shows a dot while some is not.

const (
	newsKind = "news_read"
	newsDays = 7
	newsMax  = 50
)

type newsItem struct {
	ID       string `json:"id"`
	At       string `json:"at"`
	Kind     string `json:"kind"`
	Tone     string `json:"tone"` // ok, human, fail or empty, as the timeline marks the line
	What     string `json:"what"`
	Detail   string `json:"detail,omitempty"`
	DemandID string `json:"demand_id,omitempty"`
	New      bool   `json:"new"`
}

type newsRead struct {
	At string `json:"at"`
}

// newsItems are the news of the person of the request, newest first, with the moment of the latest
// read mark.
func (s *Server) newsItems(r *http.Request) ([]newsItem, string) {
	out := []newsItem{}
	me := ownerOf(r)
	if me == "" {
		return out, ""
	}
	var read newsRead
	s.Store.Get(newsKind, me, &read)
	since := time.Now().Add(-newsDays * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	products, _ := store.List[core.Product](s.Store, "product")
	mine := map[string]bool{}
	names := map[string]string{}
	for _, p := range products {
		names[p.ID] = p.Name
		if p.Owner == me || p.OwnerBackup == me {
			mine[p.ID] = true
		}
	}
	subs, _ := s.Store.Subscriptions("", me)
	for _, sub := range subs {
		mine[sub.ProductID] = true
	}
	demands := map[string]core.Demand{}
	if ds, err := store.List[core.Demand](s.Store, "demand"); err == nil {
		for _, d := range ds {
			demands[d.ID] = d
		}
	}
	about := func(id string) (core.Demand, bool) {
		d, ok := demands[id]
		return d, ok && (mine[d.ProductID] || d.Owner == me)
	}
	label := func(d core.Demand) string {
		parts := []string{}
		if d.Ref != "" {
			parts = append(parts, "#"+d.Ref)
		}
		parts = append(parts, strings.TrimSpace(d.Title), names[d.ProductID])
		return strings.Join(parts, " · ")
	}
	// coordinated: the coordinator acted by itself under an authorization (engine/policy.go), as
	// progress of the demand; the question it closed is not a news of its own.
	// coordinator_late: stops wait for the analysis of the coordinator too long (engine/health.go),
	// for who manages the coordinator; so are the model of the coordinator unavailable and its ceiling of
	// spend reached (engine/coordmodel.go).
	// recurring_cause, registry_proposal and reevaluation: a recurring cause opened or ended, a proposal of
	// a change of the registration, the current stops scanned after a new fact (engine/recurring.go, registry.go,
	// reevaluate.go), for who manages the coordinator (a proposal, also for who edits products).
	// wait_deadline: a demand of the person will be ended at the deadline of its wait (waitdeadline.go).
	// praxis_failure: the automatic re-entries of a stage ran out (decision 100), for who administers.
	// pr_merged and pr_abandoned: the PR/MR of a demand of the person ended in the provider (decision 111).
	events, _ := s.Store.EventsOf([]string{"pr_open", "pr_merged", "pr_abandoned", core.Closed, "owner_gone", "coordinated", core.NoticeCoordinatorLate, "coordinator_model_down", "coordinator_model_ceiling",
		"recurring_cause", "registry_proposal", "reevaluation", "wait_deadline", core.NoticePraxisFailure}, since, 300)
	for _, e := range events {
		item := newsItem{ID: "e" + strconv.FormatInt(e.ID, 10), At: e.CreatedAt, Kind: e.Kind, DemandID: e.DemandID}
		switch e.Kind {
		case "recurring_cause", "reevaluation":
			if !who(r).Can(core.PermCoordinator) {
				continue
			}
			item.Tone, item.What, item.Detail = "human", map[string]string{"recurring_cause": "Causa recorrente", "reevaluation": "Reavaliação por fato novo"}[e.Kind], e.Message
		case "registry_proposal":
			if e.DemandID != "" || !(who(r).Can(core.PermCoordinator) || who(r).Can(core.PermProducts)) {
				continue
			}
			item.Tone, item.What, item.Detail = "human", "Proposta de ajuste do cadastro", e.Message
		case "wait_deadline":
			d, ok := about(e.DemandID)
			if !ok {
				continue
			}
			item.Tone, item.What, item.Detail = "fail", "Prazo de espera chegando ao fim", label(d)+": "+e.Message
		case core.NoticePraxisFailure:
			// Of any product: whoever administers is not the owner of the demand.
			d, ok := demands[e.DemandID]
			if !ok || !who(r).Can(core.PermSettings) {
				continue
			}
			item.Tone, item.What, item.Detail = "fail", core.NoticeNames[core.NoticePraxisFailure], label(d)+": "+e.Message
		case core.NoticeCoordinatorLate:
			if !who(r).Can(core.PermCoordinator) {
				continue
			}
			item.Tone, item.What, item.Detail = "fail", core.NoticeNames[core.NoticeCoordinatorLate], e.Message
		case "coordinator_model_down", "coordinator_model_ceiling":
			if !who(r).Can(core.PermCoordinator) {
				continue
			}
			item.Tone, item.What, item.Detail = "human", map[string]string{"coordinator_model_down": "Modelo do coordenador indisponível", "coordinator_model_ceiling": "Teto de gasto do modelo atingido"}[e.Kind], e.Message
		case "owner_gone":
			if !who(r).Can(core.PermProducts) {
				continue
			}
			item.Tone, item.What, item.Detail = "fail", "Produto sem responsável", e.Message
			if !strings.Contains(e.Message, "ficou sem responsável") {
				item.Tone, item.What = "human", "Responsável trocado"
			}
		default:
			d, ok := about(e.DemandID)
			if !ok {
				continue
			}
			item.Tone, item.What, item.Detail = "ok", "PR aberto", label(d)
			switch e.Kind {
			case core.Closed:
				item.What = "Concluída sem PR"
			case "pr_merged":
				item.What = "PR concluído no provedor"
			case "pr_abandoned":
				item.Tone, item.What = "human", "PR abandonado no provedor, sem merge"
			case "coordinated":
				item.Tone, item.What = "auto", "O coordenador resolveu uma parada com autorização"
			}
		}
		out = append(out, item)
	}
	questions, _ := s.Store.QuestionsSince(since)
	for _, q := range questions {
		d, ok := about(q.DemandID)
		if !ok {
			continue
		}
		switch {
		case q.Status == core.QuestionAnswered && q.AnsweredVia == core.ViaAuthorization:
		case q.Status == core.QuestionAnswered && q.Reached(me) && q.AnsweredByID != me:
			out = append(out, newsItem{ID: "q" + q.ID, At: q.AnsweredAt, Kind: "question_answered", Tone: "human", What: q.AnsweredBy + " respondeu no seu lugar", Detail: label(d), DemandID: d.ID})
		case q.Status == core.QuestionExpired:
			out = append(out, newsItem{ID: "q" + q.ID, At: q.ClosedAt, Kind: "question_expired", Tone: "ok", What: "Parada resolvida sem precisar de ninguém", Detail: label(d), DemandID: d.ID})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At })
	if len(out) > newsMax {
		out = out[:newsMax]
	}
	for i := range out {
		out[i].New = out[i].At > read.At
	}
	return out, read.At
}

// newsState is what the menu needs on every refresh: whether some news is not read.
func (s *Server) newsState(r *http.Request) map[string]any {
	items, _ := s.newsItems(r)
	unread := 0
	for _, it := range items {
		if it.New {
			unread++
		}
	}
	return map[string]any{"unread": unread > 0, "new": unread}
}

// news: GET /me/news, the news of the person, newest first.
func (s *Server) news(w http.ResponseWriter, r *http.Request) {
	items, _ := s.newsItems(r)
	unread := 0
	for _, it := range items {
		if it.New {
			unread++
		}
	}
	respond(w, 200, map[string]any{"items": items, "new": unread})
}

// readNews: PUT /me/news/read marks every news read until now.
func (s *Server) readNews(w http.ResponseWriter, r *http.Request) {
	me := ownerOf(r)
	if me == "" {
		respond(w, 200, map[string]bool{"ok": true})
		return
	}
	if err := s.Store.Put(newsKind, me, newsRead{At: core.Now()}); err != nil {
		problem(w, 500, err)
		return
	}
	respond(w, 200, map[string]bool{"ok": true})
}
