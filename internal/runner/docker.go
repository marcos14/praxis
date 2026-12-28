package runner

import (
	"context"
	"errors"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/repoconfig"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type Request struct {
	RequirePrerequisites bool
	Demand               core.Demand
	Run                  core.Run
	Agent                core.Agent
	Credential           string
	Workspace            string
	Prompt               string
	Patch                []byte
	// Attachment is the demand's support zip (core.AttachmentPath), extracted read-only
	// into input/anexos; empty when the demand has none.
	Attachment  string
	Supplements map[string]string
	// Config is the repository guidance (core.ConfigDir) of the commit this stage follows,
	// copied read-only into input/configuracao; nil or empty when there is none.
	Config *repoconfig.Config
	// Screens is the output folder of the run that produced the proposal (runs/ID/output), whose
	// screens are copied into input/proposta-visual (visual.go); empty when it has none.
	Screens string
	// Returns is the folder of the images of the returned proposals (core.ReturnImagesDir),
	// copied into input/devolucoes of the analysis; empty when there are none.
	Returns string
	// Progress is the folder of the working notes of this stage (ProgressDir), which outlives
	// the run; empty for none.
	Progress string
	// Sources are the sources of the demand (sources.go), mounted read-only outside the
	// workspace; the gates receive only the ones of compilation (WithBuildSources).
	Sources []SourceCopy
	// Dossier are the files of the dossier of a coordination (engine.Dossier), by their path
	// under input/dossie; empty for any other run.
	Dossier map[string][]byte
	// CodeQuestion: the run of the stage coordination answers a question about the code that the model
	// of the coordinator asked (CodeQuestionPrompt), in the schema CodeAnswerSchema, instead of
	// analysing the stop.
	CodeQuestion bool
	// Arbitration, not empty, is the criterion the run of the stage coordination arbitrates a finding by
	// (ArbitrationPrompt, decision 98), in the schema ArbitrationSchema; it is a question about the
	// code too (CodeQuestion).
	Arbitration string
	// Probe: the run only checks that the provider accepts the account (probe.go): ProbePrompt in the
	// schema ProbeSchema, and a report nobody validates.
	Probe bool
	// EnvironmentCheck is the command of the product that says whether its test environment can
	// be used (environment.go), with its time in seconds; empty for none. Only a stage runs it.
	EnvironmentCheck        string
	EnvironmentCheckSeconds int
	// WebSearch gives a stage of Claude Code the web tools, by the privacy section of the product
	// (decision 109); the adapter adds them to the tools it allows.
	WebSearch bool
	// DeepTriage: the run of the stage triage is a deep one (deeptriage.go, decision 114).
	DeepTriage bool
	// Refusal: the analysis may refuse a request out of reach (decision 117; core/refusal.go), by
	// the registration of its product. Without it the field of the report is dropped.
	Refusal bool
	// testEnv is the product's test environment, taken from the context by Execute.
	testEnv           TestEnv
	workspaceReturned *bool // VM host observation, never a guest declaration
	sessionSaved      *bool // the conversation of the role came back from the VM
	vmBench           *VMBench
	// resume: the run reopens the session of the stage (Repairer); Prompt is the message.
	resume bool
	// Session is the folder of the conversation of the role of the stage (decision 89), which
	// outlives the run; empty: the folder of the run (SessionDir), as before. SessionMode "continue"
	// resumes the conversation in it with Prompt, the prompt of return, and PromptFull is the whole
	// prompt the adapter falls back to when the conversation cannot be resumed; any other mode starts
	// a conversation. ReturnPatch, when not nil, is the diff since the commit the role saw last
	// (input/volta.patch). Cache is the cache folder of the role, mounted at /cache in a container
	// (decision 90); empty for none.
	Session     string
	SessionMode string
	PromptFull  string
	ReturnPatch []byte
	Cache       string
	// CommitChecks is input/verificacoes.json, the result of the official checks of the commit of the
	// stage (decision 93; commitchecks.go); nil: no file.
	CommitChecks []byte
	// Book is input/livro.json, the evidence book of the demand as it stands for the commit of the stage
	// (decision 94; book.go); nil when the stage has none.
	Book []byte
	// FollowUps is input/acompanhamento.json, the open follow-up cards of the product (decision 95,
	// 20/12/2026); nil without them.
	FollowUps []byte
}

// SessionContinue is the mode of a stage that resumes the conversation of its role.
const SessionContinue = "continue"

// continues reports a stage that resumes the conversation of its role (not a reopening).
func (r Request) continues() bool { return !r.resume && r.SessionMode == SessionContinue }

type Result struct {
	Report              core.Report
	RefreshedCredential string
	// Screens are the validated screens of a visual proposal (analysis of an improvement that
	// asked for one), with paths relative to the run's output.
	Screens []core.Screen
	// CheckpointPatchOnly: the VM did not return a complete valid workspace.
	// Only its separately validated progress patch can supply recovery work.
	CheckpointPatchOnly bool
	// Session is what the adapter said of the session of the run (praxis-session.json); nil when
	// it said nothing (no session folder, or the harness never started).
	Session *SessionInfo
	// SessionSaved: the conversation of the role came back from the VM to its folder (always, in a
	// container); false when the VM did not return it and the folder keeps the one before.
	SessionSaved bool
	// VMBench is what became of the bench of the demand in a kept Windows VM (decision 91); nil
	// for any other run.
	VMBench *VMBench
}
type Executor interface {
	Execute(context.Context, Request) (Result, error)
	// Check runs a product gate. live, when not nil, receives each redacted output
	// line as it is produced.
	Check(ctx context.Context, demand core.Demand, workspace string, check core.Check, live io.Writer) (core.CheckResult, error)
	Recover(context.Context) error
}
type Docker struct {
	Root, HostRoot, Instance string
	Screens                  *ScreenHub // live browser screens of Linux containers (navegador.go); nil: none
}

func (d *Docker) host(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(d.Root, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("montagem fora da pasta de dados")
	}
	if d.HostRoot != "" {
		p = strings.TrimRight(d.HostRoot, "/\\") + "/" + filepath.ToSlash(rel)
	}
	if strings.ContainsAny(p, ",\r\n") {
		return "", errors.New("caminho de montagem contém caracteres não suportados")
	}
	return p, nil
}

func accessible(dir string) error {
	return filepath.Walk(dir, func(p string, i os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if i.Mode()&os.ModeSymlink != 0 {
			return errors.New("link não permitido na preparação de pasta gravável")
		}
		if runtime.GOOS != "windows" {
			return os.Lchown(p, 1000, 1000)
		}
		return nil
	})
}

// Labels that say what a container of this instance is running; the resources view reads them.
const (
	LabelInstance = "praxis.instance"
	LabelDemand   = "praxis.demand"
	LabelUse      = "praxis.use"   // stage or gate
	LabelWhat     = "praxis.what"  // the stage, or the name of the check
	LabelImage    = "praxis.image" // runner image or VM image of the product
)

// UseLabels returns the docker arguments that tag a container with the demand it serves.
func UseLabels(demandID, use, what, image string) []string {
	clean := func(v string) string {
		return strings.Map(func(r rune) rune {
			if r < ' ' || r == 0x7f {
				return ' '
			}
			return r
		}, v)
	}
	return []string{"--label", LabelDemand + "=" + demandID, "--label", LabelUse + "=" + use, "--label", LabelWhat + "=" + clean(what), "--label", LabelImage + "=" + clean(image)}
}

// mountArgs turns mounts (container path, with ":ro" for read-only, to a path under the data
// directory) into docker --mount arguments, with each source as the Docker host sees it.
func (d *Docker) mountArgs(mounts map[string]string) ([]string, error) {
	targets := make([]string, 0, len(mounts))
	for target := range mounts {
		targets = append(targets, target)
	}
	sort.Strings(targets)
	args := []string{}
	for _, target := range targets {
		host, err := d.host(mounts[target])
		if err != nil {
			return nil, err
		}
		mount := "type=bind,source=" + host + ",target=" + strings.TrimSuffix(target, ":ro")
		if strings.HasSuffix(target, ":ro") {
			mount += ",readonly"
		}
		args = append(args, "--mount", mount)
	}
	return args, nil
}
func (d *Docker) container(ctx context.Context, name, image string, labels []string, mounts map[string]string, env []string, secret TestEnv, args []string, input string, out io.Writer) error {
	create := []string{"create", "--name", name, "--label", "praxis.instance=" + d.Instance, "--init", "--user", "1000:1000", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--pids-limit=512", "--memory=4g", "--cpus=2", "--read-only", "--tmpfs", "/tmp:rw,nosuid,size=1g", "--tmpfs", "/home/agent:rw,nosuid,uid=1000,gid=1000,mode=0700,size=512m", "--workdir", "/workspace", "-i", "--env", "HOME=/home/agent", "--env", "GIT_CONFIG_COUNT=1", "--env", "GIT_CONFIG_KEY_0=safe.directory", "--env", "GIT_CONFIG_VALUE_0=/workspace"}
	create = append(create, labels...)
	binds, err := d.mountArgs(mounts)
	if err != nil {
		return err
	}
	create = append(create, binds...)
	for _, e := range env {
		create = append(create, "--env", e)
	}
	// The variables of the environment of the demand (demandenv.go), which the test environment
	// passed to this function no longer has.
	for _, e := range EnvVarsFrom(ctx) {
		create = append(create, "--env", e)
	}
	// Secret variables go by name only: docker takes each value from its own environment,
	// so no value appears in a command line or in a file.
	for _, name := range secret.Names() {
		create = append(create, "--env", name)
	}
	create = append(create, "--entrypoint", args[0], image)
	create = append(create, args[1:]...)
	cmd := exec.CommandContext(ctx, "docker", create...)
	if len(secret) > 0 {
		cmd.Env = os.Environ()
		for _, name := range secret.Names() {
			cmd.Env = append(cmd.Env, name+"="+secret[name])
		}
	}
	created, err := cmd.CombinedOutput()
	if err != nil {
		return &InfrastructureError{fmt.Errorf("criação do container: %s", strings.TrimSpace(string(created)))}
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec.CommandContext(cleanup, "docker", "rm", "-f", name).Run()
	}()
	// The network of the environment of the demand, when it has one (demandenv.go): the container
	// keeps its way out by the default network and reaches its service by this one.
	if err := joinEnvNetwork(ctx, name, labels); err != nil {
		return err
	}
	if len(args) > 1 && args[0] == "node" && args[1] == adapterMount {
		SetPhase(ctx, agentPhase(ctx))
	}
	cmd = exec.CommandContext(ctx, "docker", "start", "-a", "-i", name)
	cmd.Stdin = strings.NewReader(input)
	cmd.Stdout, cmd.Stderr = splitOutput(out)
	err = cmd.Run()
	if len(args) > 1 && args[0] == "node" && args[1] == adapterMount {
		EndAgent(ctx)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		// A container that never started did not run the product's command. Inspect only
		// its state; logs and command exit status cannot establish infrastructure failure.
		inspectCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		state, inspectErr := exec.CommandContext(inspectCtx, "docker", "inspect", "--format", "{{.State.StartedAt}}", name).Output()
		cancel()
		if inspectErr == nil && (strings.TrimSpace(string(state)) == "" || strings.HasPrefix(strings.TrimSpace(string(state)), "0001-")) {
			return infrastructure(fmt.Errorf("container não iniciou: %w", err))
		}
		return fmt.Errorf("container terminou com erro: %w", err)
	}
	return nil
}
func (d *Docker) Execute(ctx context.Context, r Request) (Result, error) {
	r.resume = false
	return d.execute(ctx, r)
}

// execute runs the stage in a container, or reopens its session in a new one (r.resume): the
// workspace, the output and the session are folders of the run, so the second container finds
// what the first one left.
func (d *Docker) execute(ctx context.Context, r Request) (Result, error) {
	SetPhase(ctx, "preparation")
	r.testEnv = TestEnvFrom(ctx)
	if (r.Run.Stage != core.Triage || r.DeepTriage) && r.Run.Stage != core.Coordination && r.Run.Stage != core.Chat && !r.Probe && !r.resume && !r.continues() {
		// A triage, a coordination and a turn of the chat only read: they test no screen. Nor does
		// the check of the franchise of an account. A reopening already has the note.
		r.Prompt += navegadorNote
	}
	root := filepath.Join(d.Root, "runs", r.Run.ID)
	defer os.RemoveAll(filepath.Join(root, "input", core.PrerequisiteSupplementsDir))
	in, out, auth, err := stage(root, r)
	defer os.RemoveAll(auth)
	if err != nil {
		return Result{}, err
	}
	if r.resume {
		// The report the controller refused is not the one of this reopening.
		if err = os.Remove(filepath.Join(out, "report.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Result{}, err
		}
	}
	// The web navigation tool (navegador.go), written for this run; its evidence goes to /out.
	kit := filepath.Join(root, "navegador")
	defer os.RemoveAll(kit)
	if err = writeNavegador(kit); err != nil {
		return Result{}, err
	}
	// The adapter of this controller, over the one the image was built with (decision 87).
	adapter := filepath.Join(root, AdapterDir)
	defer os.RemoveAll(adapter)
	if err = writeAdapter(adapter); err != nil {
		return Result{}, err
	}
	name := "praxis-" + d.Instance + "-" + r.Run.ID
	env := []string{"PRAXIS_NAVEGADOR=" + navegadorMount, "PRAXIS_EVIDENCE=/out/navegar"}
	if webProduct(r.Demand.Product) {
		env = append(env, "PRAXIS_TELA=1")
		defer d.browserScreen(name, ScreenInfo{DemandID: r.Demand.ID, Kind: "stage", RunID: r.Run.ID})()
	}
	writable := []string{in, out, auth}
	if r.Progress != "" {
		writable = append(writable, r.Progress)
	}
	mounts := stageMounts(r, in, out, auth, kit)
	mounts[adapterMount+":ro"] = filepath.Join(adapter, adapterFile)
	if keepsSession(r) {
		session := d.sessionDir(r)
		if r.Session != "" {
			// The folder of the role outlives the run and holds what the harness wrote in it (decision
			// 89): only the folder itself is made the agent's, nothing in it is walked.
			if err = keptFolder(session); err != nil {
				return Result{}, err
			}
		} else {
			if err = os.MkdirAll(session, 0700); err != nil {
				return Result{}, err
			}
			writable = append(writable, session)
		}
		mounts[sessionMount] = session
		env = append(env, "PRAXIS_SESSION="+sessionMount)
	}
	if r.Cache != "" {
		// The cache of the role (decision 90): what package managers and compilers keep outside the
		// workspace, at a fixed path, instead of the temporary home of the container.
		if err = keptFolder(r.Cache); err != nil {
			return Result{}, err
		}
		mounts[cacheMount] = r.Cache
		env = append(env, cacheEnv...)
	}
	for _, p := range writable {
		if err := accessible(p); err != nil {
			return Result{}, err
		}
	}
	if err = checkBuildPaths(r.Sources); err != nil {
		return Result{}, err
	}
	open := newRunStream
	if r.resume {
		open = appendRunStream
	}
	stream, err := open(root, r.secrets())
	if err != nil {
		return Result{}, err
	}
	err = d.container(ctx, name, r.Demand.Product.RunnerImage, UseLabels(r.Demand.ID, "stage", string(r.Run.Stage), r.Demand.Product.RunnerImage), mounts, stageEnv(r, env), r.testEnv, []string{"node", adapterMount}, "", stream)
	SetPhase(ctx, "collection")
	res, err := collect(root, out, auth, stream, BudgetError(ctx, err), r)
	res.SessionSaved = true
	return res, err
}

// sessionDir is the folder of the conversation of the run: the one of its role, or its own.
func (d *Docker) sessionDir(r Request) string {
	if r.Session != "" {
		return r.Session
	}
	return filepath.Join(d.Root, "runs", r.Run.ID, SessionDir)
}

// The cache of a role in a container (decision 90) and the variables that send the usual package
// managers and compilers there.
const cacheMount = "/cache"

var cacheEnv = []string{"PRAXIS_CACHE=" + cacheMount, "XDG_CACHE_HOME=" + cacheMount, "npm_config_cache=" + cacheMount + "/npm", "YARN_CACHE_FOLDER=" + cacheMount + "/yarn", "GOCACHE=" + cacheMount + "/go-build", "GOMODCACHE=" + cacheMount + "/go-mod", "PIP_CACHE_DIR=" + cacheMount + "/pip", "NUGET_PACKAGES=" + cacheMount + "/nuget"}

// keptFolder makes a folder that outlives the run (the session or the cache of a role) ready to be
// mounted writable: created when missing and owned by the agent (uid 1000). What is inside was
// written by the agent and is not walked: a link the harness left there is its own.
func keptFolder(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("pasta da bancada inválida")
	}
	if runtime.GOOS != "windows" {
		return os.Lchown(dir, 1000, 1000)
	}
	return nil
}

// stageMounts are the mounts of the container of a stage: the workspace, the run's folders,
// the web navigation tool, the progress notes and, read-only, the sources.
func stageMounts(r Request, in, out, auth, kit string) map[string]string {
	mounts := map[string]string{"/workspace": r.Workspace, "/input:ro": in, "/out": out, "/auth": auth, navegadorMount + ":ro": kit}
	if r.Progress != "" {
		mounts["/progress"] = r.Progress
	}
	for target, source := range sourceMounts(r.Sources) {
		mounts[target] = source
	}
	return mounts
}

// stageEnv adds the variables that follow the mounts of stageMounts.
func stageEnv(r Request, env []string) []string {
	if r.Progress != "" {
		env = append(env, "PRAXIS_PROGRESS=/progress")
	}
	return env
}
func (d *Docker) Check(parent context.Context, demand core.Demand, workspace string, c core.Check, live io.Writer) (core.CheckResult, error) {
	start := time.Now()
	limit := time.Duration(c.TimeoutSeconds) * time.Second
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	// Gates receive no run credential: the generic secret patterns still apply. Evidence
	// files go to PRAXIS_EVIDENCE, which the engine moves to the run's artifacts. The test
	// environment of the product is passed and masked.
	env := TestEnvFrom(ctx)
	stream := NewStream(env.Values(), live)
	id := core.ID()
	name := "praxis-" + d.Instance + "-check-" + id
	// The web navigation tool (navegador.go) and, in a navigation gate, its live screen.
	kit := filepath.Join(filepath.Dir(workspace), "navegador-"+id)
	defer os.RemoveAll(kit)
	vars := []string{"PRAXIS_EVIDENCE=/workspace/" + core.EvidenceDir, "PRAXIS_NAVEGADOR=" + navegadorMount}
	// The cases a human waived in this check (waived.go): navegar leaves them out.
	vars = append(vars, waivedEnv(WaivedCasesFrom(ctx, c.Name))...)
	if c.Kind == "browser" {
		vars = append(vars, "PRAXIS_TELA=1")
		defer d.browserScreen(name, ScreenInfo{DemandID: demand.ID, Kind: "gate", Gate: c.Name})()
	}
	// The sources of compilation of the demand, read-only where the project expects them; the
	// ones of consultation never reach a gate.
	build := BuildSourcesFrom(ctx)
	mounts := sourceMounts(build)
	mounts["/workspace"], mounts[navegadorMount+":ro"] = workspace, kit
	err := checkBuildPaths(build)
	if err == nil {
		err = writeNavegador(kit)
	}
	if err == nil {
		image, labels := gateImage(ctx, demand.Product.RunnerImage, UseLabels(demand.ID, "gate", c.Name, demand.Product.RunnerImage))
		err = d.container(ctx, name, image, labels, mounts, vars, env, []string{"/bin/sh", "-lc", c.Command}, "", stream)
	}
	if err != nil && ctx.Err() != nil {
		err = limitError(parent, ctx, limit, err)
	}
	stream.Close()
	r := core.CheckResult{Name: c.Name, Kind: c.Kind, Command: c.Command, Passed: err == nil, Output: stream.Tail(16000), DurationMS: time.Since(start).Milliseconds()}
	if err != nil {
		r.Output += "\n" + err.Error()
	}
	return r, err
}

// Recover removes the containers a controller that stopped left of its stages and checks. The
// services of the environments of the demands (decision 101) stay, with their data: the engine
// decides about them.
func (d *Docker) Recover(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "docker", "ps", "-a", "--filter", "label=praxis.instance="+d.Instance, "--format", `{{.ID}}`+"\t"+`{{.Label "`+LabelUse+`"}}`)
	b, err := cmd.Output()
	if err != nil {
		return errors.New("Docker indisponível; verifique o daemon antes de executar demandas")
	}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.Split(line, "\t")
		if f[0] == "" || len(f) > 1 && f[1] == EnvUse {
			continue
		}
		if err = exec.CommandContext(ctx, "docker", "rm", "-f", f[0]).Run(); err != nil {
			return err
		}
	}
	return cleanupAuth(d.Root)
}

// A hard controller stop cannot run Execute's defer. Remove abandoned credentials
// only after Recover has stopped every container belonging to this installation.
func cleanupAuth(dataRoot string) error {
	root, err := filepath.Abs(filepath.Join(dataRoot, "runs"))
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		target := filepath.Join(root, entry.Name(), "auth")
		rel, err := filepath.Rel(root, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return errors.New("caminho inválido na limpeza de credenciais")
		}
		if err := os.RemoveAll(target); err != nil {
			return err
		}
		if err := os.RemoveAll(filepath.Join(root, entry.Name(), "input", core.PrerequisiteSupplementsDir)); err != nil {
			return err
		}
		// Nor is the copy of the adapter (decision 87): it holds no secret, it is only clutter.
		if err := os.RemoveAll(filepath.Join(root, entry.Name(), AdapterDir)); err != nil {
			return err
		}
	}
	return nil
}

// tail is the end of s, up to n bytes, starting at a whole character: a cut in the middle of
// one would leave invalid UTF-8 in an error, an event and the panel.
// A buffer kept by bytes (Stream) may already start in the middle of one: that part goes too.
func tail(s string, n int) string {
	start := max(len(s)-n, 0)
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return s[start:]
}
