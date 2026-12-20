package core

import (
	"fmt"
	"time"
)

// The session of each role of a demand and its bench (decisions 89 and 90). A demand has three
// roles: dev (the analysis and the development, in one conversation), qa (the testing) and review
// (the review). Each role keeps one conversation of its harness for the life of the demand, on the
// same account, and a stage of the role resumes it instead of starting another; past a ceiling, or
// when the account cannot go on, the role starts a new conversation with handoff notes. In a
// container the role also keeps its workspace (what git ignores: installed dependencies, build
// output) and a cache folder between its entries. The session of a role is never mounted in the
// machine of another one.

// The roles.
const (
	RoleDev    = "dev"
	RoleQA     = "qa"
	RoleReview = "review"
)

// Roles are the roles in the order the screens show them.
var Roles = []string{RoleDev, RoleQA, RoleReview}

// RoleNames are the roles in the words of the panel.
var RoleNames = map[string]string{RoleDev: "Desenvolvimento", RoleQA: "Testes", RoleReview: "Homologação"}

// RoleOf is the role of a stage; empty for a stage without one (publication, triage, coordination,
// chat).
func RoleOf(s Stage) string {
	switch s {
	case Analysis, Development:
		return RoleDev
	case Testing:
		return RoleQA
	case Review:
		return RoleReview
	}
	return ""
}

// Why a role starts a new conversation (RunSession.Reason).
const (
	SessionFirst          = "first"           // the first entry of the role in the demand
	SessionAccount        = "account"         // the account of the role cannot go on: another one took it
	SessionHarness        = "harness"         // the stage runs on another harness (a person or the route chose it)
	SessionCeilingEntries = "ceiling_entries" // the conversation reached the ceiling of entries
	SessionCeilingSize    = "ceiling_size"    // the conversation reached the ceiling of size
	SessionLost           = "lost"            // the conversation could not be resumed
	SessionRemoved        = "removed"         // the bench was removed (demand ended and reopened, idle, by a person)
	SessionOff            = "off"             // the sessions per role are turned off in the settings
)

// SessionReasons are the reasons in the words of the panel.
var SessionReasons = map[string]string{
	SessionFirst:          "primeira entrada do papel",
	SessionAccount:        "conta trocada",
	SessionHarness:        "harness trocado",
	SessionCeilingEntries: "teto de entradas da conversa",
	SessionCeilingSize:    "teto de tamanho da conversa",
	SessionLost:           "conversa anterior não pôde ser retomada",
	SessionRemoved:        "bancada recomeçada",
	SessionOff:            "sessões por papel desligadas",
}

// How the workspace of a run came (RunSession.Bench) and why (BenchReason).
const (
	BenchWarm = "warm"
	BenchCold = "cold"

	BenchRestored    = "restored"    // container: the workspace of the role's last entry
	BenchVMKept      = "vm_kept"     // VM: the VM of the demand already held its workspace
	BenchVMNew       = "vm_new"      // VM: a VM that never held the workspace of the demand
	BenchVMRestored  = "vm_restored" // VM: a new VM that received the bench of the demand (decision 91)
	BenchFirst       = "first"       // the first entry of the role, or after the bench was removed
	BenchInterrupted = "interrupted" // the entry before was interrupted: its workspace was not kept
	BenchTrimmed     = "trimmed"     // the bench passed its ceiling of disk, or the disk its reserve
	BenchDiscarded   = "discarded"   // the workspace of the entry before could not be kept
)

// BenchReasons are the reasons in the words of the panel.
var BenchReasons = map[string]string{
	BenchRestored:    "workspace da entrada anterior do papel",
	BenchVMKept:      "a VM da demanda já tinha o workspace",
	BenchVMNew:       "VM nova para a demanda",
	BenchVMRestored:  "VM nova com a bancada da demanda restaurada",
	BenchFirst:       "primeira entrada do papel",
	BenchInterrupted: "a entrada anterior foi interrompida",
	BenchTrimmed:     "bancada acima do teto de disco",
	BenchDiscarded:   "o workspace anterior não pôde ser guardado",
}

// Bench is what a demand keeps between the entries of its roles (decision 89): the session of
// each role, by role. The folders live under benches/<demand> in the data of the controller and
// are never served. RemovedAt: the bench was removed (the demand ended, stayed idle, or a person
// asked to start the sessions again); the next entry of every role is a new session.
type Bench struct {
	Roles     map[string]*RoleSession `json:"roles,omitempty"`
	Bytes     int64                   `json:"bytes,omitempty"`
	TrimmedAt string                  `json:"trimmed_at,omitempty"`
	RemovedAt string                  `json:"removed_at,omitempty"`
	// RemovedWhy says why it was removed, in the words of the panel.
	RemovedWhy string `json:"removed_why,omitempty"`
	// VMLost says why the bench of the Windows VM of the demand (decision 91) holds nothing
	// (BenchTrimmed, BenchDiscarded), until a VM is followed by it again.
	VMLost string `json:"vm_lost,omitempty"`
}

// RoleSession is the conversation of one role of a demand. AgentID and Harness: the account that
// keeps it. Number counts the conversations of the role in the demand; Entries, the entries in this
// one. Bytes is the size of the conversation on disk after the last entry. LastRunID, LastStage,
// LastSHA and LastAt are the last entry whose conversation was kept (the prompt of return tells
// what changed since it); LastSHA is the commit the role examined (or delivered, in development).
// Reason is why this conversation started (SessionReasons). Sections are the hashes of the parts of the whole prompt the role already received. BenchLost
// says why the workspace of the role was not kept, when it was not.
type RoleSession struct {
	AgentID   string            `json:"agent_id"`
	Harness   string            `json:"harness"`
	Number    int               `json:"number"`
	Entries   int               `json:"entries"`
	Bytes     int64             `json:"bytes,omitempty"`
	HarnessID string            `json:"harness_id,omitempty"`
	LastRunID string            `json:"last_run_id,omitempty"`
	LastStage Stage             `json:"last_stage,omitempty"`
	LastSHA   string            `json:"last_sha,omitempty"`
	LastAt    string            `json:"last_at,omitempty"`
	Reason    string            `json:"reason,omitempty"`
	Sections  map[string]string `json:"sections,omitempty"`
	BenchLost string            `json:"bench_lost,omitempty"`
	StartedAt string            `json:"started_at,omitempty"`
	UpdatedAt string            `json:"updated_at,omitempty"`
}

// RoleAccountWait is a demand that waits for the account of the role of its stage (decision 89):
// busy in another demand, or in a usage limit that ends within the wait. Until is the end of the
// wait: the account by then, or another one.
type RoleAccountWait struct {
	Role    string `json:"role"`
	AgentID string `json:"agent_id"`
	Name    string `json:"name"`
	Why     string `json:"why"` // busy or cooldown
	Since   string `json:"since"`
	Until   string `json:"until"`
}

// RoleAccountWaitText is the wait of a demand for the account of its role.
func RoleAccountWaitText(w RoleAccountWait, now time.Time) string {
	until, _ := time.Parse(time.RFC3339Nano, w.Until)
	why := "ocupada noutra demanda"
	if w.Why == "cooldown" {
		why = "sem cota por pouco tempo"
	}
	return fmt.Sprintf("Aguardando a conta do papel (%s, %s) até %s", w.Name, why, ClockText(until, now))
}

// RunSession says how a run used the session of its role (decision 89): resumed or new, and why;
// the number of the conversation and of the entry in it; its size after the run; the short id of
// the conversation in the harness and the context of the first call of the run (Claude Code), to
// check that a resumption really carried the conversation; and how the workspace came. Nil in the
// runs before the field and in the runs without a role.
type RunSession struct {
	Role          string `json:"role"`
	Mode          string `json:"mode"` // resumed or new
	Reason        string `json:"reason,omitempty"`
	Number        int    `json:"number"`
	Entry         int    `json:"entry"`
	Bytes         int64  `json:"bytes,omitempty"`
	HarnessID     string `json:"harness_id,omitempty"`
	ContextTokens int64  `json:"context_tokens,omitempty"`
	Compactions   int    `json:"compactions,omitempty"`
	Bench         string `json:"bench,omitempty"`
	BenchReason   string `json:"bench_reason,omitempty"`
	// BenchFiles and BenchBytes are the seed a new VM received from the bench of the demand;
	// BenchSkipped, the files of the bench left out of it (a name or a path Windows refuses, a
	// link); BenchSeedMS, the time of its extraction in the VM (decision 91).
	BenchFiles   int   `json:"bench_files,omitempty"`
	BenchBytes   int64 `json:"bench_bytes,omitempty"`
	BenchSkipped int   `json:"bench_skipped,omitempty"`
	BenchSeedMS  int64 `json:"bench_seed_ms,omitempty"`
}

const (
	SessionResumed = "resumed"
	SessionNew     = "new"
)

// SessionPlan decides whether the entry of a role resumes its conversation or starts another, and
// why: rs is the session of the role (nil: none yet), removed says the bench was removed since, a
// the account that takes the stage, entries and size the ceilings, and kept whether the folder of
// the conversation still has it.
func SessionPlan(rs *RoleSession, removed bool, a Agent, entries int, size int64, kept bool) (resume bool, reason string) {
	switch {
	case rs == nil && removed:
		return false, SessionRemoved
	case rs == nil:
		return false, SessionFirst
	case rs.Harness != a.Harness:
		return false, SessionHarness
	case rs.AgentID != a.ID:
		return false, SessionAccount
	case rs.Entries >= entries:
		return false, SessionCeilingEntries
	case rs.Bytes >= size:
		return false, SessionCeilingSize
	case !kept:
		return false, SessionLost
	}
	return true, ""
}

// Defaults of the sessions per role and of the bench (Settings).
const (
	DefaultSessionMaxEntries      = 8
	DefaultSessionMaxMB           = 64
	DefaultRoleAccountWaitMinutes = 15
	DefaultBenchMaxGB             = 20
	DefaultBenchIdleDays          = 7
)

// RoleSessionsOn: the sessions per role and the bench are on (the default).
func (s Settings) RoleSessionsOn() bool { return s.RoleSessions != "off" }

// SessionEntries is the ceiling of entries of a conversation in force.
func (s Settings) SessionEntries() int {
	if s.SessionMaxEntries < 1 {
		return DefaultSessionMaxEntries
	}
	return s.SessionMaxEntries
}

// SessionBytes is the ceiling of size of a conversation in force.
func (s Settings) SessionBytes() int64 {
	mb := s.SessionMaxMB
	if mb < 1 {
		mb = DefaultSessionMaxMB
	}
	return int64(mb) << 20
}

// RoleAccountWait is how long a demand waits for the account of its role in force.
func (s Settings) RoleAccountWait() time.Duration {
	if s.RoleAccountWaitMinutes < 1 {
		return DefaultRoleAccountWaitMinutes * time.Minute
	}
	return time.Duration(s.RoleAccountWaitMinutes) * time.Minute
}

// BenchBytes is the ceiling of disk of the bench of one demand in force.
func (s Settings) BenchBytes() int64 {
	gb := s.BenchMaxGB
	if gb < 1 {
		gb = DefaultBenchMaxGB
	}
	return int64(gb) << 30
}

// BenchIdle is after how long without an entry the bench of a demand is removed.
func (s Settings) BenchIdle() time.Duration {
	days := s.BenchIdleDays
	if days < 1 {
		days = DefaultBenchIdleDays
	}
	return time.Duration(days) * 24 * time.Hour
}

func (s Settings) validBench() error {
	switch {
	case s.RoleSessions != "" && s.RoleSessions != "on" && s.RoleSessions != "off":
		return fmt.Errorf("sessões por papel: use on ou off")
	case s.SessionMaxEntries < 0 || s.SessionMaxEntries > 100:
		return fmt.Errorf("teto de entradas da conversa: informe de 1 a 100")
	case s.SessionMaxMB < 0 || s.SessionMaxMB > 4096:
		return fmt.Errorf("teto de tamanho da conversa: informe de 1 a 4096 MB")
	case s.RoleAccountWaitMinutes < 0 || s.RoleAccountWaitMinutes > 240:
		return fmt.Errorf("espera pela conta do papel: informe de 1 a 240 minutos")
	case s.BenchMaxGB < 0 || s.BenchMaxGB > 1000:
		return fmt.Errorf("teto de disco da bancada: informe de 1 a 1000 GB")
	case s.BenchIdleDays < 0 || s.BenchIdleDays > 90:
		return fmt.Errorf("bancada ociosa: informe de 1 a 90 dias")
	}
	return nil
}
