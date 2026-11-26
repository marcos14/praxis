package api

import (
	"net/http"
	"sort"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/monitor"
)

// reserve is the memory left out of the estimate of how many more VMs fit: the host and the
// controller need it, and a server without file cache crawls.
const reserve = 2 << 30

type resourceDemand struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Product    string     `json:"product"`
	Stage      core.Stage `json:"stage"`
	Containers int        `json:"containers"`
	CPUPercent float64    `json:"cpu_percent"`
	Memory     uint64     `json:"memory"`
	Disk       uint64     `json:"disk"`
}
type resourceImage struct {
	Image      string  `json:"image"`
	Containers int     `json:"containers"`
	CPUPercent float64 `json:"cpu_percent"`
	Memory     uint64  `json:"memory"`
	Largest    uint64  `json:"largest"` // memory of the container that uses the most
	Disk       uint64  `json:"disk"`
	// Fits estimates how many more containers like the largest one the free memory holds.
	Fits int `json:"fits"`
}
type resourceContainer struct {
	monitor.Container
	Demand string `json:"demand,omitempty"` // title
}

// resources shows what the server and each running container use now, per demand and per
// image. Read-only, like the other live views.
func (s *Server) resources(w http.ResponseWriter, r *http.Request) {
	if s.Monitor == nil {
		respond(w, 200, map[string]any{"note": "Medição de recursos desativada neste controlador.", "containers": []any{}, "demands": []any{}, "images": []any{}, "history": []any{}})
		return
	}
	snap := s.Monitor.Snapshot(r.Context())
	demands := map[string]*resourceDemand{}
	images := map[string]*resourceImage{}
	containers := []resourceContainer{}
	vms := 0
	for _, c := range snap.Containers {
		rc := resourceContainer{Container: c}
		if c.Kind == "demand" {
			d := demands[c.DemandID]
			if d == nil {
				d = &resourceDemand{ID: c.DemandID}
				var full core.Demand
				if s.Store.Get("demand", c.DemandID, &full) == nil {
					d.Title, d.Product, d.Stage = full.Title, full.Product.Name, full.Stage
				}
				demands[c.DemandID] = d
			}
			d.Containers++
			d.CPUPercent += c.CPUPercent
			d.Memory += c.Memory
			d.Disk += c.Disk
			rc.Demand = d.Title
			name := c.Runs
			if name == "" {
				name = c.Image
			}
			img := images[name]
			if img == nil {
				img = &resourceImage{Image: name}
				images[name] = img
			}
			img.Containers++
			img.CPUPercent += c.CPUPercent
			img.Memory += c.Memory
			img.Disk += c.Disk
			img.Largest = max(img.Largest, c.Memory)
			if c.Disk > 0 || c.Image != c.Runs {
				vms++
			}
		}
		containers = append(containers, rc)
	}
	byDemand := []resourceDemand{}
	for _, d := range demands {
		byDemand = append(byDemand, *d)
	}
	sort.Slice(byDemand, func(i, j int) bool { return byDemand[i].Memory > byDemand[j].Memory })
	byImage := []resourceImage{}
	for _, img := range images {
		if img.Largest > 0 && snap.Host.MemAvailable > reserve {
			img.Fits = int((snap.Host.MemAvailable - reserve) / img.Largest)
		}
		byImage = append(byImage, *img)
	}
	sort.Slice(byImage, func(i, j int) bool { return byImage[i].Memory > byImage[j].Memory })
	active, _ := s.Engine.Live()
	concurrent, maxVMs, held := s.Engine.Limits()
	// Demands that wait for resources of the server, with the reason the guard gave.
	waiting := []map[string]string{}
	for id, reason := range held {
		var d core.Demand
		s.Store.Get("demand", id, &d)
		waiting = append(waiting, map[string]string{"id": id, "title": d.Title, "reason": reason})
	}
	sort.Slice(waiting, func(i, j int) bool { return waiting[i]["id"] < waiting[j]["id"] })
	respond(w, 200, map[string]any{
		"at": snap.At, "note": snap.Note, "host": snap.Host, "history": snap.History,
		"limits":     map[string]int{"max_concurrent": concurrent, "max_vms": maxVMs, "active": len(active), "vms": vms},
		"waiting":    waiting,
		"demands":    byDemand,
		"images":     byImage,
		"containers": containers,
	})
}
