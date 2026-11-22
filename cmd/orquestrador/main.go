package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/junsoft/orquestrador-harness/internal/api"
	"github.com/junsoft/orquestrador-harness/internal/core"
	"github.com/junsoft/orquestrador-harness/internal/engine"
	"github.com/junsoft/orquestrador-harness/internal/forge"
	"github.com/junsoft/orquestrador-harness/internal/gitops"
	"github.com/junsoft/orquestrador-harness/internal/notify"
	"github.com/junsoft/orquestrador-harness/internal/runner"
	"github.com/junsoft/orquestrador-harness/internal/security"
	"github.com/junsoft/orquestrador-harness/internal/store"
	"github.com/junsoft/orquestrador-harness/web"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
func main() {
	if err := run(); err != nil {
		slog.Error("orquestrador", "erro", err)
		os.Exit(1)
	}
}
func run() error {
	root, err := filepath.Abs(env("ORCH_DATA_DIR", "data"))
	if err != nil {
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
	s, err := store.Open(filepath.Join(root, "orquestrador.db"))
	if err != nil {
		return err
	}
	defer s.Close()
	v, err := security.NewVault(s, root, os.Getenv("ORCH_MASTER_KEY"))
	if err != nil {
		return err
	}
	var count int
	if err = s.DB.QueryRow("SELECT count(*) FROM tokens").Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		value := env("ORCH_BOOTSTRAP_TOKEN", security.Token())
		if len(value) < 24 {
			return errors.New("ORCH_BOOTSTRAP_TOKEN deve ter ao menos 24 caracteres")
		}
		_, err = s.DB.Exec("INSERT INTO tokens(id,name,hash,role,created) VALUES(?,?,?,?,?)", core.ID(), "Administrador inicial", security.Hash(value), "admin", core.Now())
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
	docker := &runner.Docker{Root: root, HostRoot: os.Getenv("ORCH_HOST_DATA_DIR"), Instance: strings.TrimSpace(string(b))}
	// Windows products run in disposable VMs cloned from images in ORCH_VM_IMAGES_DIR.
	// ORCH_VM_CHANNEL=session runs on the VM desktop and needs an image with the session agent.
	channel := env("ORCH_VM_CHANNEL", runner.ChannelSession)
	if channel != runner.ChannelSSH && channel != runner.ChannelSession {
		return fmt.Errorf("ORCH_VM_CHANNEL deve ser %s ou %s", runner.ChannelSSH, runner.ChannelSession)
	}
	// The screens of the VMs in progress are watched from the panel, through the API only.
	screens := &runner.ScreenHub{}
	docker.Screens = screens // and the browser of web products in Linux containers
	vm := &runner.WinVM{Root: root, HostRoot: docker.HostRoot, Instance: docker.Instance, ImagesDir: os.Getenv("ORCH_VM_IMAGES_DIR"), Image: env("ORCH_VM_CONTAINER_IMAGE", "dockurr/windows"), Network: os.Getenv("ORCH_VM_NETWORK"), User: env("ORCH_VM_USER", "Docker"), Password: env("ORCH_VM_PASSWORD", "admin"), Channel: channel, Screens: screens}
	// A session job whose heartbeat stops for this long is a hung VM (session channel only).
	if n, err := strconv.Atoi(os.Getenv("ORCH_VM_HANG_MINUTES")); err == nil && n > 0 {
		vm.Hang = time.Duration(n) * time.Minute
	}
	e := engine.New(s, v, &gitops.Git{Root: root}, &runner.Router{Linux: docker, Windows: vm}, forge.New(), root)
	if n, err := strconv.Atoi(os.Getenv("ORCH_MAX_VMS")); err == nil && n > 0 {
		e.MaxVMs = n
	}
	// Notices: the link goes to the public URL only when it was set; the installation webhook
	// holds the key of the space, so it leaves the environment of the child processes and the
	// error never repeats it.
	e.PublicURL = os.Getenv("ORCH_PUBLIC_URL")
	if hook := os.Getenv("ORCH_NOTIFY_WEBHOOK"); hook != "" {
		if err = notify.ValidateGoogleChat(hook); err != nil {
			return fmt.Errorf("ORCH_NOTIFY_WEBHOOK: %w", err)
		}
		e.NotifyDefault = hook
		os.Unsetenv("ORCH_NOTIFY_WEBHOOK")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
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
	address := env("ORCH_ADDR", "127.0.0.1:8095")
	public := env("ORCH_PUBLIC_URL", "http://localhost:8095")
	a := &api.Server{Store: s, Vault: v, Engine: e, PublicURL: public, Web: web.Handler(), Screens: screens}
	server := &http.Server{Addr: address, Handler: a.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 90 * time.Second}
	errs := make(chan error, 1)
	go func() { slog.Info("Interface disponível", "url", public); errs <- server.ListenAndServe() }()
	select {
	case err = <-errs:
		stop()
	case <-ctx.Done():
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
