package core

import (
	"errors"
	"fmt"
	"net/netip"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// The environment of data of a demand (decision 101, phase 5 of the pivot, part 5a). A product may
// register how a service of data of its own is created for each demand (a server of database, a
// store): an image, the port, what is mounted from a reference folder of the product (copied for the
// demand, or shared read-only) and the variables that tell the stages where it is. The controller
// creates it from the reference when a stage of the demand needs it, keeps it between stages and
// cycles, stops it when the demand leaves the queue and removes it some time after the end: nothing
// one demand does in its data locks, dirties or brings down the data of another. The controller
// knows nothing of the service: it copies folders, runs a container on an internal network of the
// demand, with a fixed address, and asks the command of the product whether it is ready.

// Modes of a mount of the environment of a demand.
const (
	EnvCopy   = "copy"   // copied from the reference for each demand, writable
	EnvShared = "shared" // mounted read-only from the reference itself, never copied
)

// EnvMount is one path of the reference of the product mounted in the service of the demand: From,
// relative to the reference folder (a folder or a file); To, absolute in the service.
type EnvMount struct {
	From string `json:"from"`
	To   string `json:"to"`
	Mode string `json:"mode"`
}

// DemandEnvSpec is how the environment of a demand of the product is created (Product.DemandEnvironment).
// Command, when given, is the whole command of the service and replaces the entrypoint of the image;
// empty: the image runs as it was built. ReadyCommand runs inside the service (sh -c) until it ends
// well, for up to ReadySeconds. ServiceEnv are the names of the variables of the service, whose values
// are one secret of the vault (ServiceEnvID), never returned. Variables are the variables the stages
// receive, whose values may use {host} (the address of the service) and {porta} (its port).
// StopSeconds is how long a stop waits for the service to end by itself after the stop signal before
// killing it (decision 102). Init runs a small init as the first process of the container, which passes
// the stop signal on: nil is on exactly when Command replaces the entrypoint of the image (an image's
// own entrypoint may need to be the first process itself). RestoreBeforeChecks restores the data of the
// demand from the reference before each round of the official checks, so their result is always the
// one of the reference with the commit.
type DemandEnvSpec struct {
	Enabled      bool              `json:"enabled"`
	Image        string            `json:"image"`
	Command      []string          `json:"command,omitempty"`
	Port         int               `json:"port"`
	Mounts       []EnvMount        `json:"mounts"`
	ReadyCommand string            `json:"ready_command,omitempty"`
	ReadySeconds int               `json:"ready_seconds,omitempty"`
	ServiceEnv   []string          `json:"service_env,omitempty"`
	ServiceEnvID string            `json:"service_env_id,omitempty"`
	Variables    map[string]string `json:"variables,omitempty"`
	MemoryMB     int               `json:"memory_mb,omitempty"`
	CPUs         int               `json:"cpus,omitempty"`
	StopSeconds  int               `json:"stop_seconds,omitempty"`
	Init         *bool             `json:"init,omitempty"`
	// RestoreBeforeChecks: see above; off by default.
	RestoreBeforeChecks bool `json:"restore_before_checks,omitempty"`
}

// InitOn says whether the service runs under the init of Docker (see DemandEnvSpec).
func (s DemandEnvSpec) InitOn() bool {
	if s.Init != nil {
		return *s.Init
	}
	return len(s.Command) > 0
}

// Limits and defaults of the registration.
const (
	DefaultEnvReadySeconds = 60
	MaxEnvReadySeconds     = 900
	DefaultEnvMemoryMB     = 2048
	DefaultEnvCPUs         = 2
	MaxEnvMounts           = 16
	MaxEnvVariables        = 32
	MaxEnvCommand          = 32
	DefaultEnvStopSeconds  = 20
	MaxEnvStopSeconds      = 300
)

var envImage = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,199}$`)
var envPathPart = regexp.MustCompile(`^[A-Za-z0-9._-][A-Za-z0-9._ -]{0,119}$`)
var envPlaceholder = regexp.MustCompile(`\{[^{}]*\}`)

// DemandEnvOn says whether the demands of p have an environment of their own: the product adheres
// and runs in containers.
func (p Product) DemandEnvOn() bool {
	return p.DemandEnvironment != nil && p.DemandEnvironment.Enabled && !p.Windows()
}

// validDemandEnv checks and normalizes the registration of the environment of a demand.
func validDemandEnv(p *Product) error {
	s := p.DemandEnvironment
	if s == nil {
		return nil
	}
	if s.Enabled && p.Windows() {
		return errors.New("ambiente por demanda: nesta versão só existe em produto Linux (container)")
	}
	s.Image = strings.TrimSpace(s.Image)
	if !envImage.MatchString(s.Image) {
		return errors.New("ambiente por demanda: informe a imagem do serviço (nome de imagem Docker, sem espaços)")
	}
	if len(s.Command) > MaxEnvCommand {
		return fmt.Errorf("ambiente por demanda: o comando aceita até %d partes", MaxEnvCommand)
	}
	for _, c := range s.Command {
		if c == "" || len(c) > MaxSetupCommand || strings.ContainsAny(c, "\x00") {
			return errors.New("ambiente por demanda: parte do comando vazia ou inválida")
		}
	}
	if len(s.Command) == 0 {
		s.Command = nil
	}
	if s.Port < 1 || s.Port > 65535 {
		return errors.New("ambiente por demanda: informe a porta do serviço (1 a 65535)")
	}
	if len(s.Mounts) == 0 || len(s.Mounts) > MaxEnvMounts {
		return fmt.Errorf("ambiente por demanda: informe de 1 a %d montagens da referência", MaxEnvMounts)
	}
	copies, targets := 0, map[string]bool{}
	for i := range s.Mounts {
		m := &s.Mounts[i]
		m.From, m.To, m.Mode = strings.TrimSpace(m.From), strings.TrimSpace(m.To), strings.TrimSpace(m.Mode)
		if m.Mode == "" {
			m.Mode = EnvCopy
		}
		if m.Mode != EnvCopy && m.Mode != EnvShared {
			return fmt.Errorf("ambiente por demanda: o modo da montagem %s é copy ou shared", m.From)
		}
		if err := validEnvFrom(m.From); err != nil {
			return err
		}
		if !strings.HasPrefix(m.To, "/") || path.Clean(m.To) != m.To || m.To == "/" || strings.ContainsAny(m.To, ",:\\\x00\r\n") {
			return fmt.Errorf("ambiente por demanda: o destino da montagem %s deve ser um caminho absoluto do serviço, como /dados", m.From)
		}
		if targets[m.To] {
			return errors.New("ambiente por demanda: destino de montagem repetido: " + m.To)
		}
		targets[m.To] = true
		if m.Mode == EnvCopy {
			copies++
		}
	}
	if copies == 0 {
		return errors.New("ambiente por demanda: ao menos uma montagem deve ser copiada (copy): são os dados da demanda")
	}
	for i := range s.Mounts {
		for j := range s.Mounts {
			if i != j && (strings.HasPrefix(s.Mounts[i].From+"/", s.Mounts[j].From+"/")) {
				return fmt.Errorf("ambiente por demanda: as montagens %s e %s se sobrepõem na referência", s.Mounts[j].From, s.Mounts[i].From)
			}
		}
	}
	if s.ReadyCommand = strings.TrimSpace(s.ReadyCommand); len(s.ReadyCommand) > MaxSetupCommand {
		return fmt.Errorf("ambiente por demanda: o comando de prontidão aceita até %d caracteres", MaxSetupCommand)
	}
	if s.ReadySeconds == 0 {
		s.ReadySeconds = DefaultEnvReadySeconds
	}
	if s.ReadySeconds < 5 || s.ReadySeconds > MaxEnvReadySeconds {
		return fmt.Errorf("ambiente por demanda: o tempo de prontidão deve estar entre 5 e %d segundos", MaxEnvReadySeconds)
	}
	if len(s.ServiceEnv) > MaxTestEnvVars {
		return fmt.Errorf("ambiente por demanda: cadastre no máximo %d variáveis do serviço", MaxTestEnvVars)
	}
	if len(s.Variables) > MaxEnvVariables {
		return fmt.Errorf("ambiente por demanda: cadastre no máximo %d variáveis para as etapas", MaxEnvVariables)
	}
	for name, value := range s.Variables {
		if err := ValidateTestEnv(name, value); err != nil {
			return errors.New("ambiente por demanda: " + err.Error())
		}
		for _, ph := range envPlaceholder.FindAllString(value, -1) {
			if ph != "{host}" && ph != "{porta}" {
				return fmt.Errorf("ambiente por demanda: a variável %s usa %s; só {host} e {porta} existem", name, ph)
			}
		}
	}
	if len(s.Variables) == 0 {
		s.Variables = nil
	}
	if s.MemoryMB == 0 {
		s.MemoryMB = DefaultEnvMemoryMB
	}
	if s.MemoryMB < 128 || s.MemoryMB > 65536 {
		return errors.New("ambiente por demanda: a memória do serviço deve estar entre 128 e 65536 MB")
	}
	if s.CPUs == 0 {
		s.CPUs = DefaultEnvCPUs
	}
	if s.CPUs < 1 || s.CPUs > 32 {
		return errors.New("ambiente por demanda: os processadores do serviço devem estar entre 1 e 32")
	}
	if s.StopSeconds == 0 {
		s.StopSeconds = DefaultEnvStopSeconds
	}
	if s.StopSeconds < 1 || s.StopSeconds > MaxEnvStopSeconds {
		return fmt.Errorf("ambiente por demanda: o prazo de parada do serviço deve estar entre 1 e %d segundos", MaxEnvStopSeconds)
	}
	return nil
}

// validEnvFrom accepts a path inside the reference: relative, clean, without "..", links of the
// reference are refused when it is copied.
func validEnvFrom(from string) error {
	if from == "" || strings.HasPrefix(from, "/") || strings.Contains(from, "\\") || path.Clean(from) != from || from == "." {
		return fmt.Errorf("ambiente por demanda: a origem %q da montagem deve ser um caminho relativo dentro da referência", from)
	}
	for _, part := range strings.Split(from, "/") {
		if part == ".." || part == "." || !envPathPart.MatchString(part) {
			return fmt.Errorf("ambiente por demanda: a origem %q da montagem usa um nome inválido (letras, números, ponto, hífen, sublinhado e espaço)", from)
		}
	}
	return nil
}

// EnvVariables are the variables a stage receives for the environment of its demand: the ones of the
// product, with {host} and {porta} replaced, and the ones of the platform.
func EnvVariables(s DemandEnvSpec, host string) map[string]string {
	port := fmt.Sprint(s.Port)
	out := map[string]string{"PRAXIS_AMBIENTE": "1", "PRAXIS_AMBIENTE_HOST": host, "PRAXIS_AMBIENTE_PORTA": port}
	for name, value := range s.Variables {
		out[name] = strings.NewReplacer("{host}", host, "{porta}", port).Replace(value)
	}
	return out
}

// DefaultEnvSubnets is the range the internal networks of the environments are cut from, one /28 each.
const DefaultEnvSubnets = "10.231.0.0/16"

// EnvAddresses are the subnet of the network of one environment, the range Docker gives to the other
// containers in it (the second half) and the fixed address of the service.
type EnvAddresses struct {
	Subnet, Range, IP string
}

// EnvSubnet is the first /28 of pool that no network uses (used: the subnets of every network of the
// Docker host and the ones the records hold).
func EnvSubnet(pool string, used []string) (EnvAddresses, error) {
	base, err := netip.ParsePrefix(strings.TrimSpace(pool))
	if err != nil || !base.Addr().Is4() || base.Bits() > 28 {
		return EnvAddresses{}, fmt.Errorf("faixa das redes dos ambientes inválida: %q (informe um bloco IPv4 como %s)", pool, DefaultEnvSubnets)
	}
	base = base.Masked()
	taken := []netip.Prefix{}
	for _, u := range used {
		if p, err := netip.ParsePrefix(strings.TrimSpace(u)); err == nil {
			taken = append(taken, p.Masked())
		}
	}
	slots := 1 << (28 - base.Bits())
	start := base.Addr().As4()
	first := uint32(start[0])<<24 | uint32(start[1])<<16 | uint32(start[2])<<8 | uint32(start[3])
	for i := 0; i < slots; i++ {
		n := first + uint32(i*16)
		addr := netip.AddrFrom4([4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})
		candidate := netip.PrefixFrom(addr, 28)
		free := true
		for _, t := range taken {
			if t.Overlaps(candidate) {
				free = false
				break
			}
		}
		if !free {
			continue
		}
		ip := netip.AddrFrom4([4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n + 2)})
		half := netip.AddrFrom4([4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n + 8)})
		return EnvAddresses{Subnet: candidate.String(), Range: netip.PrefixFrom(half, 29).String(), IP: ip.String()}, nil
	}
	return EnvAddresses{}, errors.New("a faixa das redes dos ambientes por demanda está toda em uso")
}

// EnvAddressesOf are the addresses of a subnet given before (the record of an environment).
func EnvAddressesOf(subnet string) (EnvAddresses, error) {
	p, err := netip.ParsePrefix(subnet)
	if err != nil || p.Bits() != 28 {
		return EnvAddresses{}, errors.New("sub-rede do ambiente inválida")
	}
	a := p.Masked().Addr().As4()
	return EnvAddresses{Subnet: p.Masked().String(), Range: netip.PrefixFrom(netip.AddrFrom4([4]byte{a[0], a[1], a[2], a[3] + 8}), 29).String(), IP: netip.AddrFrom4([4]byte{a[0], a[1], a[2], a[3] + 2}).String()}, nil
}

// States of the environment of a demand.
const (
	EnvRunning = "running" // the service is up
	EnvStopped = "stopped" // the service is stopped; its data stay
	EnvRemoved = "removed" // service, network and data removed; recreated from the reference if needed
)

// DemandEnvKind is the kind of the record of the environment of a demand in the store, by demand.
const DemandEnvKind = "demand_env"

// DemandEnv is the record of the environment of a demand. Revision is the one of the reference it was
// copied from; Bytes, what the copy takes on disk; Generation counts the copies (1: created; more:
// recreated). UsedAt is the last time a stage used it.
type DemandEnv struct {
	DemandID   string `json:"demand_id"`
	ProductID  string `json:"product_id"`
	Name       string `json:"name"`
	Subnet     string `json:"subnet"`
	IP         string `json:"ip"`
	Port       int    `json:"port"`
	Revision   string `json:"revision"`
	Bytes      int64  `json:"bytes"`
	State      string `json:"state"`
	Generation int    `json:"generation"`
	CreatedAt  string `json:"created_at"`
	UsedAt     string `json:"used_at"`
	StoppedAt  string `json:"stopped_at,omitempty"`
	RemovedAt  string `json:"removed_at,omitempty"`
	RemovedWhy string `json:"removed_why,omitempty"`
	CreateMS   int64  `json:"create_ms,omitempty"`
	// Decision 102. Reference is the revision of the reference of the product when the environment
	// was last used, when it is not the one the data were copied from (Revision): a new reference the
	// environment does not use yet, until it is restored. LadderFor is the stage and the cycle the
	// controller last repaired the environment in (one repair per stage and cycle). LastStop is how the
	// last stop of the service ended. Ops are the last operations on the environment, for the
	// measurement (at most MaxEnvOps). ResetAt and ResetBy are the last time the data went back to the
	// reference after the demand had used them (a restore, by EnvByRepair, EnvByPerson or EnvByChecks,
	// or a recreation, EnvByRecreated): the prompt of the next stages says so.
	Reference string   `json:"reference,omitempty"`
	LadderFor string   `json:"ladder_for,omitempty"`
	LastStop  *EnvStop `json:"last_stop,omitempty"`
	Ops       []EnvOp  `json:"ops,omitempty"`
	ResetAt   string   `json:"reset_at,omitempty"`
	ResetBy   string   `json:"reset_by,omitempty"`
}

// EnvStop is how a stop of the service ended: Forced when it did not end by itself in the time after
// the stop signal and was killed (exit 137); OOM when it had been killed for lack of memory; Exit, its
// exit code.
type EnvStop struct {
	Forced  bool   `json:"forced,omitempty"`
	OOM     bool   `json:"oom,omitempty"`
	Exit    int    `json:"exit"`
	Seconds int    `json:"seconds"`
	MS      int64  `json:"ms"`
	At      string `json:"at"`
}

// Operations on the environment of a demand (EnvOp.Kind) and who made them (EnvOp.By).
const (
	EnvOpStop    = "stop"
	EnvOpRestart = "restart"
	EnvOpRestore = "restore"

	EnvByRepair = "repair" // the ladder of repair of the controller, before the agent
	EnvByChecks = "checks" // the restore before the official checks (option of the product)
	EnvByPerson = "person" // a person, in the panel
	EnvByQueue  = "queue"  // the demand left the queue

	EnvByRecreated = "recreated" // created again from the reference after a removal (ResetBy only)
)

// MaxEnvOps bounds the operations a record keeps.
const MaxEnvOps = 100

// EnvOp is one operation on the environment of a demand: OK when the service was ready after it (a
// stop is always OK when it stopped); Forced when its stop was forced; Revision, the revision of the
// reference a restore copied.
type EnvOp struct {
	Kind     string `json:"kind"`
	By       string `json:"by"`
	At       string `json:"at"`
	MS       int64  `json:"ms"`
	OK       bool   `json:"ok"`
	Forced   bool   `json:"forced,omitempty"`
	Revision string `json:"revision,omitempty"`
	// Stopped says that a restart or a restore stopped the service (it was running); Forced is then
	// whether that stop had to kill it. A stop (EnvOpStop) always stopped it.
	Stopped bool `json:"stopped,omitempty"`
}

// StoppedService says that op stopped the service: a stop, or a restart or a restore of a service that
// was running (a forced one, in records written before Stopped).
func (op EnvOp) StoppedService() bool {
	return op.Kind == EnvOpStop || op.Stopped || op.Forced
}

// AddOp keeps op in the record, dropping the oldest past MaxEnvOps.
func (r *DemandEnv) AddOp(op EnvOp) {
	r.Ops = append(r.Ops, op)
	if len(r.Ops) > MaxEnvOps {
		r.Ops = r.Ops[len(r.Ops)-MaxEnvOps:]
	}
}

// HasData says that the copy of the environment is on disk.
func (r DemandEnv) HasData() bool { return r.State == EnvRunning || r.State == EnvStopped }

// What a stage did with the environment of its demand (RunEnvironment.Action).
const (
	EnvCreated   = "created"   // the first copy of the reference
	EnvRecreated = "recreated" // a new copy, after the one before was removed
	EnvStarted   = "started"   // the service was stopped and started again, with the data it had
	EnvKept      = "kept"      // the service was already up
)

// RunEnvironment is what the stage did with the environment of its demand before the agent: the
// action, the time until the service was ready (with the copy, CopyMS of it, when there was one), the
// bytes copied, the generation and the revision of the reference. BaseMS is the time of the temporary
// environment of a round of the checks on the base (decision 96), when there was one.
type RunEnvironment struct {
	Action     string `json:"action"`
	MS         int64  `json:"ms"`
	CopyMS     int64  `json:"copy_ms,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	Generation int    `json:"generation"`
	Revision   string `json:"revision,omitempty"`
	BaseMS     int64  `json:"base_ms,omitempty"`
	// Repair is the ladder of the controller in this run (decision 102): the restart and the restore it
	// tried, in order; Repaired when the last one left the service ready (or the check passing).
	Repair   []EnvOp `json:"repair,omitempty"`
	Repaired bool    `json:"repaired,omitempty"`
	// ChecksRestores counts the restores before the official checks in this run.
	ChecksRestores int `json:"checks_restores,omitempty"`
}

// Defaults of the settings of the environments of the demands.
const (
	DefaultEnvironmentMaxGB     = 120
	DefaultEnvironmentKeepHours = 72
	DefaultEnvironmentIdleDays  = 3
)

// DemandEnvironmentsOn is the switch of the environments of the demands: empty is on.
func (s Settings) DemandEnvironmentsOn() bool { return s.DemandEnvironments != "off" }

// EnvironmentMax is the ceiling of disk of all the environments of the demands.
func (s Settings) EnvironmentMax() int64 {
	gb := s.EnvironmentMaxGB
	if gb <= 0 {
		gb = DefaultEnvironmentMaxGB
	}
	return int64(gb) << 30
}

// EnvironmentKeep is how long the environment of a demand that ended stays.
func (s Settings) EnvironmentKeep() time.Duration {
	h := s.EnvironmentKeepHours
	if h <= 0 {
		h = DefaultEnvironmentKeepHours
	}
	return time.Duration(h) * time.Hour
}

// EnvironmentIdle is how long the environment of a demand stopped (out of the queue) stays.
func (s Settings) EnvironmentIdle() time.Duration {
	d := s.EnvironmentIdleDays
	if d <= 0 {
		d = DefaultEnvironmentIdleDays
	}
	return time.Duration(d) * 24 * time.Hour
}

func (s Settings) validEnvironments() error {
	if s.DemandEnvironments != "" && s.DemandEnvironments != "on" && s.DemandEnvironments != "off" {
		return errors.New("ambiente por demanda: use on ou off")
	}
	if s.EnvironmentMaxGB < 0 || s.EnvironmentMaxGB > 10000 {
		return errors.New("teto de disco dos ambientes por demanda: informe de 1 a 10000 GB")
	}
	if s.EnvironmentKeepHours < 0 || s.EnvironmentKeepHours > 24*90 {
		return errors.New("ambiente de demanda encerrada: informe de 1 a 2160 horas")
	}
	if s.EnvironmentIdleDays < 0 || s.EnvironmentIdleDays > 90 {
		return errors.New("ambiente de demanda parada: informe de 1 a 90 dias")
	}
	return nil
}

// EnvSection is what the prompt of a stage says about the environment of its demand: that it is the
// demand's alone and what the variables mean; when its data went back to the reference (resetAt, by
// resetBy), that what was written before is gone; and, with restore_before_checks, that nothing written
// reaches the official checks (decision 102; the rest of the section is of part 5c).
func EnvSection(s DemandEnvSpec, resetAt, resetBy string) string {
	names := make([]string, 0, len(s.Variables))
	for name := range s.Variables {
		names = append(names, name)
	}
	sort.Strings(names)
	text := "AMBIENTE DA DEMANDA\nEsta demanda tem um serviço de dados só dela, criado de uma cópia de referência do produto e mantido entre as etapas: o que você grava ou muda nele não afeta outra demanda, e o que outra demanda faz não aparece aqui. PRAXIS_AMBIENTE_HOST e PRAXIS_AMBIENTE_PORTA são o endereço e a porta dele"
	if len(names) > 0 {
		text += "; " + strings.Join(names, ", ") + " já apontam para ele"
	}
	text += "."
	if resetAt != "" {
		when := resetAt
		if t, err := time.Parse(time.RFC3339Nano, resetAt); err == nil {
			when = t.UTC().Format("02/01/2006 15:04") + " (UTC)"
		}
		who := map[string]string{
			EnvByRepair:    "num reparo do controlador (o serviço não ficou pronto ou a conferência do ambiente falhou)",
			EnvByPerson:    "a pedido de uma pessoa (Restaurar, no painel)",
			EnvByChecks:    "na restauração antes das verificações oficiais (opção do produto)",
			EnvByRecreated: "quando o ambiente foi recriado, porque o anterior tinha sido removido",
		}[resetBy]
		if who == "" {
			who = "numa restauração"
		}
		text += fmt.Sprintf(" Os dados deste ambiente voltaram à referência do produto pela última vez em %s, %s: o que tinha sido gravado nele antes disso, inclusive por etapas anteriores desta demanda, não existe mais. Isso não é defeito do sistema; se esta etapa precisar desses dados, refaça-os.", when, who)
	}
	if s.RestoreBeforeChecks {
		text += " Este produto restaura o ambiente da referência antes de cada rodada das verificações oficiais: não conte com dados gravados por etapas anteriores nem pelas suas preparações para que as verificações passem; o que elas precisarem, elas mesmas devem criar."
	}
	return text
}
