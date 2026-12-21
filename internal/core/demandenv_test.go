package core

import (
	"encoding/json"
	"strings"
	"testing"
)

func envProduct(spec *DemandEnvSpec) Product {
	return Product{Name: "Produto", RepoURL: "/tmp/repo", BaseBranch: "main", TargetBranch: "main", Provider: "github", Repository: "org/repo", Platform: "linux", RunnerImage: "praxis-runner:test", MaxConcurrent: 1, MaxIterations: 1, StageTimeoutMinutes: 5, Checks: []Check{{Name: "unit", Kind: "unit", Command: "true", TimeoutSeconds: 60}}, DemandEnvironment: spec}
}

func validEnvSpec() *DemandEnvSpec {
	return &DemandEnvSpec{Enabled: true, Image: "node:22-alpine", Command: []string{"node", "/servico/servidor.mjs"}, Port: 8080, Mounts: []EnvMount{{From: "dados", To: "/dados"}, {From: "servico", To: "/servico", Mode: EnvShared}, {From: "conf/usuarios.txt", To: "/etc/usuarios.txt", Mode: EnvCopy}}, ReadyCommand: "wget -q -O - http://127.0.0.1:8080/pronto", Variables: map[string]string{"DADOS_URL": "http://{host}:{porta}/"}, ServiceEnv: []string{"DADOS_SENHA"}}
}

func TestDemandEnvSpecValidatesAndFillsDefaults(t *testing.T) {
	p := envProduct(validEnvSpec())
	if err := validDemandEnv(&p); err != nil {
		t.Fatal(err)
	}
	s := p.DemandEnvironment
	if s.Mounts[0].Mode != EnvCopy || s.ReadySeconds != DefaultEnvReadySeconds || s.MemoryMB != DefaultEnvMemoryMB || s.CPUs != DefaultEnvCPUs {
		t.Fatalf("%+v", s)
	}
	if !p.DemandEnvOn() {
		t.Fatal("enabled Linux product without its environment")
	}
	p.Platform = "windows"
	if p.DemandEnvOn() || validDemandEnv(&p) == nil {
		t.Fatal("environment of the demand accepted in a Windows product (part 5d)")
	}
	off := envProduct(validEnvSpec())
	off.DemandEnvironment.Enabled = false
	if off.DemandEnvOn() || envProduct(nil).DemandEnvOn() {
		t.Fatal("environment on without adhesion")
	}
}

func TestDemandEnvSpecRefusesWhatCannotWork(t *testing.T) {
	for name, change := range map[string]func(*DemandEnvSpec){
		"no image":           func(s *DemandEnvSpec) { s.Image = "" },
		"image with spaces":  func(s *DemandEnvSpec) { s.Image = "node 22" },
		"no port":            func(s *DemandEnvSpec) { s.Port = 0 },
		"no mounts":          func(s *DemandEnvSpec) { s.Mounts = nil },
		"nothing copied":     func(s *DemandEnvSpec) { s.Mounts = []EnvMount{{From: "servico", To: "/servico", Mode: EnvShared}} },
		"unknown mode":       func(s *DemandEnvSpec) { s.Mounts[0].Mode = "move" },
		"absolute from":      func(s *DemandEnvSpec) { s.Mounts[0].From = "/etc" },
		"from with dots":     func(s *DemandEnvSpec) { s.Mounts[0].From = "../outro" },
		"from not clean":     func(s *DemandEnvSpec) { s.Mounts[0].From = "dados/" },
		"relative to":        func(s *DemandEnvSpec) { s.Mounts[0].To = "dados" },
		"root to":            func(s *DemandEnvSpec) { s.Mounts[0].To = "/" },
		"to with comma":      func(s *DemandEnvSpec) { s.Mounts[0].To = "/dados,readonly" },
		"repeated to":        func(s *DemandEnvSpec) { s.Mounts[1].To = "/dados" },
		"overlapping mounts": func(s *DemandEnvSpec) { s.Mounts[1].From = "dados/sub" },
		"unknown placeholder": func(s *DemandEnvSpec) {
			s.Variables = map[string]string{"DADOS_URL": "http://{servidor}:{porta}"}
		},
		"reserved variable":  func(s *DemandEnvSpec) { s.Variables = map[string]string{"PRAXIS_X": "{host}"} },
		"lowercase variable": func(s *DemandEnvSpec) { s.Variables = map[string]string{"dados": "{host}"} },
		"ready too short":    func(s *DemandEnvSpec) { s.ReadySeconds = 2 },
		"memory too small":   func(s *DemandEnvSpec) { s.MemoryMB = 64 },
		"too many cpus":      func(s *DemandEnvSpec) { s.CPUs = 64 },
	} {
		s := validEnvSpec()
		change(s)
		p := envProduct(s)
		if err := validDemandEnv(&p); err == nil {
			t.Error(name, "accepted")
		} else if !strings.HasPrefix(err.Error(), "ambiente por demanda") {
			t.Error(name, err)
		}
	}
}

func TestEnvVariablesReplaceHostAndPort(t *testing.T) {
	vars := EnvVariables(*validEnvSpec(), "10.231.0.18")
	want := map[string]string{"PRAXIS_AMBIENTE": "1", "PRAXIS_AMBIENTE_HOST": "10.231.0.18", "PRAXIS_AMBIENTE_PORTA": "8080", "DADOS_URL": "http://10.231.0.18:8080/"}
	if JSON(vars) != JSON(want) {
		t.Fatal(vars)
	}
	text := EnvSection(*validEnvSpec(), "", "")
	if !strings.Contains(text, "só dela") || !strings.Contains(text, "PRAXIS_AMBIENTE_HOST") || !strings.Contains(text, "DADOS_URL") {
		t.Fatal(text)
	}
}

// The section says when the data last went back to the reference, and by whom, and, with the option
// of the product, that nothing written reaches the official checks.
func TestEnvSectionSaysWhenTheDataWentBackToTheReference(t *testing.T) {
	spec := *validEnvSpec()
	plain := EnvSection(spec, "", "")
	if strings.Contains(plain, "voltaram à referência") || strings.Contains(plain, "verificações oficiais") || !strings.Contains(plain, "mantido entre as etapas") {
		t.Fatal(plain)
	}
	for by, who := range map[string]string{EnvByRepair: "reparo do controlador", EnvByPerson: "pedido de uma pessoa", EnvByChecks: "antes das verificações oficiais", EnvByRecreated: "recriado"} {
		text := EnvSection(spec, "2026-12-21T14:03:05.123Z", by)
		if !strings.Contains(text, "voltaram à referência do produto pela última vez em 21/12/2026 14:03 (UTC)") || !strings.Contains(text, who) || !strings.Contains(text, "não existe mais") || !strings.Contains(text, "refaça") {
			t.Fatal(by, text)
		}
	}
	spec.RestoreBeforeChecks = true
	text := EnvSection(spec, "", "")
	if !strings.Contains(text, "antes de cada rodada das verificações oficiais") || !strings.Contains(text, "nem pelas suas preparações") || strings.Contains(text, "pela última vez") {
		t.Fatal(text)
	}
	if text = EnvSection(spec, "2026-12-21T14:03:05Z", EnvByChecks); !strings.Contains(text, "pela última vez") || !strings.Contains(text, "antes de cada rodada") {
		t.Fatal(text)
	}
}

func TestEnvSubnetTakesTheFirstFreeSlash28(t *testing.T) {
	a, err := EnvSubnet("", nil)
	if err == nil {
		t.Fatal("empty range accepted", a)
	}
	a, err = EnvSubnet(DefaultEnvSubnets, []string{"172.17.0.0/16", "10.231.0.0/28", "10.231.0.32/27"})
	if err != nil || a != (EnvAddresses{Subnet: "10.231.0.16/28", Range: "10.231.0.24/29", IP: "10.231.0.18"}) {
		t.Fatal(a, err)
	}
	// A network of the host that covers the start of the range.
	a, err = EnvSubnet(DefaultEnvSubnets, []string{"10.231.0.0/24"})
	if err != nil || a.Subnet != "10.231.1.0/28" || a.IP != "10.231.1.2" {
		t.Fatal(a, err)
	}
	if _, err = EnvSubnet("10.231.0.0/28", []string{"10.231.0.0/28"}); err == nil {
		t.Fatal("full range gave a subnet")
	}
	if _, err = EnvSubnet("10.231.0.0/30", nil); err == nil {
		t.Fatal("range smaller than one environment accepted")
	}
	b, err := EnvAddressesOf("10.231.1.0/28")
	if err != nil || b != (EnvAddresses{Subnet: "10.231.1.0/28", Range: "10.231.1.8/29", IP: "10.231.1.2"}) {
		t.Fatal(b, err)
	}
}

func TestEnvironmentSettingsDefaultsAndLimits(t *testing.T) {
	var s Settings
	if !s.DemandEnvironmentsOn() || s.EnvironmentMax() != 120<<30 || s.EnvironmentKeep().Hours() != 72 || s.EnvironmentIdle().Hours() != 72 {
		t.Fatal("defaults")
	}
	// The settings saved before the phase: none of the new fields in the JSON.
	b, _ := json.Marshal(Settings{})
	if strings.Contains(string(b), "environment") {
		t.Fatal(string(b))
	}
	for _, bad := range []Settings{{DemandEnvironments: "sim"}, {EnvironmentMaxGB: -1}, {EnvironmentKeepHours: 24 * 91}, {EnvironmentIdleDays: 91}} {
		if bad.validEnvironments() == nil {
			t.Error("accepted", bad)
		}
	}
	if (Settings{DemandEnvironments: "off"}).DemandEnvironmentsOn() {
		t.Fatal("switch off ignored")
	}
}

func TestProductAndRunWithoutEnvironmentKeepTheirBytes(t *testing.T) {
	b, _ := json.Marshal(envProduct(nil))
	r, _ := json.Marshal(Run{ID: "x"})
	if strings.Contains(string(b), "demand_environment") || strings.Contains(string(r), "environment") {
		t.Fatal(string(b), string(r))
	}
	if GateReuseIneligible(envProduct(validEnvSpec())) == "" {
		t.Fatal("gate reuse eligible with a mutable environment of the demand")
	}
	if RecoveryTries(RecoverEnvConfig) != 0 || RecoveryWatchMinutes(RecoverEnvConfig) != 0 || RecoveryNames[RecoverEnvConfig] == "" {
		t.Fatal("configuration of the environment re-enters by itself")
	}
}

// Decision 102: the time of a stop has a default and a ceiling; the init of Docker is on by itself
// only when the command replaces the entrypoint of the image; the restore before the checks is off.
func TestDemandEnvStopTimeAndInit(t *testing.T) {
	p := envProduct(validEnvSpec())
	if err := validDemandEnv(&p); err != nil {
		t.Fatal(err)
	}
	s := p.DemandEnvironment
	if s.StopSeconds != DefaultEnvStopSeconds || s.RestoreBeforeChecks {
		t.Fatalf("%+v", s)
	}
	if s.InitOn() != (len(s.Command) > 0) {
		t.Fatal("init without the rule of the command")
	}
	own := *s
	own.Command = nil
	if own.InitOn() {
		t.Fatal("init over the entrypoint of the image")
	}
	off := false
	own.Command, own.Init = []string{"node", "x.mjs"}, &off
	if own.InitOn() {
		t.Fatal("init the product turned off")
	}
	for _, bad := range []int{-1, MaxEnvStopSeconds + 1} {
		q := envProduct(validEnvSpec())
		q.DemandEnvironment.StopSeconds = bad
		if validDemandEnv(&q) == nil {
			t.Fatal("stop time accepted:", bad)
		}
	}
	// A record and a run without the new fields keep their bytes.
	if b := JSON(DemandEnv{DemandID: "d", State: EnvRunning}); strings.Contains(b, "ops") || strings.Contains(b, "last_stop") || strings.Contains(b, "reference") || strings.Contains(b, "ladder") {
		t.Fatal(b)
	}
	if b := JSON(RunEnvironment{Action: EnvKept}); strings.Contains(b, "repair") || strings.Contains(b, "checks_restores") {
		t.Fatal(b)
	}
}
