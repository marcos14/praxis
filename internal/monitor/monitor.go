// Package monitor measures what the server and each container are using now: processor,
// memory and disk of the host, and the consumption of every running container, tagged with
// the demand it serves. It only reads; nothing here starts, stops or limits anything.
package monitor

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/marcos14/praxis/internal/runner"
)

// Host is the machine that runs the containers. Memory comes from /proc/meminfo, which a
// container sees as the host's; the disk is the filesystem of the data folder.
type Host struct {
	Cores        int     `json:"cores"`
	CPUPercent   float64 `json:"cpu_percent"` // 0-100 of all cores, over the last sampling interval
	Load1        float64 `json:"load1"`
	Load5        float64 `json:"load5"`
	Load15       float64 `json:"load15"`
	MemTotal     uint64  `json:"mem_total"`
	MemAvailable uint64  `json:"mem_available"`
	SwapTotal    uint64  `json:"swap_total"`
	SwapFree     uint64  `json:"swap_free"`
	DiskTotal    uint64  `json:"disk_total"`
	DiskFree     uint64  `json:"disk_free"`
}

// Container is one running container of the Docker host, of this installation or not.
type Container struct {
	Name       string  `json:"name"`
	Image      string  `json:"image"`
	Kind       string  `json:"kind"` // demand, controller or other
	DemandID   string  `json:"demand_id,omitempty"`
	Use        string  `json:"use,omitempty"`  // stage or gate
	What       string  `json:"what,omitempty"` // stage, or name of the check
	Runs       string  `json:"runs,omitempty"` // runner image or VM image of the product
	CPUPercent float64 `json:"cpu_percent"`    // 100 = one core
	Memory     uint64  `json:"memory"`
	Disk       uint64  `json:"disk"` // write layer of a VM (its disposable disk)
	PIDs       int     `json:"pids"`
	Since      string  `json:"since"` // creation, RFC 3339
}

// Sample is one point of the host history.
type Sample struct {
	At         string  `json:"at"`
	CPUPercent float64 `json:"cpu_percent"`
	MemPercent float64 `json:"mem_percent"`
}

// Snapshot is everything the resources view shows.
type Snapshot struct {
	At         string      `json:"at"`
	Host       Host        `json:"host"`
	Containers []Container `json:"containers"`
	History    []Sample    `json:"history"`
	// Note says why a part is missing (no Docker, no /proc), in the user's language.
	Note string `json:"note,omitempty"`
}

const (
	interval = 15 * time.Second
	keep     = 240 // one hour of history
	fresh    = 5 * time.Second
)

// Monitor keeps the history and a short cache of the container measurement, which costs a
// couple of seconds of the Docker CLI.
type Monitor struct {
	Root     string // data folder: its filesystem is the disk shown, and vms/ holds the VM disks
	Instance string // value of the instance label of this installation's containers
	Proc     string // /proc, replaceable in tests
	// Docker runs the Docker CLI and returns its output; replaceable in tests.
	Docker func(ctx context.Context, args ...string) ([]byte, error)
	// Uses tells the demand and the job of the VMs kept between jobs, by container name: their
	// labels cannot, as such a VM is created before it has a demand. nil: none.
	Uses func() map[string][2]string

	mu         sync.Mutex
	history    []Sample
	idle, all  uint64
	cpu        float64
	containers []Container
	note       string
	measured   time.Time
	measuring  chan struct{}
}

func (m *Monitor) proc() string {
	if m.Proc != "" {
		return m.Proc
	}
	return "/proc"
}
func (m *Monitor) docker(ctx context.Context, args ...string) ([]byte, error) {
	if m.Docker != nil {
		return m.Docker(ctx, args...)
	}
	return exec.CommandContext(ctx, "docker", args...).Output()
}

// Run samples the host until the context ends.
func (m *Monitor) Run(ctx context.Context) {
	m.sample()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.sample()
		}
	}
}

// sample reads the processor counters and adds a point to the history.
func (m *Monitor) sample() {
	idle, all, ok := cpuTimes(m.proc())
	h := Host{}
	memory(m.proc(), &h)
	m.mu.Lock()
	defer m.mu.Unlock()
	// The first reading has nothing to compare with: it is not a point of the history.
	first := m.all == 0
	if ok && m.all > 0 && all > m.all {
		m.cpu = 100 * (1 - float64(idle-m.idle)/float64(all-m.all))
		if m.cpu < 0 {
			m.cpu = 0
		}
	}
	if ok {
		m.idle, m.all = idle, all
	}
	if h.MemTotal == 0 || first {
		return
	}
	m.history = append(m.history, Sample{At: time.Now().UTC().Format(time.RFC3339), CPUPercent: round(m.cpu), MemPercent: round(100 * float64(h.MemTotal-h.MemAvailable) / float64(h.MemTotal))})
	if len(m.history) > keep {
		m.history = m.history[len(m.history)-keep:]
	}
}

// Snapshot returns the current measurement. Concurrent calls share one container measurement.
func (m *Monitor) Snapshot(ctx context.Context) Snapshot {
	m.mu.Lock()
	if m.all == 0 {
		m.mu.Unlock()
		m.sample()
		m.mu.Lock()
	}
	for m.measuring != nil {
		wait := m.measuring
		m.mu.Unlock()
		select {
		case <-wait:
		case <-ctx.Done():
		}
		m.mu.Lock()
		if ctx.Err() != nil {
			break
		}
	}
	if time.Since(m.measured) > fresh && ctx.Err() == nil {
		done := make(chan struct{})
		m.measuring = done
		m.mu.Unlock()
		containers, note := m.measure(ctx)
		m.mu.Lock()
		m.containers, m.note, m.measured, m.measuring = containers, note, time.Now(), nil
		close(done)
	}
	s := Snapshot{At: time.Now().UTC().Format(time.RFC3339), Containers: append([]Container{}, m.containers...), History: append([]Sample{}, m.history...), Note: m.note}
	s.Host.CPUPercent = round(m.cpu)
	m.mu.Unlock()
	s.Host.Cores = runtime.NumCPU()
	memory(m.proc(), &s.Host)
	load(m.proc(), &s.Host)
	s.Host.DiskTotal, s.Host.DiskFree = disk(m.Root)
	if s.Host.MemTotal == 0 && s.Note == "" {
		s.Note = "Memória e processador do servidor indisponíveis neste sistema."
	}
	return s
}

// measure lists the running containers and reads their consumption.
func (m *Monitor) measure(ctx context.Context) ([]Container, string) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	format := strings.Join([]string{"{{.Names}}", "{{.Image}}", "{{.CreatedAt}}", `{{.Label "` + runner.LabelInstance + `"}}`, `{{.Label "` + runner.LabelDemand + `"}}`, `{{.Label "` + runner.LabelUse + `"}}`, `{{.Label "` + runner.LabelImage + `"}}`, `{{.Label "com.docker.compose.service"}}`, `{{.Label "` + runner.LabelWhat + `"}}`}, "\t")
	out, err := m.docker(ctx, "ps", "--no-trunc", "--format", format)
	if err != nil {
		return nil, "Consumo dos containers indisponível: o Docker não respondeu."
	}
	list := []Container{}
	index := map[string]int{}
	uses := map[string][2]string{}
	if m.Uses != nil {
		uses = m.Uses()
	}
	for _, line := range strings.Split(string(out), "\n") {
		// Empty labels leave empty fields, also at the end of the line.
		f := append(strings.SplitN(strings.TrimRight(line, "\r"), "\t", 9), make([]string, 9)...)
		if f[0] == "" {
			continue
		}
		c := Container{Name: f[0], Image: f[1], Kind: "other", Since: created(f[2])}
		if f[3] == m.Instance && m.Instance != "" {
			c.Kind, c.DemandID, c.Use, c.Runs, c.What = "demand", f[4], f[5], f[6], f[8]
			c.Disk = folder(filepath.Join(m.Root, "vms", c.Name, "storage"))
			if use, ok := uses[c.Name]; ok {
				c.DemandID, c.What = use[0], use[1]
			}
		} else if f[7] == "controller" && strings.HasPrefix(f[0], "praxis") {
			c.Kind = "controller"
		}
		index[c.Name] = len(list)
		list = append(list, c)
	}
	if len(list) == 0 {
		return list, ""
	}
	args := []string{"stats", "--no-stream", "--format", "{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.PIDs}}"}
	for _, c := range list {
		args = append(args, c.Name)
	}
	note := ""
	if out, err = m.docker(ctx, args...); err != nil {
		// A container that ended between the two calls fails the whole command.
		note = "Consumo dos containers indisponível nesta leitura."
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		f := strings.Split(line, "\t")
		i, ok := index[f[0]]
		if !ok || len(f) < 4 {
			continue
		}
		list[i].CPUPercent, _ = strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(f[1]), "%"), 64)
		used, _, _ := strings.Cut(f[2], "/")
		list[i].Memory = size(used)
		list[i].PIDs, _ = strconv.Atoi(strings.TrimSpace(f[3]))
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Memory > list[j].Memory })
	return list, note
}

// created converts the creation time printed by docker ps to RFC 3339.
func created(v string) string {
	if t, err := time.Parse("2006-01-02 15:04:05 -0700 MST", strings.TrimSpace(v)); err == nil {
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}

// size reads a quantity printed by docker stats, such as "6.08GiB" or "512kB".
func size(v string) uint64 {
	v = strings.TrimSpace(v)
	units := []struct {
		suffix string
		factor float64
	}{{"KiB", 1 << 10}, {"MiB", 1 << 20}, {"GiB", 1 << 30}, {"TiB", 1 << 40}, {"kB", 1e3}, {"MB", 1e6}, {"GB", 1e9}, {"TB", 1e12}, {"B", 1}}
	for _, u := range units {
		if strings.HasSuffix(v, u.suffix) {
			n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, u.suffix)), 64)
			if err != nil || n < 0 {
				return 0
			}
			return uint64(n * u.factor)
		}
	}
	return 0
}

// folder sums the files directly in a folder (the disk of a VM is a handful of files).
func folder(dir string) uint64 {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var total uint64
	for _, e := range entries {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			total += allocated(info)
		}
	}
	return total
}

func round(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

// cpuTimes returns the idle and total jiffies of all processors.
func cpuTimes(proc string) (idle, all uint64, ok bool) {
	f, err := os.Open(filepath.Join(proc, "stat"))
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	if !s.Scan() {
		return 0, 0, false
	}
	fields := strings.Fields(s.Text())
	if len(fields) < 6 || fields[0] != "cpu" {
		return 0, 0, false
	}
	for i, v := range fields[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		// guest and guest_nice (9th and 10th) are already counted in user and nice.
		if i < 8 {
			all += n
		}
		if i == 3 || i == 4 { // idle and iowait
			idle += n
		}
	}
	return idle, all, all > 0
}

func memory(proc string, h *Host) {
	f, err := os.Open(filepath.Join(proc, "meminfo"))
	if err != nil {
		return
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		key, rest, _ := strings.Cut(s.Text(), ":")
		n, _ := strconv.ParseUint(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "kB")), 10, 64)
		n *= 1024
		switch key {
		case "MemTotal":
			h.MemTotal = n
		case "MemAvailable":
			h.MemAvailable = n
		case "SwapTotal":
			h.SwapTotal = n
		case "SwapFree":
			h.SwapFree = n
		}
	}
	if h.MemAvailable > h.MemTotal {
		h.MemAvailable = h.MemTotal
	}
}

func load(proc string, h *Host) {
	b, err := os.ReadFile(filepath.Join(proc, "loadavg"))
	if err != nil {
		return
	}
	f := strings.Fields(string(b))
	if len(f) >= 3 {
		h.Load1, _ = strconv.ParseFloat(f[0], 64)
		h.Load5, _ = strconv.ParseFloat(f[1], 64)
		h.Load15, _ = strconv.ParseFloat(f[2], 64)
	}
}
