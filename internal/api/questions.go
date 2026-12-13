package api

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/store"
)

// Questions, owners, bells and availability (decision 41, phase 1.5; docs/COORDENADOR.md 8.9, without
// the devices and the push, which are the next part). The engine keeps the questions and their ladder
// (engine/questions.go); these routes show them to each person, take the answer, and keep who answers
// for what: the owner of a demand, the bell of a product, the availability of a person.

// ownerOf is the user of the request, the responsible person for what it creates; empty for an
// access key.
func ownerOf(r *http.Request) string {
	if a := who(r); a.Kind == "user" {
		return a.ID
	}
	return ""
}

// viewer is the person of the request as the questions see it.
func viewer(r *http.Request) engine.Viewer {
	return engine.Viewer{UserID: ownerOf(r), Permissions: who(r).Permissions}
}

// questionProblem answers an error of the questions.
func questionProblem(w http.ResponseWriter, err error) {
	var answered engine.AnsweredError
	switch {
	case errors.Is(err, engine.ErrNoQuestion), errors.Is(err, sql.ErrNoRows):
		problem(w, 404, err)
	case errors.Is(err, engine.ErrForbidden):
		problem(w, 403, errors.New("sem permissão para esta ação"))
	case errors.Is(err, engine.ErrNotInLadder):
		problem(w, 403, err)
	case errors.Is(err, engine.ErrOnlySafeHere), errors.Is(err, engine.ErrUnknownAction):
		problem(w, 400, err)
	case errors.As(err, &answered):
		problem(w, 409, err)
	default:
		problem(w, 409, err)
	}
}

// questions: GET /questions, the open questions; with mine=1, only the ones in the turn of the person.
func (s *Server) questions(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.OpenQuestions()
	if err != nil {
		problem(w, 500, err)
		return
	}
	v, now, mine := viewer(r), time.Now(), r.URL.Query().Get("mine") == "1"
	out := []engine.QuestionView{}
	for _, q := range list {
		view := s.Engine.QuestionView(q, v, now)
		if mine && !view.Mine {
			continue
		}
		out = append(out, view)
	}
	respond(w, 200, out)
}

// question: GET /questions/{id}.
func (s *Server) question(w http.ResponseWriter, r *http.Request) {
	var q core.QuestionDoc
	if err := s.Store.Get(core.QuestionKind, r.PathValue("id"), &q); err != nil {
		problem(w, 404, engine.ErrNoQuestion)
		return
	}
	respond(w, 200, s.Engine.QuestionView(q, viewer(r), time.Now()))
}

// demandQuestion: GET /demands/{id}/question, the latest question of the demand (null without one),
// for the rail "Quem responde" of its page.
func (s *Server) demandQuestion(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Questions(r.PathValue("id"))
	if err != nil {
		problem(w, 500, err)
		return
	}
	if len(list) == 0 {
		respond(w, 200, map[string]any{"question": nil})
		return
	}
	respond(w, 200, map[string]any{"question": s.Engine.QuestionView(list[len(list)-1], viewer(r), time.Now())})
}

// answerQuestion: POST /questions/{id}/answer, an action of the catalog that answers the question,
// by the way given (screen, notification or chat): the first answer is the one that counts.
func (s *Server) answerQuestion(w http.ResponseWriter, r *http.Request) {
	var in struct {
		engine.Action
		Via string `json:"via"`
	}
	if !decode(w, r, &in) {
		return
	}
	a := actor(r)
	switch in.Via {
	case "", core.ViaScreen:
	case core.ViaNotification, core.ViaChat:
		a.Via = in.Via
	default:
		problem(w, 400, errors.New("via: use screen, notification ou chat"))
		return
	}
	if in.Kind == "" && strings.TrimSpace(in.Text) != "" {
		// An answer in words to the question of the coordinator (ask_person): it does not decide the
		// stop, it goes back to the analysis (engine.AnswerPerson).
		q, err := s.Engine.AnswerPerson(r.PathValue("id"), in.Text, a)
		if err != nil {
			questionProblem(w, err)
			return
		}
		respond(w, 200, s.Engine.QuestionView(q, viewer(r), time.Now()))
		return
	}
	d, err := s.Engine.AnswerQuestion(r.Context(), r.PathValue("id"), in.Action, a)
	if err != nil {
		questionProblem(w, err)
		return
	}
	respond(w, 200, d)
}

// people: GET /people, the enabled users who may answer for a product or a demand, with what each
// one may be (owner, co-responsible), for the dialog of the product and the owner of a demand.
func (s *Server) people(w http.ResponseWriter, r *http.Request) {
	people, err := s.Store.People()
	if err != nil {
		problem(w, 500, err)
		return
	}
	out := []map[string]any{}
	for _, p := range people {
		out = append(out, map[string]any{"id": p.ID, "name": p.Name, "can_own": core.Subset(core.OwnerPerms, p.Permissions), "can_coresponsible": p.Can(core.PermCoresponsible)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	set := s.loadSettings()
	ladder := map[string]core.LadderTimes{}
	for _, g := range []string{core.LadderShort, core.LadderMedium, core.LadderLong} {
		ladder[g] = core.LadderTimesOf(g, nil, set.Ladder)
	}
	respond(w, 200, map[string]any{"people": out, "ladder_default": ladder})
}

// checkOwners refuses an owner or backup who is not an enabled user with the permissions of the
// decisions (core.OwnerPerms), with the name in the message.
func (s *Server) checkOwners(p core.Product) error {
	if p.Owner == "" && p.OwnerBackup == "" {
		return nil
	}
	people, err := s.Store.People()
	if err != nil {
		return err
	}
	for _, c := range []struct{ id, what string }{{p.Owner, "responsável"}, {p.OwnerBackup, "substituto"}} {
		if c.id == "" {
			continue
		}
		person, ok := people[c.id]
		if !ok {
			return fmt.Errorf("quem responde: o %s escolhido não é um usuário ativo", c.what)
		}
		if !core.Subset(core.OwnerPerms, person.Permissions) {
			return fmt.Errorf("quem responde: %s não pode ser %s, porque o papel dele não tem as permissões Conduzir demandas e Decidir demandas", person.Name, c.what)
		}
	}
	return nil
}

// demandOwner: PUT /demands/{id}/owner, the responsible person for the demand (empty: the owner of
// the product answers for it).
func (s *Server) demandOwner(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Owner string `json:"owner"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Owner = strings.TrimSpace(in.Owner)
	if in.Owner != "" {
		people, err := s.Store.People()
		if err != nil {
			problem(w, 500, err)
			return
		}
		if _, ok := people[in.Owner]; !ok {
			problem(w, 400, errors.New("responsável: escolha um usuário ativo"))
			return
		}
	}
	d, err := s.Engine.SetDemandOwner(r.PathValue("id"), in.Owner, who(r).Name)
	if errors.Is(err, sql.ErrNoRows) {
		problem(w, 404, errNoDemand)
		return
	}
	if err != nil {
		problem(w, 409, err)
		return
	}
	respond(w, 200, d)
}

// availability: GET and PUT /me/availability, when the person may be called. mute_for silences one
// product for 1 h ("1h"), until the end of the day ("today") or until tomorrow at 8:00 ("tomorrow"),
// in the zone of the installation; "off" unmutes it.
func (s *Server) availability(w http.ResponseWriter, r *http.Request) {
	id := ownerOf(r)
	if id == "" {
		problem(w, 400, errors.New("disponibilidade é de um usuário: entre com e-mail e senha"))
		return
	}
	now := time.Now()
	a := s.Store.Availability(id)
	if r.Method == http.MethodPut {
		var in struct {
			AwayUntil *string           `json:"away_until"`
			Hours     *core.Hours       `json:"hours"`
			NoHours   bool              `json:"no_hours"`
			Mute      map[string]string `json:"mute"`
			MuteFor   *struct {
				Product string `json:"product_id"`
				For     string `json:"for"`
			} `json:"mute_for"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.AwayUntil != nil {
			a.AwayUntil = *in.AwayUntil
		}
		if in.Hours != nil {
			a.Hours = in.Hours
		}
		if in.NoHours {
			a.Hours = nil
		}
		if in.Mute != nil {
			a.Mute = in.Mute
		}
		if m := in.MuteFor; m != nil {
			var p core.Product
			if s.Store.Get("product", m.Product, &p) != nil {
				problem(w, 404, errors.New("produto não encontrado"))
				return
			}
			until, err := muteUntil(m.For, now)
			if err != nil {
				problem(w, 400, err)
				return
			}
			if a.Mute == nil {
				a.Mute = map[string]string{}
			}
			delete(a.Mute, m.Product)
			if !until.IsZero() {
				a.Mute[m.Product] = until.UTC().Format(time.RFC3339)
			}
		}
		a.UserID = id
		if err := core.ValidateAvailability(&a, now); err != nil {
			problem(w, 400, err)
			return
		}
		if err := s.Store.Put(core.AvailabilityKind, id, a); err != nil {
			problem(w, 500, err)
			return
		}
	} else {
		core.ValidateAvailability(&a, now)
	}
	respond(w, 200, availabilityView(s, a, now))
}

// availabilityView is the availability with its words: the status of the menu and the products muted
// with their names and until when.
func availabilityView(s *Server, a core.Availability, now time.Time) map[string]any {
	muted := []map[string]string{}
	for id, until := range a.Mute {
		var p core.Product
		s.Store.Get("product", id, &p)
		t, _ := time.Parse(time.RFC3339, until)
		muted = append(muted, map[string]string{"product_id": id, "name": p.Name, "until": until, "text": "Silenciado até " + core.ShortMoment(t)})
	}
	sort.Slice(muted, func(i, j int) bool { return muted[i]["name"] < muted[j]["name"] })
	away := ""
	if t, err := time.Parse(time.RFC3339, a.AwayUntil); err == nil {
		away = "Ausente até " + core.ShortMoment(t)
	}
	return map[string]any{"away_until": a.AwayUntil, "away_text": away, "hours": a.Hours, "mute": a.Mute, "muted": muted, "status": a.Status(now), "timezone": core.Zone().String()}
}

// muteUntil is until when a product is muted: 1 h, the end of the day or tomorrow at 8:00 in the zone
// of the installation; zero to unmute.
func muteUntil(what string, now time.Time) (time.Time, error) {
	local := core.InZone(now)
	switch what {
	case "1h":
		return now.Add(time.Hour), nil
	case "today":
		return time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, local.Location()), nil
	case "tomorrow":
		return time.Date(local.Year(), local.Month(), local.Day()+1, 8, 0, 0, 0, local.Location()), nil
	case "off":
		return time.Time{}, nil
	}
	return time.Time{}, errors.New("silenciar: use 1h, today, tomorrow ou off")
}

// subscription: GET and PUT /products/{id}/subscription, the bell of the person in a product:
// "" (none), follow, or coresponsible (with products.coresponsible).
func (s *Server) subscription(w http.ResponseWriter, r *http.Request) {
	id := ownerOf(r)
	if id == "" {
		problem(w, 400, errors.New("acompanhar um produto é de um usuário: entre com e-mail e senha"))
		return
	}
	var p core.Product
	if err := s.Store.Get("product", r.PathValue("id"), &p); err != nil {
		problem(w, 404, errors.New("produto não encontrado"))
		return
	}
	key := core.SubscriptionID(id, p.ID)
	var sub core.Subscription
	s.Store.Get(core.SubscriptionKind, key, &sub)
	if r.Method == http.MethodPut {
		var in struct {
			Level string `json:"level"`
		}
		if !decode(w, r, &in) {
			return
		}
		switch in.Level {
		case "":
			if err := s.Store.Delete(core.SubscriptionKind, key); err != nil {
				problem(w, 500, err)
				return
			}
			sub = core.Subscription{}
		case core.SubFollow, core.SubCoresponsible:
			if in.Level == core.SubCoresponsible && !who(r).Can(core.PermCoresponsible) {
				problem(w, 403, errors.New("ser corresponsável pede a permissão Corresponsável de produto"))
				return
			}
			if sub.CreatedAt == "" {
				sub.CreatedAt = core.Now()
			}
			sub.UserID, sub.ProductID, sub.Level = id, p.ID, in.Level
			if err := s.Store.Put(core.SubscriptionKind, key, sub); err != nil {
				problem(w, 500, err)
				return
			}
		default:
			problem(w, 400, errors.New("nível: use follow, coresponsible ou vazio"))
			return
		}
	}
	respond(w, 200, map[string]string{"product_id": p.ID, "level": sub.Level})
}

// mySubscriptions: GET /me/subscriptions, the bells of the person, and what the person is in each
// product (owner, backup), for the bell of the list of products.
func (s *Server) mySubscriptions(w http.ResponseWriter, r *http.Request) {
	out := map[string]string{}
	if id := ownerOf(r); id != "" {
		subs, err := s.Store.Subscriptions("", id)
		if err != nil {
			problem(w, 500, err)
			return
		}
		for _, sub := range subs {
			out[sub.ProductID] = sub.Level
		}
	}
	respond(w, 200, out)
}

// productOwners are the names of who answers for each product, for the list of products: the owner,
// the backup, and the owner that left (owner_gone).
func (s *Server) productOwners(w http.ResponseWriter, r *http.Request) {
	ps, err := store.List[core.Product](s.Store, "product")
	if err != nil {
		problem(w, 500, err)
		return
	}
	out := map[string]map[string]any{}
	for _, p := range ps {
		if p.Owner == "" && p.OwnerGone == nil {
			continue
		}
		v := map[string]any{"owner": p.Owner, "owner_name": s.Store.UserName(p.Owner), "owner_backup": p.OwnerBackup, "owner_backup_name": s.Store.UserName(p.OwnerBackup)}
		if p.OwnerGone != nil {
			v["owner_gone"] = "Ficou sem responsável: " + p.OwnerGone.Name + " foi desativado."
		}
		out[p.ID] = v
	}
	respond(w, 200, out)
}

func (s *Server) loadSettings() core.Settings { return engine.LoadSettings(s.Store, s.Defaults) }

// forgetUser takes a user disabled or removed out of every list of the questions (store.ForgetUser)
// and records, for the administrators, each product it left without an owner or with the backup in
// its place.
func (s *Server) forgetUser(id, name string) {
	products, err := s.Store.ForgetUser(id, name)
	if err != nil {
		slog.Warn("usuário não retirado das listas de perguntas", "usuário", id, "erro", err)
	}
	// Nothing more goes to the devices of the person (docs/COORDENADOR.md 8.10).
	if n, err := notify.RemoveDevices(s.Store, s.secrets(), id); err != nil {
		slog.Warn("aparelhos do usuário não removidos", "usuário", id, "erro", err)
	} else if n > 0 {
		s.Store.Event("", "devices_removed", fmt.Sprintf("%s foi desativado ou removido: %d aparelho(s) dele deixaram de receber avisos", name, n))
	}
	for _, p := range products {
		if p.Owner == "" {
			s.Store.Event("", "owner_gone", fmt.Sprintf("%s ficou sem responsável: %s foi desativado ou removido. Até alguém escolher outro, as paradas dele voltam para Sua vez de quem tem a permissão.", p.Name, name))
			continue
		}
		s.Store.Event("", "owner_gone", fmt.Sprintf("%s foi desativado ou removido: %s, o substituto, passa a responder por %s.", name, s.Store.UserName(p.Owner), p.Name))
	}
}

// responseDays is the window of the tab "Tempo de resposta".
const responseDays = 30

// responseRow is one line of the tab "Tempo de resposta": how many questions were answered and the
// median and the longest time to the answer.
type responseRow struct {
	Name     string `json:"name"`
	Answered int    `json:"answered"`
	Median   string `json:"median"`
	Longest  string `json:"longest"`
	Seconds  int64  `json:"median_seconds"`
}

// responseTimes is the time to the answer of the questions of the latest responseDays, by rung (who
// had the question when it was answered), by person and by product, from what each question keeps;
// and how many ended without an answer.
func (s *Server) responseTimes() map[string]any {
	since := time.Now().AddDate(0, 0, -responseDays).UTC().Format(time.RFC3339Nano)
	list, _ := s.Store.QuestionsSince(since)
	byStep, byPerson, byProduct := map[string][]int64{}, map[string][]int64{}, map[string][]int64{}
	open, expired := 0, 0
	products := map[string]string{}
	for _, q := range list {
		switch q.Status {
		case core.QuestionOpen:
			open++
			continue
		case core.QuestionExpired:
			expired++
			continue
		case core.QuestionAnswered:
		default:
			continue
		}
		step := "Responsável"
		if i := q.AnsweredStep - 1; i >= 0 && i < len(q.Ladder) {
			step = stepNames[q.Ladder[i].Role]
		}
		byStep[step] = append(byStep[step], q.AnswerSeconds)
		byPerson[q.AnsweredBy] = append(byPerson[q.AnsweredBy], q.AnswerSeconds)
		if _, ok := products[q.ProductID]; !ok {
			var p core.Product
			s.Store.Get("product", q.ProductID, &p)
			products[q.ProductID] = p.Name
		}
		byProduct[products[q.ProductID]] = append(byProduct[products[q.ProductID]], q.AnswerSeconds)
	}
	return map[string]any{"days": responseDays, "open": open, "expired": expired, "by_step": responseRows(byStep, stepOrder), "by_person": responseRows(byPerson, nil), "by_product": responseRows(byProduct, nil)}
}

// stepNames name the rung a question was at when it was answered.
var stepNames = map[string]string{core.RungCardOwner: "Responsável pela demanda", core.RungOwner: "Responsável pelo produto", core.RungBackup: "Substituto", core.RungCoresponsible: "Corresponsáveis", core.RungWebhook: "Depois do aviso no chat da equipe", core.RungAdmins: "Administradores"}
var stepOrder = []string{"Responsável pela demanda", "Responsável pelo produto", "Substituto", "Corresponsáveis", "Depois do aviso no chat da equipe", "Administradores"}

func responseRows(groups map[string][]int64, order []string) []responseRow {
	out := []responseRow{}
	for name, list := range groups {
		sort.Slice(list, func(i, j int) bool { return list[i] < list[j] })
		median := list[len(list)/2]
		if len(list)%2 == 0 {
			median = (list[len(list)/2-1] + list[len(list)/2]) / 2
		}
		if name == "" {
			name = "Sem nome"
		}
		out = append(out, responseRow{Name: name, Answered: len(list), Median: core.Elapsed(time.Duration(median) * time.Second), Longest: core.Elapsed(time.Duration(list[len(list)-1]) * time.Second), Seconds: median})
	}
	rank := func(n string) int {
		for i, o := range order {
			if o == n {
				return i
			}
		}
		return len(order)
	}
	sort.Slice(out, func(i, j int) bool {
		if ri, rj := rank(out[i].Name), rank(out[j].Name); ri != rj {
			return ri < rj
		}
		if out[i].Answered != out[j].Answered {
			return out[i].Answered > out[j].Answered
		}
		return out[i].Name < out[j].Name
	})
	return out
}
