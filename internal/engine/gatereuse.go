package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
	"github.com/marcos14/praxis/internal/store"
)

const maxReuseEvidenceFiles = 500
const maxReuseEvidenceFile = 8 << 20
const maxReuseEvidenceTotal = 32 << 20

type gateRoundReuse struct {
	key, candidate string
	checks         []core.Check
	valid          bool
}

type gateReuseManifest struct {
	Version    string            `json:"version"`
	Key        string            `json:"key"`
	DemandID   string            `json:"demand_id"`
	RunID      string            `json:"run_id"`
	Candidate  string            `json:"candidate"`
	ChecksHash string            `json:"checks_hash"`
	FinishedAt string            `json:"finished_at"`
	Artifacts  map[string]string `json:"artifacts"`
}

var reuseID = regexp.MustCompile(`^[a-f0-9]{24}$`)
var reuseSHA = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)

func reuseHash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func (e *Engine) prepareGateReuse(ctx context.Context, d core.Demand, r *core.Run) (context.Context, *gateRoundReuse) {
	if d.DatabaseSelection != nil || len(d.Supplements) > 0 {
		return ctx, nil
	}
	if d.Product.GateReuse == nil || !d.Product.GateReuse.Hermetic {
		return ctx, nil
	}
	r.GateReuse = &core.GateReuseResult{Status: "ineligible", Reason: core.GateReuseIneligible(d.Product)}
	refuse := func(why string) (context.Context, *gateRoundReuse) { r.GateReuse.Reason = why; return ctx, nil }
	if r.GateReuse.Reason != "" {
		return ctx, nil
	}
	if len(runner.TestEnvFrom(ctx)) != 0 {
		return refuse("ambiente de teste do cofre impede reuso nesta versão")
	}
	if envUseFrom(ctx) != nil {
		return refuse("ambiente por demanda mutável impede reuso")
	}
	var current core.Product
	if err := e.Store.Get("product", d.ProductID, &current); err != nil {
		return refuse("cadastro atual indisponível para conferir o ambiente")
	}
	if current.GateReuse == nil || !current.GateReuse.Hermetic || current.GateReuse.EnvironmentVersion != d.Product.GateReuse.EnvironmentVersion {
		return refuse("reuso revogado ou versão do ambiente alterada no cadastro atual; configuração da demanda permanece congelada")
	}
	if current.TestEnvID != "" || len(current.TestEnv) != 0 || len(current.DatabaseProfiles) != 0 || len(current.SharedResources) != 0 {
		return refuse("cadastro atual usa ambiente do cofre ou recurso compartilhado")
	}
	if len(runner.BuildSourcesFrom(ctx)) != 0 {
		return refuse("fontes externas de compilação impedem reuso")
	}
	if len(core.WaivedChecks(d)) != 0 || len(core.WaivedCases(d)) != 0 || d.DecisionValidationRunID != "" || d.Preexisting != nil {
		return refuse("decisão de dispensa impede reuso da rodada inteira")
	}
	if !reuseID.MatchString(d.ID) || !reuseSHA.MatchString(d.CandidateSHA) || !reuseSHA.MatchString(d.BaseSHA) || !reuseSHA.MatchString(d.TargetSHA) {
		return refuse("proveniência Git incompleta para reuso")
	}
	x, ok := e.Runner.(runner.GateReuseExecutor)
	if !ok {
		return refuse("executor sem identidade hermética verificável")
	}
	bound, environment, err := x.PrepareGateReuse(ctx, d)
	if err != nil || environment == "" {
		return refuse("identidade completa da imagem e do ambiente indisponível; execução normal")
	}
	tree, err := gitops.Run(ctx, d.Workspace, "", "", nil, "rev-parse", d.CandidateSHA+"^{tree}")
	if err != nil || !reuseSHA.MatchString(strings.TrimSpace(string(tree))) {
		return refuse("árvore candidata indisponível para reuso")
	}
	// No product or demand blob: those can contain credentials or human text.
	identity := struct {
		Contract, Demand, Product, Candidate, Tree, Base, Target, Environment string
		BaseBranch, TargetBranch                                              string
		Policy                                                                *core.GateReusePolicy
		Checks                                                                []core.Check
	}{runner.GateReuseContract, d.ID, d.ProductID, d.CandidateSHA, strings.TrimSpace(string(tree)), d.BaseSHA, d.TargetSHA, environment, d.Product.BaseBranch, d.Product.TargetBranch, d.Product.GateReuse, d.Product.Checks}
	b, err := json.Marshal(identity)
	if err != nil || security.Redact(string(b)) != string(b) {
		return refuse("configuração contém conteúdo reservado; reuso indisponível")
	}
	r.GateReuse.Status, r.GateReuse.Reason = "executed", "sem rodada equivalente íntegra; execução hermética completa"
	return bound, &gateRoundReuse{key: reuseHash(b), candidate: d.CandidateSHA, checks: append([]core.Check(nil), d.Product.Checks...), valid: true}
}

// checkReuseEvidence is stricter than ordinary collection: discarded links,
// truncation, unreadable or binary evidence cannot become a cached success.
func checkReuseEvidence(root string) error {
	i, err := os.Lstat(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
		return errors.New("evidência não é diretório regular")
	}
	count, total := 0, int64(0)
	return filepath.WalkDir(root, func(path string, ent fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ent.Type()&os.ModeSymlink != 0 {
			return errors.New("link em evidência")
		}
		if ent.IsDir() {
			return nil
		}
		info, err := ent.Info()
		if err != nil {
			return err
		}
		count++
		total += info.Size()
		if !info.Mode().IsRegular() || info.Size() > maxReuseEvidenceFile || count > maxReuseEvidenceFiles || total > maxReuseEvidenceTotal {
			return errors.New("evidência excede limites de reuso")
		}
		return nil
	})
}

// reusableEvidence validates every path component, bounds content, and requires
// text that can be masked. Image/binary reports still remain ordinary evidence.
func reusableEvidence(dataRoot, runID string, checks []core.CheckResult, mask bool) (map[string]string, map[string][]byte, error) {
	if !reuseID.MatchString(runID) {
		return nil, nil, errors.New("execução inválida")
	}
	hashes, content := map[string]string{}, map[string][]byte{}
	total := 0
	for _, c := range checks {
		for _, rel := range c.Artifacts {
			if !fs.ValidPath(rel) || !strings.HasPrefix(rel, "gates/") || strings.ContainsAny(rel, "\\:") || security.Redact(rel) != rel || len(hashes) >= maxReuseEvidenceFiles {
				return nil, nil, errors.New("caminho de evidência inválido para reuso")
			}
			if _, found := hashes[rel]; found {
				return nil, nil, errors.New("evidência repetida")
			}
			path, err := security.SafeFile(dataRoot, "runs/"+runID+"/output/"+rel)
			if err != nil {
				return nil, nil, err
			}
			i, err := os.Lstat(path)
			if err != nil || !i.Mode().IsRegular() || i.Size() > maxReuseEvidenceFile {
				return nil, nil, errors.New("evidência indisponível ou grande demais")
			}
			b, err := os.ReadFile(path)
			total += len(b)
			if err != nil || len(b) > maxReuseEvidenceFile || total > maxReuseEvidenceTotal || !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
				return nil, nil, errors.New("evidência não é texto limitado e verificável")
			}
			clean := security.Redact(string(b))
			if clean != string(b) {
				if !mask {
					return nil, nil, errors.New("evidência não mascarada")
				}
				b = []byte(clean)
				if err := os.WriteFile(path, b, 0600); err != nil {
					return nil, nil, err
				}
			}
			hashes[rel], content[rel] = reuseHash(b), b
		}
	}
	return hashes, content, nil
}

func reusableChecks(checks []core.CheckResult, expected []core.Check) bool {
	if len(checks) == 0 || len(checks) != len(expected) {
		return false
	}
	for i, c := range checks {
		if !c.Passed || len(c.DecisionApplications) > 0 || c.EffectivePassed != nil || c.Skipped || c.Waived || c.HitLimit() || c.Failure != nil || c.Reused != nil || c.Name != expected[i].Name || c.Kind != expected[i].Kind || c.Command != expected[i].Command || security.Redact(c.Output) != c.Output || security.Redact(c.Command) != c.Command {
			return false
		}
	}
	return true
}

func (e *Engine) loadGateReuse(d core.Demand, r *core.Run, reuse *gateRoundReuse) bool {
	if reuse == nil || !reuse.valid {
		return false
	}
	b, err := e.Store.GateReuse(d.ID)
	if err != nil {
		r.GateReuse.Reason = "resultado armazenado ausente, expirado ou indisponível; execução hermética completa"
		return false
	}
	var m gateReuseManifest
	if json.Unmarshal(b, &m) != nil || m.Version != runner.GateReuseContract || !reuseID.MatchString(m.RunID) || len(m.Artifacts) > maxReuseEvidenceFiles {
		r.GateReuse.Reason = "manifesto de reuso inválido; execução hermética completa"
		return false
	}
	if m.Key != reuse.key || m.DemandID != d.ID || m.Candidate != reuse.candidate {
		r.GateReuse.Reason = "identidade do candidato, configuração ou ambiente mudou; execução hermética completa"
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, m.FinishedAt)
	if err != nil || t.After(time.Now()) || time.Since(t) > store.GateReuseTTL {
		return false
	}
	var origin core.Run
	if e.Store.Get("run", m.RunID, &origin) != nil || origin.ID != m.RunID || origin.DemandID != d.ID || origin.Stage != core.Testing || origin.OutputSHA != reuse.candidate || origin.Status != "passed" || origin.Error != "" || origin.FinishedAt != m.FinishedAt || origin.Times.Interrupted || origin.Report == nil || origin.Report.Verdict != "passed" || !reusableChecks(origin.Checks, reuse.checks) {
		r.GateReuse.Reason = "execução de origem não está completa e válida; execução hermética completa"
		return false
	}
	if blocked, err := e.Store.GateReuseBarrier(d.ID, origin.ID, r.ID); err != nil || blocked {
		r.GateReuse.Reason = "execução posterior impede reutilizar o sucesso antigo; execução hermética completa"
		return false
	}
	b, err = json.Marshal(origin.Checks)
	if err != nil || reuseHash(b) != m.ChecksHash {
		r.GateReuse.Reason = "integridade do resultado de origem mudou; execução hermética completa"
		return false
	}
	hashes, files, err := reusableEvidence(e.Root, origin.ID, origin.Checks, false)
	if err != nil || len(hashes) != len(m.Artifacts) {
		r.GateReuse.Reason = "evidência de origem ausente ou inválida; execução hermética completa"
		return false
	}
	for rel, sum := range hashes {
		if m.Artifacts[rel] != sum {
			r.GateReuse.Reason = "integridade da evidência de origem mudou; execução hermética completa"
			return false
		}
	}
	// Validate every byte before copying. Stage the files beside output and rename
	// only the gates directory: a miss cannot leave partial reused files behind.
	out := filepath.Join(e.Root, "runs", r.ID, "output")
	staging, err := os.MkdirTemp(filepath.Dir(out), "reused-gates-")
	if err != nil {
		return false
	}
	defer os.RemoveAll(staging)
	for rel, b := range files {
		p := filepath.Join(staging, filepath.FromSlash(rel))
		if os.MkdirAll(filepath.Dir(p), 0700) != nil || os.WriteFile(p, b, 0600) != nil {
			return false
		}
	}
	if len(files) != 0 {
		if os.MkdirAll(out, 0700) != nil {
			return false
		}
		if _, err := os.Lstat(filepath.Join(out, "gates")); !os.IsNotExist(err) {
			return false
		}
		if os.Rename(filepath.Join(staging, "gates"), filepath.Join(out, "gates")) != nil {
			return false
		}
	}
	for _, c := range origin.Checks {
		c.Reused = &core.ReusedCheck{RunID: origin.ID, CandidateSHA: origin.OutputSHA, FinishedAt: origin.FinishedAt, DurationMS: c.DurationMS}
		c.DurationMS = 0
		r.Checks = append(r.Checks, c)
	}
	r.GateReuse = &core.GateReuseResult{Status: "reused", Reason: "rodada hermética completa com identidade e evidências conferidas; parecer do testador realizado nesta execução", SourceRunID: origin.ID, CandidateSHA: origin.OutputSHA}
	reuse.valid = false // a hit never refreshes the original TTL or becomes a new origin
	return true
}

func (e *Engine) saveGateReuse(d core.Demand, r core.Run, reuse *gateRoundReuse) string {
	if reuse == nil || (r.GateReuse != nil && r.GateReuse.Status == "reused") {
		return ""
	}
	if !reuse.valid || r.Status != "passed" || r.Stage != core.Testing || r.Error != "" || r.FinishedAt == "" || r.Report == nil || r.Report.Verdict != "passed" || r.Times.Interrupted || r.OutputSHA != reuse.candidate || !reusableChecks(r.Checks, reuse.checks) {
		return "rodada executada; não armazenada para reuso: resultado, coleta ou evidência fora do contrato"
	}
	hashes, _, err := reusableEvidence(e.Root, r.ID, r.Checks, false)
	if err != nil {
		return "rodada executada; não armazenada para reuso: evidência incompleta, não textual ou fora dos limites"
	}
	b, err := json.Marshal(r.Checks)
	if err != nil {
		return "rodada executada; não armazenada para reuso: resultado indisponível"
	}
	m := gateReuseManifest{Version: runner.GateReuseContract, Key: reuse.key, DemandID: d.ID, RunID: r.ID, Candidate: reuse.candidate, ChecksHash: reuseHash(b), FinishedAt: r.FinishedAt, Artifacts: hashes}
	b, err = json.Marshal(m)
	if err != nil || e.Store.PutGateReuse(d.ID, b) != nil {
		return "rodada executada; armazenamento do reuso indisponível"
	}
	return "rodada hermética executada nesta execução e armazenada para reuso por até 7 dias"
}
