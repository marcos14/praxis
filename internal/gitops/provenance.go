package gitops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/marcos14/praxis/internal/core"
)

func changedNames(ctx context.Context, dir, from, to string) ([]string, error) {
	b, err := Run(ctx, dir, "", "", nil, "diff", "--name-only", "-z", from, to)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, name := range strings.Split(string(b), "\x00") {
		if name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

func addFiles(to []string, files ...string) []string {
	for _, file := range files {
		if !core.Contains(to, file) {
			to = append(to, file)
		}
	}
	sort.Strings(to)
	return to
}

// Scope does not attribute ancestry to the demand. Its own files are the union
// of first-parent patches of commits explicitly recorded by this controller.
// The final patch retains ALL changes proposed by the PR, including unknown ones.
func (g *Git) Scope(ctx context.Context, d core.Demand) (*core.ChangeScope, error) {
	if !core.Prepared(d) {
		return nil, errors.New("preparo incompleto para conferir proveniência")
	}
	dir := g.repo(d.Product)
	out, err := Run(ctx, dir, "", "", nil, "merge-base", d.TargetSHA, d.CandidateSHA)
	if err != nil {
		return nil, err
	}
	s := &core.ChangeScope{CandidateSHA: d.CandidateSHA, TargetSHA: d.TargetSHA, FinalBaseSHA: strings.TrimSpace(string(out))}
	s.FinalFiles, err = changedNames(ctx, dir, s.FinalBaseSHA, d.CandidateSHA)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	p := d.GitProvenance
	if p == nil || p.Legacy || p.OriginSHA == "" {
		s.OriginUnknown = true
	} else {
		s.OriginSHA, s.InitialTargetSHA = p.OriginSHA, p.InitialTargetSHA
		common, err := Run(ctx, dir, "", "", nil, "merge-base", d.TargetSHA, p.OriginSHA)
		if err != nil {
			return nil, err
		}
		inherited, err := changedNames(ctx, dir, strings.TrimSpace(string(common)), p.OriginSHA)
		if err != nil {
			return nil, err
		}
		// Only inherited paths still represented in the PR can require a scope
		// decision. Target changes already merged elsewhere do not block it.
		for _, file := range inherited {
			if core.Contains(s.FinalFiles, file) {
				s.InheritedFiles = append(s.InheritedFiles, file)
			}
		}
	}
	if p != nil {
		for _, c := range p.Commits {
			if _, err := Run(ctx, dir, "", "", nil, "merge-base", "--is-ancestor", c.SHA, d.CandidateSHA); err != nil {
				continue
			}
			parents, err := Run(ctx, dir, "", "", nil, "rev-list", "--parents", "-n", "1", c.SHA)
			if err != nil {
				return nil, err
			}
			fields := strings.Fields(string(parents))
			fastForward := (c.Kind == "target" || c.Kind == "restart") && (c.SHA == c.Target || c.SHA == c.Parent)
			if !fastForward && (len(fields) < 2 || fields[1] != c.Parent) {
				s.Unknown = true
				continue
			}
			files, err := changedNames(ctx, dir, c.Parent, c.SHA)
			if err != nil {
				return nil, err
			}
			switch c.Kind {
			case "demand":
				if len(fields) != 2 {
					s.Unknown = true
					continue
				}
				s.OwnCommits = append(s.OwnCommits, c)
				s.OwnFiles = addFiles(s.OwnFiles, files...)
			case "target", "restart":
				if c.Target == "" {
					continue
				}
				if _, err := Run(ctx, dir, "", "", nil, "merge-base", "--is-ancestor", c.Target, c.SHA); err != nil {
					s.Unknown = true
					continue
				}
				s.TargetCommits = append(s.TargetCommits, c)
				s.TargetFiles = addFiles(s.TargetFiles, files...)
			default:
				s.Unknown = true
				continue
			}
			// A no-op integration records observation, not authorship of the
			// existing HEAD. In particular it cannot bless an unknown legacy commit.
			if c.Kind == "demand" || c.SHA != c.Parent {
				known[c.SHA] = true
			}
		}
	}
	args := []string{"rev-list", d.CandidateSHA, "^" + d.TargetSHA}
	if s.OriginSHA != "" {
		args = append(args, "^"+s.OriginSHA)
	}
	out, err = Run(ctx, dir, "", "", nil, args...)
	if err != nil {
		return nil, err
	}
	for _, sha := range strings.Fields(string(out)) {
		if !known[sha] {
			s.Unknown = true
		}
	}
	s.NeedsDecision = len(s.FinalFiles) > 0 && (s.Unknown || len(s.InheritedFiles) > 0)
	// Commit IDs bind the trees, recorded parents and merge contents. The file
	// lists make this exact same scope reviewable without trusting a model.
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(b)
	s.Fingerprint = hex.EncodeToString(h[:])
	return s, nil
}

func (g *Git) ReviewDiff(ctx context.Context, d core.Demand) ([]byte, error) {
	if core.Manual(d) {
		return Run(ctx, g.repo(d.Product), "", "", nil, "diff", "--binary", d.TargetSHA, d.CandidateSHA)
	}
	s, err := g.Scope(ctx, d)
	if err != nil {
		return nil, err
	}
	return Run(ctx, g.repo(d.Product), "", "", nil, "diff", "--binary", s.FinalBaseSHA, d.CandidateSHA)
}
