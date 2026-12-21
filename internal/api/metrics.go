package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
)

// Flow metrics (decision 88): GET /api/v1/metrics/flow?from=AAAA-MM-DD&to=AAAA-MM-DD&product=ID.
// The days are of the zone of the installation, both included; without them, the last 7 days.
// The answer has only counts, hours and the names of the classes: no title, identifier or text
// of an error, so whoever reads the board reads it. The one exception are the texts of the errors
// without a class of decision 100 (masked, cut), which only who administers receives.

// flowDays is the longest period one answer measures.
const flowDays = 366

type flowView struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Product string `json:"product"`
	Zone    string `json:"zone"`
	engine.FlowReport
}

// flowPeriod reads the days of the period as the instants [from, to).
func flowPeriod(from, to string, now time.Time) (time.Time, time.Time, error) {
	zone := core.Zone()
	day := func(s string, fallback time.Time) (time.Time, error) {
		if s == "" {
			return fallback, nil
		}
		t, err := time.ParseInLocation("2006-01-02", s, zone)
		if err != nil {
			return time.Time{}, errors.New("data inválida: use AAAA-MM-DD")
		}
		return t, nil
	}
	local := now.In(zone)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	last, err := day(to, today)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	first, err := day(from, last.AddDate(0, 0, -6))
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	end := last.AddDate(0, 0, 1)
	if first.After(last) {
		return time.Time{}, time.Time{}, errors.New("o início do período vem depois do fim")
	}
	if first.AddDate(0, 0, flowDays).Before(end) {
		return time.Time{}, time.Time{}, errors.New("período longo demais: até 366 dias")
	}
	return first, end, nil
}

func (s *Server) flowMetrics(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to, err := flowPeriod(q.Get("from"), q.Get("to"), time.Now())
	if err != nil {
		problem(w, 400, err)
		return
	}
	in, err := engine.ReadFlow(s.Store)
	if err != nil {
		problem(w, 500, err)
		return
	}
	in.From, in.To, in.Product = from, to, q.Get("product")
	report := engine.Flow(in)
	if !who(r).Can(core.PermSettings) {
		report.Recovery.Texts = []engine.FlowText{}
	}
	// The disk of the environments of the demands now, against its ceiling (decision 101).
	if envs, err := s.envReport(); err == nil {
		report.Environments.DiskGB = float64(envs.UsedBytes) / (1 << 30)
		report.Environments.MaxGB = float64(envs.MaxBytes) / (1 << 30)
		report.Environments.Live = len(envs.Items)
	}
	respond(w, 200, flowView{From: from.Format("2006-01-02"), To: to.AddDate(0, 0, -1).Format("2006-01-02"), Product: in.Product, Zone: core.Zone().String(), FlowReport: report})
}
