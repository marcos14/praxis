package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Navigation gate of a web product in a real hardened container: the example product
// (testdata/web: a customer CRUD in Node and its Playwright suite, with one case that fails on
// purpose) runs with `navegar executar`, with the live screen on. Checks the cases, the failure
// with its screenshot, the evidence moved to the run's artifacts, the progress streamed while
// the gate runs and frames of the live screen received through the controller's VNC client.
//
//	docker build -f deploy/runner.Dockerfile -t praxis-runner:local .
//	docker build -f test/runner.Dockerfile -t praxis-runner:test .
//	PRAXIS_DOCKER_TEST=1 [PRAXIS_DOCKER_TEST_EVIDENCE=<pasta>] go test -v ./internal/runner -run TestDockerBrowserGate -count=1
func TestDockerBrowserGate(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build deploy/runner.Dockerfile and test/runner.Dockerfile first")
	}
	root := t.TempDir()
	instance := "web" + core.ID()[:8]
	hub := &ScreenHub{}
	d := &Docker{Root: root, Instance: instance, Screens: hub}
	gates := filepath.Join(root, "runs", "r1", "gates")
	if err := os.CopyFS(gates, os.DirFS(filepath.Join("testdata", "web"))); err != nil {
		t.Fatal(err)
	}
	// As the snapshot of the engine leaves it: the gate runs as uid 1000, and a test that runs as
	// root would otherwise hand it a folder it cannot write.
	if err := gitops.StageWritable(gates); err != nil {
		t.Fatal(err)
	}
	check := core.Check{Name: "navegacao", Kind: "browser", TimeoutSeconds: 600, Command: "navegar executar --lento 300"}
	demand := core.Demand{ID: "demanda-web", ProductID: "produto-web", Product: core.Product{RunnerImage: "praxis-runner:test", Checks: []core.Check{check}}}

	// Viewer of the live screen, as the panel route does it (Screen.Frame).
	var mu sync.Mutex
	var frames [][]byte
	var screen ScreenInfo
	done := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		var version int64
		for {
			select {
			case <-done:
				return
			default:
			}
			info := hub.ForDemand(demand.ID)
			if info == nil {
				time.Sleep(200 * time.Millisecond)
				continue
			}
			mu.Lock()
			screen = *info
			mu.Unlock()
			s := hub.Get(info.ID)
			if s == nil {
				continue
			}
			frame, v, err := s.Frame(context.Background(), version, 2*time.Second)
			if err == ErrScreenEnded {
				return
			}
			if frame != nil {
				version = v
				mu.Lock()
				frames = append(frames, frame)
				mu.Unlock()
			}
		}
	}()

	live := &timedLines{}
	start := time.Now()
	res, err := d.Check(context.Background(), demand, gates, check, live)
	elapsed := time.Since(start)
	close(done)
	<-watched
	t.Logf("%s: %v\n%s", elapsed.Round(time.Second), err, res.Output)
	output := filepath.Join(root, "runs", "r1", "output")
	files, summary, cerr := CollectEvidence(gates, output, 1, res.Name)
	res.Artifacts = files
	caseErr := NormalizeCases(&res, demand.ProductID, output, nil, false, nil)
	if caseErr == nil || res.CaseResults.State != "complete" || len(res.CaseResults.Cases) != 6 || len(res.CaseResults.FailedIDs()) != 1 || res.CaseResults.Counts.Passed != 5 || res.CaseResults.Counts.NotRun != 0 {
		t.Fatalf("normalized browser observations: %+v / %v", res.CaseResults, caseErr)
	}
	for _, observed := range res.CaseResults.Cases {
		if observed.CaseID == "" || len(observed.Evidence) == 0 || observed.Status == "failed" && observed.Signature == "" {
			t.Fatalf("incomplete case %+v", observed)
		}
	}
	keep := os.Getenv("PRAXIS_DOCKER_TEST_EVIDENCE")
	if keep != "" {
		os.RemoveAll(keep)
		os.CopyFS(keep, os.DirFS(filepath.Join(output, "gates")))
		os.WriteFile(filepath.Join(keep, "saida-do-gate.txt"), []byte(res.Output), 0600)
		mu.Lock()
		for i, f := range frames {
			if i%max(1, len(frames)/8) == 0 || i == len(frames)-1 {
				os.WriteFile(filepath.Join(keep, fmt.Sprintf("tela-ao-vivo-%03d.jpg", i)), f, 0600)
			}
		}
		mu.Unlock()
	}
	if cerr != nil {
		t.Fatal(cerr)
	}
	if out, _ := exec.Command("docker", "ps", "-aq", "--filter", "label=praxis.instance="+instance).Output(); strings.TrimSpace(string(out)) != "" {
		t.Fatal("container left behind: " + string(out))
	}
	if kits, _ := filepath.Glob(filepath.Join(root, "runs", "r1", "navegador-*")); len(kits) > 0 {
		t.Fatal("tool copy left behind", kits)
	}
	t.Logf("%d evidências: %v", len(files), files)

	// The gate fails because of the deliberate case, and only because of it.
	if err == nil || res.Passed {
		t.Fatal("the failing case did not fail the gate")
	}
	for _, want := range []string{"Tela ao vivo ligada", "REPROVADO - 6 caso(s): 5 aprovado(s), 1 com falha", "caso propositalmente falho", `Received: "Total: 1 cliente(s)"`,
		"[navegar] -> Caso: inclui um cliente", `[navegar]    ok     Fill "Maria Silva" getByLabel('Nome')`, "Conferência: lista com a cliente incluída"} {
		if !strings.Contains(res.Output, want) {
			t.Fatal("gate output misses " + want)
		}
	}
	if !strings.Contains(summary, "REPROVADO") || !strings.Contains(summary, "print: prints/") {
		t.Fatal("evidence summary", summary)
	}
	// Progress reached the live output while the gate ran, not only at the end.
	live.mu.Lock()
	first := time.Time{}
	for i, line := range live.lines {
		if strings.Contains(line, "-> Caso: abre a tela vazia") {
			first = live.at[i]
		}
	}
	live.mu.Unlock()
	if first.IsZero() || time.Since(first) < 5*time.Second {
		t.Fatal("progress was not streamed while the gate ran")
	}
	var s struct {
		Situacao string
		Casos    struct{ Total, Aprovados, Falhas int }
		Detalhe  []struct {
			Caso, Situacao string
			Prints         []string
		} `json:"casos_detalhe"`
		Relatorio, Xunit string
	}
	b, err := os.ReadFile(filepath.Join(output, "gates", "01-navegacao", "resumo.json"))
	if err != nil || json.Unmarshal(b, &s) != nil {
		t.Fatal("resumo.json", err)
	}
	if s.Situacao != "reprovado" || s.Casos.Total != 6 || s.Casos.Aprovados != 5 || s.Casos.Falhas != 1 || s.Relatorio != "relatorio/index.html" || s.Xunit != "xunit.xml" {
		t.Fatalf("%+v", s)
	}
	var shot string
	for _, c := range s.Detalhe {
		if c.Situacao == "reprovado" && c.Caso == "caso propositalmente falho" && len(c.Prints) > 0 {
			shot = c.Prints[len(c.Prints)-1]
		}
	}
	if !strings.Contains(shot, "FALHA") {
		t.Fatal("the failure has no screenshot", s.Detalhe)
	}
	f, err := os.Open(filepath.Join(output, "gates", "01-navegacao", filepath.FromSlash(shot)))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil || img.Bounds().Dx() < 800 || distinctColors(img) < 20 {
		t.Fatal("blank failure screenshot", err)
	}
	joined := strings.Join(files, ",")
	for _, want := range []string{"xunit.xml", "resumo.json", "resumo.txt", "relatorio/index.html", ".webm", ".zip"} {
		if !strings.Contains(joined, want) {
			t.Fatal("artifact missing: " + want)
		}
	}
	if x, _ := os.ReadFile(filepath.Join(output, "gates", "01-navegacao", "xunit.xml")); !bytes.Contains(x, []byte(`failures="1"`)) {
		t.Fatal("xunit does not report the failure")
	}

	// Live screen: frames of the browser came through the bridge, and the screen went away
	// with the container.
	mu.Lock()
	defer mu.Unlock()
	t.Logf("tela ao vivo: %+v, %d quadros", screen, len(frames))
	if screen.Source != "browser" || screen.Kind != "gate" || screen.Gate != "navegacao" {
		t.Fatalf("screen info %+v", screen)
	}
	if len(frames) < 5 {
		t.Fatalf("only %d frames of the live screen", len(frames))
	}
	best := 0
	for _, frame := range frames {
		img, err := jpeg.Decode(bytes.NewReader(frame))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != 1280 || img.Bounds().Dy() != 800 {
			t.Fatalf("frame %v", img.Bounds())
		}
		best = max(best, distinctColors(img))
	}
	if best < 20 {
		t.Fatal("the live screen never showed the browser")
	}
	if hub.ForDemand(demand.ID) != nil {
		t.Fatal("screen still listed after the gate")
	}
}
