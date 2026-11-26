package runner

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
)

// Sources of consultation in a Windows VM (decision 31, phase 3). A VM cannot mount the shared
// copy of a source read-only the way a container does: the share is a folder the guest writes
// to, and the agent is an administrator inside the guest. So each source travels like the
// workspace, as tar parts written to the share from the shared copy (read only, in a stream)
// and extracted at the same time in the guest, to C:\w\fontes\<slug>, outside the workspace:
// nothing of it is in the patch, in the list of the workspace or in what the VM delivers.
//
// What the guest writes in C:\w\fontes never comes back. The shared copy on the controller is
// never in the share; the parts are disposable copies, removed by the guest once extracted and
// with the folder of the job in any case.
//
// A kept VM (pool.go) receives a source once: the controller records which sources it has, by
// slug and gitops.SourceKey (product, URL, commit and folders), and a later job of the demand
// only says "keep". A source whose key changed (new commit, other folders) is sent again and
// replaces the folder of its slug whole; a source the job does not have is removed. At the end
// of each job of a kept VM the guest compares every source with what it had right after the
// extraction (names, sizes and times); a source the job changed is forgotten by the controller,
// and the next job sends it again. The record only grows after the guest confirmed it.
//
// A source of compilation (phase 4) travels the same way to the folder its path leads to from
// C:\w\workspace (C:\w\<folder>), and goes also to the gates: once to the VM of a round of
// gates, and to a kept VM only when it does not hold it. Its key carries the path, so a source
// that moved is sent again; the guest records where each one is and removes the folder of the
// one the VM no longer has.

const (
	sourcesGuest   = `C:\w\fontes`      // where the guest finds each source: sourcesGuest\<slug>
	sourcePart     = "fonte.%s.%%d.tar" // parts of one source in the share (slug, then part)
	sourcesList    = "fontes.list"      // the sources the VM must hold: S (send) or K (keep), the slug and, for one of compilation, its folder under C:\w
	sourcesScript  = "fontes.ps1"       // puts the sources in place and checks them
	sourcesReady   = "fontes.ready"     // written by the guest once every source is in place
	sourceReady    = "fonte.%s.ready"   // written by the guest once that source is in place
	sourcesFailed  = "fontes.falha"     // the slug of the source the guest could not put in place
	sourcesVerify  = "fontes.verify"    // asks the guest to check the sources at the end of the job
	sourcesChecked = "fontes.check"     // the answer: slug, tab, "ok" or "changed"
	sourcesExit    = 94                 // exit status of a job whose sources did not reach the VM
)

//go:embed fontes.ps1
var sourcesPS1 string

// vmSource is a source a job of a VM must have.
type vmSource struct {
	slug, key string
	// dir is the shared extracted copy on the controller, read to build the parts; empty for a
	// source the VM keeps from an earlier job and that this job cannot send (a gate's).
	dir string
	// path is where the project expects a source of compilation ("../lib-comum"); empty for one
	// of consultation, which goes to C:\w\fontes\<slug>.
	path string
}

// stageSources are the sources of a stage, as a VM job needs them. The key of a source of
// compilation carries its path after a tab: the same copy elsewhere is another thing to hold.
func stageSources(sources []SourceCopy) []vmSource {
	out := make([]vmSource, 0, len(sources))
	for _, s := range sources {
		v := vmSource{slug: s.Slug, key: gitops.SourceKey(s.DemandSource), dir: s.Dir}
		if s.Build() {
			v.path = s.Path
			v.key += "\t" + s.Path
		}
		out = append(out, v)
	}
	return out
}

// keptSources are the sources a kept VM already has, for a job that does not send them (the
// sources of consultation, to a gate): the VM keeps them and checks them at the end.
func keptSources(had map[string]string) []vmSource {
	out := make([]vmSource, 0, len(had))
	for slug, key := range had {
		_, path, _ := strings.Cut(key, "\t")
		out = append(out, vmSource{slug: slug, key: key, path: path})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].slug < out[j].slug })
	return out
}

// gateSources are the sources of a gate of a kept VM: its sources of compilation, sent when the
// VM does not hold them, and the other sources the VM already has, kept.
func gateSources(build []SourceCopy, had map[string]string) []vmSource {
	want := stageSources(build)
	sent := map[string]bool{}
	for _, s := range want {
		sent[s.slug] = true
	}
	for _, s := range keptSources(had) {
		if !sent[s.slug] {
			want = append(want, s)
		}
	}
	return want
}

// guestFolder is where the guest puts a source: C:\w\fontes\<slug>, or for one of compilation
// the folder of its path (buildGuest).
func (s vmSource) guestFolder() string {
	if s.path != "" {
		return buildGuest(s.path)
	}
	return sourcesGuest + `\` + s.slug
}

// sourceSent is what one job did with one source, for the log.
type sourceSent struct {
	slug    string
	kept    bool // the VM already had it: nothing sent
	removed bool // the VM had it and the job does not: the guest removes it
	sent    packed
	took    time.Duration // to build the parts on the controller
	to      string        // the folder of a source of compilation; empty: C:\w\fontes\<slug>
}

// writeSources puts in the share of a job what makes C:\w\fontes of the VM hold exactly want:
// the parts of each source the VM does not have with that key (had: slug -> key of what the VM
// holds; nil for a new VM), the list and the script. verify asks the guest to check the sources
// at the end of the job (kept VMs). Without sources to hold or to remove nothing is written and
// the guest leaves C:\w\fontes alone. The parts are read from the shared copy, which is never
// written.
func writeSources(ctx context.Context, share string, want []vmSource, had map[string]string, verify bool) ([]sourceSent, error) {
	if len(want) == 0 && len(had) == 0 {
		return nil, nil
	}
	var list bytes.Buffer
	var done []sourceSent
	seen := map[string]bool{}
	var paths []string
	for _, s := range want {
		// The slug names a folder of the guest and files of the share.
		if err := core.ValidateSlug(s.slug); err != nil || seen[s.slug] {
			return nil, fmt.Errorf("fonte de consulta com identificador inválido ou repetido para a VM: %q", s.slug)
		}
		seen[s.slug] = true
		// The folder of a source of compilation, checked again at the delivery (core.BuildPath).
		line := "\t" + s.slug
		if s.path != "" {
			if p, err := core.BuildPath(s.path); err != nil || p != s.path {
				return nil, fmt.Errorf("fonte de compilação %s: caminho recusado na entrega: %q", s.slug, s.path)
			}
			paths = append(paths, s.path)
			line += "\t" + strings.TrimPrefix(s.guestFolder(), `C:\w\`)
		}
		if err := core.CheckBuildPaths(paths); err != nil {
			return nil, errors.New("fontes de compilação recusadas na entrega: " + err.Error())
		}
		if had[s.slug] == s.key {
			fmt.Fprintf(&list, "K%s\r\n", line)
			done = append(done, sourceSent{slug: s.slug, kept: true})
			continue
		}
		if s.dir == "" {
			return nil, fmt.Errorf("fonte de consulta %s: a VM não a tem e não há cópia para enviar", s.slug)
		}
		started := time.Now()
		sent, err := packTree(ctx, s.dir, share, packing{part: fmt.Sprintf(sourcePart, s.slug)})
		if err != nil {
			return nil, fmt.Errorf("empacotar a fonte de consulta %s para a VM: %w", s.slug, err)
		}
		fmt.Fprintf(&list, "S%s\r\n", line)
		sentSource := sourceSent{slug: s.slug, sent: sent, took: time.Since(started)}
		if s.path != "" {
			sentSource.to = s.guestFolder()
		}
		done = append(done, sentSource)
	}
	for _, s := range keptSources(had) {
		if !seen[s.slug] {
			done = append(done, sourceSent{slug: s.slug, removed: true})
		}
	}
	files := map[string][]byte{sourcesScript: crlf(sourcesPS1), sourcesList: list.Bytes()}
	if verify {
		files[sourcesVerify] = nil
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(share, name), body, 0600); err != nil {
			return nil, err
		}
	}
	return done, nil
}

// reportSources tells, in the log of the stage and in the controller's, which sources went to the
// VM and how long building them took; the guest prints how long it took to extract each one.
func reportSources(out io.Writer, vm string, done []sourceSent) {
	if len(done) == 0 {
		return
	}
	var parts []string
	fields := []any{"vm", vm}
	for _, s := range done {
		switch {
		case s.removed:
			parts = append(parts, s.slug+" retirada da VM")
			fields = append(fields, s.slug, "retirada")
		case s.kept:
			parts = append(parts, s.slug+" já estava na VM, no mesmo commit")
			fields = append(fields, s.slug, "mantida")
		default:
			took := s.took.Round(100 * time.Millisecond)
			where := ""
			if s.to != "" {
				where = " para " + s.to
			}
			parts = append(parts, fmt.Sprintf("%s enviada%s (%d arquivos, %.1f MB, empacotada em %s)", s.slug, where, s.sent.files, float64(s.sent.bytes)/(1<<20), took))
			fields = append(fields, s.slug, fmt.Sprintf("enviada: %d arquivos, %d bytes, empacotada em %s", s.sent.files, s.sent.bytes, took))
		}
	}
	slog.Info("Fontes de consulta para a VM", fields...)
	fmt.Fprintf(out, "[Praxis] Fontes de consulta na VM (%s): %s.\n", sourcesGuest, strings.Join(parts, "; "))
}

// sourceFailure names the source a job could not put in place, when the guest said which one.
// The name read from the share is only used when it is one of the sources of the job.
func sourceFailure(share string, want []vmSource, err error) error {
	if err == nil {
		return nil
	}
	b, e := os.ReadFile(filepath.Join(share, sourcesFailed))
	if e != nil {
		return err
	}
	slug := strings.TrimSpace(string(b))
	for _, s := range want {
		if s.slug == slug {
			return fmt.Errorf("fonte de consulta %s não foi entregue na VM: %w", slug, err)
		}
	}
	return fmt.Errorf("as fontes de consulta não foram preparadas na VM: %w", err)
}

// checkedSources is what the VM holds intact after a job: the sources of the job the guest
// checked and found as they were extracted. Without the answer (a job that did not get to the
// end) it is nothing: the next job sends everything again.
func checkedSources(share string, want []vmSource) map[string]string {
	held := map[string]string{}
	raw, err := os.ReadFile(filepath.Join(share, sourcesChecked))
	if err != nil {
		return held
	}
	ok := map[string]bool{}
	for _, line := range strings.Split(strings.TrimPrefix(string(raw), "\xef\xbb\xbf"), "\n") {
		if slug, state, found := strings.Cut(strings.TrimRight(line, "\r"), "\t"); found && state == "ok" {
			ok[slug] = true
		}
	}
	for _, s := range want {
		if ok[s.slug] {
			held[s.slug] = s.key
		}
	}
	return held
}

// sourcePhases adds to the log of the phases of a VM job how long the guest took to put each
// source in place, from the marks it wrote after the workspace (in). ready is when every source
// was in place; zero without sources.
func sourcePhases(share string, in time.Time) (fields []any, ready time.Time) {
	marks, _ := filepath.Glob(filepath.Join(share, fmt.Sprintf(sourceReady, "*")))
	type mark struct {
		slug string
		at   time.Time
	}
	var list []mark
	for _, m := range marks {
		if info, err := os.Stat(m); err == nil {
			list = append(list, mark{strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m), "fonte."), ".ready"), info.ModTime()})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].at.Before(list[j].at) })
	previous := in
	for _, m := range list {
		fields = append(fields, "fonte_"+m.slug, m.at.Sub(previous).Round(time.Second).String())
		previous = m.at
	}
	if info, err := os.Stat(filepath.Join(share, sourcesReady)); err == nil {
		ready = info.ModTime()
		fields = append(fields, "fontes_entrada", ready.Sub(in).Round(time.Second).String())
	}
	return fields, ready
}

// takeSources returns what a kept VM holds in C:\w\fontes and forgets it until the job in progress
// confirms what it holds after it (holdSources): a job that fails half way leaves nothing behind
// that the controller would trust.
func (w *WinVM) takeSources(v *poolVM) map[string]string {
	w.pmu.Lock()
	defer w.pmu.Unlock()
	had := v.sources
	v.sources = map[string]string{}
	return had
}

// holdSources records what the job of a kept VM left in C:\w\fontes, as the guest checked it.
func (w *WinVM) holdSources(v *poolVM, job string, want []vmSource) {
	held := checkedSources(job, want)
	w.pmu.Lock()
	v.sources = held
	w.pmu.Unlock()
}
