package engine

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/runner"
	"github.com/marcos14/praxis/internal/security"
)

// The canonical repository is never mounted in a gate. Read its immutable blob,
// not the guest workspace after execution, when checking suite revisions.
func caseSourceDigest(ctx context.Context, workspace, sha string) func(string) string {
	cache := map[string]string{}
	var total int64
	return func(file string) string {
		if digest, ok := cache[file]; ok {
			return digest
		}
		cache[file] = ""
		if workspace == "" || sha == "" || len(cache) > 256 {
			return ""
		}
		size, err := gitops.Run(ctx, workspace, "", "", nil, "cat-file", "-s", sha+":"+file)
		if err != nil {
			return ""
		}
		n, err := strconv.ParseInt(strings.TrimSpace(string(size)), 10, 64)
		if err != nil || n < 0 || n > 8<<20 || total+n > 32<<20 {
			return ""
		}
		total += n
		data, err := gitops.Run(ctx, workspace, "", "", nil, "show", sha+":"+file)
		if err != nil {
			return ""
		}
		if security.Redact(string(data)) != string(data) {
			return ""
		}
		cache[file] = fmt.Sprintf("%x", sha256.Sum256(data))
		return cache[file]
	}
}

func caseCheckError(original, contract, collection, masking error) error {
	if errors.Is(original, context.DeadlineExceeded) {
		return original
	}
	if collection != nil || masking != nil {
		return &runner.InfrastructureError{Err: errors.Join(errors.New("coleta ou mascaramento de evidências incompleto"), original)}
	}
	var infrastructure *runner.InfrastructureError
	if errors.As(contract, &infrastructure) {
		return errors.Join(contract, original)
	}
	if original != nil {
		return original
	}
	return contract
}

func caseEvidenceSummary(result core.CheckResult) ([]string, bool) {
	if result.CaseResults != nil && result.CaseResults.ReportState == "valid" {
		return append([]string(nil), result.CaseResults.Evidence...), len(result.Artifacts) > len(result.CaseResults.Evidence)
	}
	var out []string
	bytes := 0
	for _, file := range result.Artifacts {
		if len(out) >= 20 || bytes+len(file) > 8<<10 {
			break
		}
		out = append(out, file)
		bytes += len(file)
	}
	return out, len(out) < len(result.Artifacts)
}

// Names declared before the case contract are not exact decisions on a case and
// signature. A narrow legacy waiver must not become permission for another
// failure. Whole-check decisions remain explicit only for non-granular tools;
// migration and exact incident decisions belong to phase 2C.
func legacyWholeCheckWaiver(d core.Demand, c core.CheckResult) bool {
	if c.CaseResults != nil && c.CaseResults.ReportState != "absent" {
		return false
	}
	if d.Preexisting == nil {
		return false
	}
	found := false
	for _, item := range d.Preexisting.Items {
		if !core.Contains(item.Checks, c.Name) {
			continue
		}
		if item.Decision != core.PreexistingIgnore || len(item.Cases) > 0 {
			return false
		}
		found = true
	}
	return found
}

// caseProof compares observations only when a declaration already names actual
// controller IDs and a prior candidate observation exists. It does not translate
// a model's legacy names into authorization. Runtime environment equivalence and
// decisions on incident scope are deliberately left to phases 2B/2C.
func caseProof(it core.PreexistingItem, current, candidate *core.CaseResults) (string, string) {
	if len(it.Cases) == 0 {
		return core.ProofNone, "o problema não delimita identificadores de casos observados"
	}
	for _, id := range it.Cases {
		if !strings.HasPrefix(id, core.CaseContract+":") {
			return core.ProofNone, "nomes legados não identificam uma falha exata por caso"
		}
	}
	if !core.ComparableCases(current, candidate) {
		return core.ProofNone, "faltam observações completas com suíte e configuração comparáveis"
	}
	// The observation is retained now. Baseline/environment equivalence is not an
	// authority the result schema can assert about its own execution.
	return core.ProofNone, "resultados por caso registrados; equivalência de ambiente e alcance da decisão ainda não comprovados"
}
