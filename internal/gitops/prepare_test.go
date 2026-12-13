package gitops

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
)

func normalRemote(t *testing.T, base string) *testRemote {
	r := newTestRemote(t)
	r.d.Kind = core.Bug
	r.d.Test = nil
	r.d.Branch = ""
	r.d.Product.BaseBranch = base
	return r
}

func intent(t *testing.T, r *testRemote, test bool) preparation {
	t.Helper()
	var dir, base, target string
	var err error
	if test {
		dir, base, err = r.g.fetchTest(r.ctx, r.d, "")
		if err == nil {
			target, err = testBase(r.ctx, dir, r.d, base)
		}
	} else {
		dir, err = r.g.fetch(r.ctx, r.d.Product, "")
		if err == nil {
			b, e := Run(r.ctx, dir, "", "", nil, "rev-parse", "origin/"+r.d.Product.BaseBranch)
			err = e
			base = strings.TrimSpace(string(b))
			target = r.target
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	p := preparation{Version: 1, DemandID: r.d.ID, Repo: r.d.Product.RepoURL, BaseBranch: r.d.Product.BaseBranch, TargetBranch: r.d.Product.TargetBranch, Base: base, Target: target, Candidate: base, Branch: core.LocalBranch(r.d.ID), Sources: []core.DemandSource{{Slug: "frozen", Commit: "frozen-source"}}, Provenance: &core.GitProvenance{Version: 1, OriginSHA: base, InitialTargetSHA: target}}
	if test {
		p.TestBranch, p.Branch = r.d.Test.Branch, r.d.Test.Branch
	}
	file, _ := r.g.preparationFile(r.d.ID)
	if err = writePreparation(file, p); err != nil {
		t.Fatal(err)
	}
	return p
}

func applyFile(t *testing.T, r *testRemote, name, text string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "snapshot")
	base, err := Snapshot(r.ctx, r.d.Workspace, r.d.CandidateSHA, r.d.CandidateSHA, dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, name), []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
	patch, _, err := Changes(r.ctx, dir, base)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.g.Apply(r.ctx, r.d, patch, "controller delivery"); err != nil {
		t.Fatal(err)
	}
}

func TestPrepareRecoversFrozenIntentAndPartialCheckout(t *testing.T) {
	for _, step := range []string{"intent", "branch", "checkout", "checkout_lock"} {
		t.Run(step, func(t *testing.T) {
			r := normalRemote(t, "main")
			p := intent(t, r, false)
			dir := r.g.repo(r.d.Product)
			work := filepath.Join(r.g.Root, "worktrees", r.d.ID)
			if step == "branch" {
				if _, err := Run(r.ctx, dir, "", "", nil, "branch", core.LocalBranch(r.d.ID), p.Base); err != nil {
					t.Fatal(err)
				}
			}
			if step == "checkout" || step == "checkout_lock" {
				if _, err := Run(r.ctx, dir, "", "", nil, "worktree", "add", "--no-checkout", "-b", core.LocalBranch(r.d.ID), work, p.Base); err != nil {
					t.Fatal(err)
				}
				if step == "checkout_lock" {
					gd, err := Run(r.ctx, work, "", "", nil, "rev-parse", "--absolute-git-dir")
					if err != nil {
						t.Fatal(err)
					}
					if err = os.WriteFile(filepath.Join(strings.TrimSpace(string(gd)), "index.lock"), []byte("interrupted index"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			r.write("main", "advanced.txt", "advance", "remote advances after failure")
			if err := r.g.Prepare(r.ctx, r.d, ""); err != nil {
				t.Fatal(err)
			}
			if r.d.BaseSHA != p.Base || r.d.TargetSHA != p.Target || r.d.CandidateSHA != p.Base || r.d.Sources[0].Commit != "frozen-source" {
				t.Fatal("references drifted", r.d)
			}
			if err := cleanWorktree(r.ctx, work); err != nil {
				t.Fatal(err)
			}
			// A ready retry does not require a fetch or an available remote.
			if err := os.Rename(r.dir, r.dir+"-offline"); err != nil {
				t.Fatal(err)
			}
			if err := r.g.Prepare(r.ctx, r.d, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPreparePreservesIndexOnlyChangesInIncompleteCheckout(t *testing.T) {
	r := normalRemote(t, "main")
	p := intent(t, r, false)
	work := filepath.Join(r.g.Root, "worktrees", r.d.ID)
	if _, err := Run(r.ctx, r.g.repo(r.d.Product), "", "", nil, "worktree", "add", "-b", core.LocalBranch(r.d.ID), work, p.Base); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(work, "app.go"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(work, "app.go"), []byte("staged valid work"), 0600)
	Run(r.ctx, work, "", "", nil, "add", "app.go")
	os.WriteFile(filepath.Join(work, "app.go"), original, 0600)
	if err = r.g.Prepare(r.ctx, r.d, ""); err == nil || !strings.Contains(err.Error(), "índice") {
		t.Fatal(err)
	}
	out, err := Run(r.ctx, work, "", "", nil, "show", ":app.go")
	if err != nil || string(out) != "staged valid work" {
		t.Fatal("staged data lost", string(out), err)
	}
}

func TestPrepareRefusesUnownedOrModifiedPathsWithoutPublishingFields(t *testing.T) {
	for _, kind := range []string{"directory", "branch", "partial_changed", "foreign_repo", "wrong_branch", "ready_dirty"} {
		t.Run(kind, func(t *testing.T) {
			r := normalRemote(t, "main")
			work := filepath.Join(r.g.Root, "worktrees", r.d.ID)
			switch kind {
			case "directory":
				os.MkdirAll(work, 0700)
				os.WriteFile(filepath.Join(work, "valid-code.txt"), []byte("keep"), 0600)
			case "branch":
				dir, err := r.g.fetch(r.ctx, r.d.Product, "")
				if err != nil {
					t.Fatal(err)
				}
				Run(r.ctx, dir, "", "", nil, "branch", core.LocalBranch(r.d.ID), r.target)
			case "partial_changed":
				p := intent(t, r, false)
				Run(r.ctx, r.g.repo(r.d.Product), "", "", nil, "worktree", "add", "--no-checkout", "-b", core.LocalBranch(r.d.ID), work, p.Base)
				os.WriteFile(filepath.Join(work, "app.go"), []byte("keep change"), 0600)
			case "foreign_repo":
				intent(t, r, false)
				os.MkdirAll(filepath.Dir(work), 0700)
				Run(r.ctx, "", "", "", nil, "clone", r.dir, work)
			default:
				if err := r.g.Prepare(r.ctx, r.d, ""); err != nil {
					t.Fatal(err)
				}
				if kind == "wrong_branch" {
					Run(r.ctx, work, "", "", nil, "checkout", "-b", "outside")
				} else {
					os.WriteFile(filepath.Join(work, "app.go"), []byte("keep change"), 0600)
				}
			}
			before, _ := json.Marshal(r.d)
			if err := r.g.Prepare(r.ctx, r.d, ""); err == nil {
				t.Fatal("accepted", kind)
			}
			after, _ := json.Marshal(r.d)
			if string(before) != string(after) {
				t.Fatal("published partial fields")
			}
			if kind == "partial_changed" || kind == "ready_dirty" {
				b, _ := os.ReadFile(filepath.Join(work, "app.go"))
				if string(b) != "keep change" {
					t.Fatal("overwrote code")
				}
			}
		})
	}
}

func TestPrepareMigratesLegacyPartialWithoutInventingOrigin(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "without worktree", true: "with worktree"}[existing], func(t *testing.T) {
			r := normalRemote(t, "main")
			if existing {
				if err := r.g.Prepare(r.ctx, r.d, ""); err != nil {
					t.Fatal(err)
				}
				file, _ := r.g.preparationFile(r.d.ID)
				os.Remove(file)
			} else {
				if _, err := r.g.fetch(r.ctx, r.d.Product, ""); err != nil {
					t.Fatal(err)
				}
				r.d.Workspace = filepath.Join(r.g.Root, "worktrees", r.d.ID)
				r.d.BaseSHA, r.d.TargetSHA = r.target, r.target
			}
			r.d.CandidateSHA = ""
			r.d.GitProvenance = nil
			if err := r.g.Prepare(r.ctx, r.d, ""); err != nil {
				t.Fatal(err)
			}
			if r.d.CandidateSHA != r.target || !r.d.GitProvenance.Legacy || r.d.GitProvenance.OriginSHA != "" {
				t.Fatal(r.d)
			}
		})
	}
}

func TestPrepareRecoversRecordedCommitButNeverExternalHead(t *testing.T) {
	r := normalRemote(t, "main")
	if err := r.g.Prepare(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	old := *r.d
	applyFile(t, r, "own.txt", "own")
	newSHA := r.d.CandidateSHA
	old.Sources = []core.DemandSource{{Slug: "linked", Commit: "new-linked-source"}}
	if err := r.g.Prepare(r.ctx, &old, ""); err != nil {
		t.Fatal(err)
	}
	if old.CandidateSHA != newSHA || len(old.GitProvenance.Commits) != 1 || old.Sources[0].Commit != "new-linked-source" {
		t.Fatal(old)
	}
	Run(r.ctx, old.Workspace, "", "", nil, "commit", "--allow-empty", "-m", "external")
	if err := r.g.Prepare(r.ctx, &old, ""); err == nil {
		t.Fatal("external HEAD adopted")
	}
}

func TestPrepareTestAndSyncRecoverWithoutRefreezing(t *testing.T) {
	r := newTestRemote(t)
	p := intent(t, r, true)
	r.write("feature/1674", "later.txt", "later", "later human commit")
	if err := r.g.PrepareTest(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	if r.d.Test.HeadSHA != p.Base {
		t.Fatal("frozen head drifted")
	}
	old := *r.d
	testCopy := *r.d.Test
	old.Test = &testCopy
	if _, _, err := r.g.SyncTest(r.ctx, r.d, ""); err != nil {
		t.Fatal(err)
	}
	if err := r.g.PrepareTest(r.ctx, &old, ""); err != nil {
		t.Fatal(err)
	}
	if old.CandidateSHA != r.d.CandidateSHA || old.Test.HeadSHA != r.d.Test.HeadSHA || !reflect.DeepEqual(old.GitProvenance, r.d.GitProvenance) {
		t.Fatal("lost synced state")
	}
}
