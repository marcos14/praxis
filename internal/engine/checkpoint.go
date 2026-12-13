package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
)

var checkpointID = regexp.MustCompile(`^[a-f0-9]{24}$`)

func checkpointDigest(patch []byte) string {
	sum := sha256.Sum256(patch)
	return hex.EncodeToString(sum[:])
}

func (e *Engine) checkpointResult(d *core.Demand, r *core.Run, status, id, detail string) {
	result := &core.CheckpointResult{Status: status, ID: id, At: core.Now(), Detail: detail}
	d.CheckpointResult, r.CheckpointResult = result, result
	e.Store.Event(d.ID, "checkpoint", detail)
}

func (e *Engine) restoreCheckpoint(ctx context.Context, d *core.Demand, r *core.Run, base *gitops.CheckpointBase, workspace string, secrets []string) {
	c := d.Checkpoint
	if c == nil || d.Stage != core.Development {
		return
	}
	if c.DemandID != d.ID || c.Stage != core.Development || c.Iteration != d.Iteration || c.CandidateSHA != d.CandidateSHA || c.BaseTree != base.Tree {
		e.checkpointResult(d, r, "obsolete", c.ID, "Rascunho anterior pertence a outra base, ciclo ou etapa; desenvolvimento começa no candidato atual.")
		return
	}
	var err error
	var patch []byte
	if !checkpointID.MatchString(c.ID) || !checkpointID.MatchString(d.ID) {
		err = errors.New("identificador inválido")
	} else {
		dir := filepath.Join(e.Root, "checkpoints", d.ID, c.ID)
		var manifest []byte
		manifest, err = gitops.ReadCheckpointFile(dir, "manifest.json", 16384)
		if err == nil {
			var actual core.Checkpoint
			if json.Unmarshal(manifest, &actual) != nil || actual != *c {
				err = errors.New("manifesto não confere")
			}
		}
		if err == nil {
			patch, err = gitops.ReadCheckpointFile(dir, "partial.patch", gitops.CheckpointBytes)
		}
		if err == nil && (checkpointDigest(patch) != c.Digest || len(patch) != c.Bytes) {
			err = errors.New("conteúdo não confere")
		}
		if err == nil {
			err = base.Restore(ctx, workspace, patch, secrets)
		}
	}
	if err != nil {
		e.checkpointResult(d, r, "rejected", c.ID, "Rascunho anterior não passou na conferência de integridade e segurança; desenvolvimento começa no candidato atual.")
		return
	}
	e.checkpointResult(d, r, "restored", c.ID, "Rascunho não aprovado recuperado no ambiente descartável de uma nova sessão de desenvolvimento; exige nova validação.")
}

// captureCheckpoint runs after the harness stopped, even when its deadline expired.
// Its bounded cleanup context cannot revive the stage or replace the original error.
func (e *Engine) captureCheckpoint(ctx context.Context, d *core.Demand, r *core.Run, original core.Demand, base *gitops.CheckpointBase, workspace, progress string, secrets []string, patchOnly bool) {
	collection, cancel := runner.RecoveryContext(ctx)
	defer cancel()
	var patch []byte
	var files int
	var err error
	if !patchOnly {
		patch, files, err = base.Capture(collection, workspace, secrets)
	}
	if err == nil && len(patch) == 0 {
		// A lost VM may have saved a partial patch to its share before it could
		// return the workspace. This file was cleared before this run started.
		partial, e := gitops.ReadCheckpointFile(progress, "parcial.patch", gitops.CheckpointBytes)
		if e == nil {
			patch = partial
			files, err = base.Validate(collection, patch, secrets)
		} else if !os.IsNotExist(e) {
			err = e
		}
	}
	if err != nil {
		e.checkpointResult(d, r, "unavailable", "", "Não foi possível validar um novo ponto de recuperação. O último rascunho válido, se houver, continua guardado; a recuperação pode ser parcial.")
		return
	}
	if len(patch) == 0 {
		e.checkpointResult(d, r, "unavailable", "", "A coleta não encontrou alterações recuperáveis. O último rascunho válido, se houver, continua guardado.")
		return
	}
	c := &core.Checkpoint{ID: core.ID(), DemandID: original.ID, RunID: r.ID, Stage: core.Development, Iteration: original.Iteration, CandidateSHA: original.CandidateSHA, BaseTree: base.Tree, Digest: checkpointDigest(patch), Bytes: len(patch), Files: files, CreatedAt: core.Now()}
	dir := filepath.Join(e.Root, "checkpoints", original.ID, c.ID)
	if err = os.MkdirAll(dir, 0700); err == nil {
		err = os.WriteFile(filepath.Join(dir, "partial.patch"), patch, 0600)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(core.JSON(c)), 0600)
	}
	if err == nil {
		err = collection.Err()
	}
	if err != nil {
		os.RemoveAll(dir)
		e.checkpointResult(d, r, "unavailable", "", "Novo rascunho não pôde ser guardado; o último ponto de recuperação válido foi mantido.")
		return
	}
	// Immutable artifact first, pointer last. Failed collections never overwrite it.
	d.Checkpoint = c
	e.checkpointResult(d, r, "saved", c.ID, "Rascunho de desenvolvimento guardado sem aprovação. Apenas uma nova sessão na mesma base pode retomá-lo; a recuperação pode ser parcial.")
}
