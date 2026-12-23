package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/marcos14/praxis/internal/api"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/engine"
	"github.com/marcos14/praxis/internal/forge"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/llm"
	"github.com/marcos14/praxis/internal/monitor"
	"github.com/marcos14/praxis/internal/notify"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
	"github.com/marcos14/praxis/web"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	// The zone database inside the binary: the container of the controller has none, and the hours
	// written in words use the zone of the settings (core.Zone).
	_ "time/tzdata"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
func main() {
	// "praxis drain" talks to the controller that runs; it never opens the folder of data.
	if len(os.Args) > 1 && os.Args[1] == "drain" {
		if err := drainCommand(os.Args[2:], os.Stdout); err != nil {
			if !errors.Is(err, flag.ErrHelp) {
				fmt.Fprintln(os.Stderr, "praxis drain:", err)
				os.Exit(1)
			}
		}
		return
	}
	if err := run(); err != nil {
		slog.Error("praxis", "erro", err)
		os.Exit(1)
	}
}
func run() error {
	// The model of the coordinator (internal/llm), read once at the start. The key is a secret: it
	// leaves the environment at once, under both names, so no child process inherits it, and it never
	// goes to a log or an error. Without a key everything runs as before.
	model, modelOn, err := llm.FromEnv(os.Getenv)
	for _, k := range llm.KeyEnvNames() {
		os.Unsetenv(k)
	}
	if err != nil {
		return fmt.Errorf("modelo do coordenador: %w", err)
	}
	root, err := filepath.Abs(env("PRAXIS_DATA_DIR", "data"))
	if err != nil {
		return err
	}
	if err = legacy(root, os.Environ()); err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	unlock, err := security.Lock(filepath.Join(root, "controller.lock"))
	if err != nil {
		return fmt.Errorf("outro controlador está usando esta pasta de dados: %w", err)
	}
	defer unlock()
	s, err := store.Open(filepath.Join(root, "praxis.db"))
	if err != nil {
		return err
	}
	defer s.Close()
	v, err := security.NewVault(s, root, os.Getenv("PRAXIS_MASTER_KEY"))
	if err != nil {
		return err
	}
	// The initial key (admin role) creates the first user; once there are keys or users, none
	// is created again, even if every key is revoked later.
	var count int
	if err = s.DB.QueryRow("SELECT (SELECT count(*) FROM tokens)+(SELECT count(*) FROM users)").Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		value := env("PRAXIS_BOOTSTRAP_TOKEN", security.Token())
		if len(value) < 24 {
			return errors.New("PRAXIS_BOOTSTRAP_TOKEN deve ter ao menos 24 caracteres")
		}
		_, err = s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", core.ID(), "Administrador inicial", security.Hash(value), core.AdminRole, core.Now())
		if err != nil {
			return err
		}
		path := filepath.Join(root, "bootstrap-token.txt")
		if err = os.WriteFile(path, []byte(value+"\n"), 0600); err != nil {
			return err
		}
		slog.Info("Acesso inicial criado. Leia a chave local e guarde-a em local seguro.", "arquivo", path)
	}
	instanceFile := filepath.Join(root, "instance")
	b, err := os.ReadFile(instanceFile)
	if errors.Is(err, os.ErrNotExist) {
		b = []byte(core.ID()[:10])
		err = os.WriteFile(instanceFile, b, 0600)
	}
	if err != nil {
		return err
	}
	docker := &runner.Docker{Root: root, HostRoot: os.Getenv("PRAXIS_HOST_DATA_DIR"), Instance: strings.TrimSpace(string(b))}
	// Windows products run in disposable VMs cloned from images in PRAXIS_VM_IMAGES_DIR.
	// PRAXIS_VM_CHANNEL=session runs on the VM desktop and needs an image with the session agent.
	channel := env("PRAXIS_VM_CHANNEL", runner.ChannelSession)
	if channel != runner.ChannelSSH && channel != runner.ChannelSession {
		return fmt.Errorf("PRAXIS_VM_CHANNEL deve ser %s ou %s", runner.ChannelSSH, runner.ChannelSession)
	}
	// The screens of the VMs in progress are watched from the panel, through the API only.
	screens := &runner.ScreenHub{}
	docker.Screens = screens // and the browser of web products in Linux containers
	vm := &runner.WinVM{Root: root, HostRoot: docker.HostRoot, Instance: docker.Instance, ImagesDir: os.Getenv("PRAXIS_VM_IMAGES_DIR"), Image: env("PRAXIS_VM_CONTAINER_IMAGE", "dockurr/windows"), Network: os.Getenv("PRAXIS_VM_NETWORK"), User: env("PRAXIS_VM_USER", "Docker"), Password: env("PRAXIS_VM_PASSWORD", "admin"), Channel: channel, Screens: screens}
	// A session job whose heartbeat stops for this long is a hung VM (session channel only).
	// The gates of a testing round share one VM unless each must have its own.
	switch os.Getenv("PRAXIS_VM_GATES") {
	case "", "shared":
	case "isolated":
		vm.IsolatedGates = true
	default:
		return errors.New("PRAXIS_VM_GATES deve ser shared ou isolated")
	}
	// The disk of a VM is disposable: its writes are not flushed to the host unless asked.
	vm.DiskCache = os.Getenv("PRAXIS_VM_DISK_CACHE")
	if !core.Contains([]string{"", "unsafe", "writeback", "none", "directsync"}, vm.DiskCache) {
		return errors.New("PRAXIS_VM_DISK_CACHE deve ser unsafe, writeback, none ou directsync")
	}
	if n, err := strconv.Atoi(os.Getenv("PRAXIS_VM_HANG_MINUTES")); err == nil && n > 0 {
		vm.Hang = time.Duration(n) * time.Minute
	}
	// One VM serves all the stages and gates of a demand unless each job must boot its own.
	switch os.Getenv("PRAXIS_VM_REUSE") {
	case "", "demand":
		vm.Reuse = channel == runner.ChannelSession
	case "off":
	default:
		return errors.New("PRAXIS_VM_REUSE deve ser demand ou off")
	}
	// VMs of each image in use that wait already booted for the next demand.
	vm.Waiting = 1
	if v := os.Getenv("PRAXIS_VM_WARM"); v != "" {
		if vm.Waiting, err = strconv.Atoi(v); err != nil || vm.Waiting < 0 || vm.Waiting > 8 {
			return errors.New("PRAXIS_VM_WARM deve ser um número de 0 a 8")
		}
	}
	if n, err := strconv.Atoi(os.Getenv("PRAXIS_VM_IDLE_MINUTES")); err == nil && n > 0 {
		vm.Idle = time.Duration(n) * time.Minute
	}
	provider := forge.New()
	e := engine.New(s, v, &gitops.Git{Root: root}, &runner.Router{Linux: docker, Windows: vm}, provider, root)
	// The environments of data of the demands run as containers of the Docker host (decision 101), on
	// internal networks cut from PRAXIS_ENV_SUBNETS (default 10.231.0.0/16).
	e.Envs, e.EnvPool = docker, os.Getenv("PRAXIS_ENV_SUBNETS")
	if e.EnvPool != "" {
		if _, err := core.EnvSubnet(e.EnvPool, nil); err != nil {
			slog.Error("ambientes por demanda", "erro", err)
			os.Exit(1)
		}
	}
	// The boards of the products whose triage is on are read with the same client (triage.go).
	e.Cards = provider
	// And the same client writes back to them: decisions, order and links of PRs (writeback.go).
	e.Writer = provider
	// And it reads the state of the PRs/MRs of the demands that wait for their merge (prwatch.go).
	e.PRs = provider
	if modelOn {
		if e.LLM, err = llm.New(model); err != nil {
			return fmt.Errorf("modelo do coordenador: %w", err)
		}
		zdr := "ligado"
		if !model.ZDR {
			zdr = "desligado"
		}
		// The providers excluded (PRAXIS_OPENROUTER_IGNORE_PROVIDERS) are said at the start: one that
		// corrupts text is excluded by the operator, and the log shows it is in force.
		ignored := "nenhum"
		if len(model.IgnoreProviders) > 0 {
			ignored = strings.Join(model.IgnoreProviders, ", ")
		}
		slog.Info("Modelo do coordenador configurado: ele analisa as paradas, e as contas de agente ficam de reserva", "modelo", model.Model, "servidor", model.Host(), "sem_retencao", zdr, "provedores_excluidos", ignored)
	}
	// Execution limits: saved in the panel (they win), or the first values, where
	// PRAXIS_MAX_VMS still gives the limit of VMs of an installation that never saved its own.
	first := core.DefaultSettings
	if n, err := strconv.Atoi(os.Getenv("PRAXIS_MAX_VMS")); err == nil && n > 0 {
		first.MaxVMs = n
	}
	// What the server and each container use now, for the resources page, and the guard that
	// keeps a reserve of the server before each VM boots.
	usage := &monitor.Monitor{Root: root, Instance: docker.Instance, Uses: vm.Uses}
	guard := &monitor.Guard{M: usage}
	vm.Admit = guard.Admit
	apply := func(c core.Settings) {
		e.SetLimits(c.MaxConcurrent, c.MaxVMs)
		// The VMs that wait (for a demand, or for the next stage of theirs) count in the same limit.
		vm.SetMaxVMs(c.MaxVMs)
		guard.SetReserve(c.ReservePercent)
		c.ApplyZone()
	}
	apply(engine.LoadSettings(s, first))
	// Notices: the link goes to the public URL only when it was set; the installation webhook
	// holds the key of the space, so it leaves the environment of the child processes and the
	// error never repeats it.
	e.PublicURL = os.Getenv("PRAXIS_PUBLIC_URL")
	// Author of the commits: some forges refuse a push whose author is outside a pattern.
	gitops.AuthorName, gitops.AuthorEmail = env("PRAXIS_GIT_NAME", gitops.AuthorName), env("PRAXIS_GIT_EMAIL", gitops.AuthorEmail)
	if strings.ContainsAny(gitops.AuthorName+gitops.AuthorEmail, "<>\r\n") || !strings.Contains(gitops.AuthorEmail, "@") {
		return errors.New("PRAXIS_GIT_NAME e PRAXIS_GIT_EMAIL: nome sem <, > ou quebra de linha, e e-mail com @")
	}
	if hook := os.Getenv("PRAXIS_NOTIFY_WEBHOOK"); hook != "" {
		if err = notify.ValidateGoogleChat(hook); err != nil {
			return fmt.Errorf("PRAXIS_NOTIFY_WEBHOOK: %w", err)
		}
		e.NotifyDefault = hook
		os.Unsetenv("PRAXIS_NOTIFY_WEBHOOK")
	}
	public := env("PRAXIS_PUBLIC_URL", "http://localhost:8095")
	// The notifications on the devices (push.go): before the loop, so the first questions already go.
	pusher, perr := setupPush(s, v, first, public)
	if perr != nil {
		slog.Warn("Avisos no aparelho desligados", "erro", security.Redact(perr.Error()))
		pusher = nil
	} else {
		e.Push = enginePush{pusher}
		pusher.Delivered = e.PushDelivered
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if pusher != nil {
		go pusher.Run(ctx)
	}
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		for {
			if err := e.Recover(ctx); err == nil {
				e.Loop(ctx)
				return
			} else {
				slog.Warn("Execução aguarda infraestrutura", "erro", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
			}
		}
	}()
	address := env("PRAXIS_ADDR", "127.0.0.1:8095")
	go usage.Run(ctx)
	a := &api.Server{Store: s, Vault: v, Engine: e, PublicURL: public, Web: web.Handler(), Screens: screens, Monitor: usage, Defaults: first, Apply: apply, Push: pusher}
	server := &http.Server{Addr: address, Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second}
	// The streams of open demand pages end at once, instead of holding the shutdown.
	server.RegisterOnShutdown(a.Close)
	errs := make(chan error, 1)
	go func() { slog.Info("Interface disponível", "url", public); errs <- server.ListenAndServe() }()
	select {
	case err = <-errs:
		stop()
	case <-ctx.Done():
	case <-workerDone:
		// A drain asked to end the controller is over (engine/drain.go): the rest stops as on a signal.
		if ctx.Err() == nil {
			slog.Info("Dreno concluído; o controlador se encerra.")
		}
		stop()
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	server.Shutdown(shutdown)
	<-workerDone
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
