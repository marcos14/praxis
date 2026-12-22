package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/runner"
)

// The adapter goes with the controller (decision 87), with real containers. Each test builds a
// temporary image of a product from praxis-runner:test whose own adapter could never run the
// stage, and runs demands on it: they work only because the container runs the adapter of this
// controller, mounted over the one of the image. The image is removed at the end.

// adapterImage builds praxis-test-adapter-<id> from praxis-runner:test with the lines of
// Dockerfile given, run as root.
func adapterImage(t *testing.T, lines ...string) string {
	t.Helper()
	name := "praxis-test-adapter-" + core.ID()[:10]
	dockerfile := "FROM praxis-runner:test\nUSER root\n" + strings.Join(lines, "\n") + "\nUSER 1000:1000\n"
	cmd := exec.Command("docker", "build", "-q", "-t", name, "-")
	cmd.Stdin = strings.NewReader(dockerfile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build of the image of the test: %v\n%s", err, out)
	}
	t.Cleanup(func() { exec.Command("docker", "rmi", "-f", name).Run() })
	return name
}

// adapterDemand runs a demand on image from the analysis to the review, with a tester whose
// first report the controller refuses and the agent corrects in the session of the stage
// (decision 84): the stage and the reopening of its session both need the adapter of the
// controller.
func adapterDemand(t *testing.T, image string) {
	t.Helper()
	e, d, a, _, _ := fixture(t)
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	d.Product.RunnerImage = image
	d.Product.Checks = []core.Check{{Name: "Unit", Kind: "unit", Command: "node --test", TimeoutSeconds: 60}}
	d.Description += " [parecer-recusado]"
	for d.Stage != core.Review {
		stage := d.Stage
		if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
			t.Fatalf("%s: %v", stage, err)
		}
		e.Store.Put("demand", d.ID, d)
	}
	run := lastRun(t, e, d)
	if run.Stage != core.Testing || run.Status != "passed" || len(run.Repairs) != 1 || run.Repairs[0].Result != "corrected" {
		t.Fatalf("%s %s %+v", run.Stage, run.Status, run.Repairs)
	}
}

// An image built before the adapter changed: its adapter is an old one (here, one that only
// fails) and its entrypoint is of its own. The stages, the reopening of a session and the check
// of the environment of the product (decision 86, which the old adapters did not know) all run.
func TestDockerImageWithAnOldAdapterRunsTheOneOfTheController(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	image := adapterImage(t,
		`RUN printf 'console.error("adaptador antigo da imagem"); process.exit(97);\n' > /opt/praxis/adapter.mjs`,
		`ENTRYPOINT ["/bin/false"]`)
	adapterDemand(t, image)

	e, d, a, _, _ := fixture(t)
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	d.Product.RunnerImage = image
	var p core.Product
	if err := e.Store.Get("product", d.ProductID, &p); err != nil {
		t.Fatal(err)
	}
	p.EnvironmentCheck, p.EnvironmentCheckSeconds = `echo "base fora do ar"; exit 3`, 30
	if err := e.Store.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	err := e.Step(context.Background(), d, stageAgent(a, d.Stage))
	var down *runner.EnvironmentError
	if !errors.As(err, &down) || down.Exit != 3 || down.Output != "base fora do ar\n" {
		t.Fatalf("%v %+v", err, down)
	}
}

// An image of a product without the adapter at all.
func TestDockerImageWithoutTheAdapterRunsTheOneOfTheController(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	adapterDemand(t, adapterImage(t, `RUN rm -f /opt/praxis/adapter.mjs`, `ENTRYPOINT ["/bin/false"]`))
}

// An image without /opt: the mount of a file creates its folders in a read-only container.
func TestDockerImageWithoutOptRunsTheAdapterOfTheController(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	adapterDemand(t, adapterImage(t,
		`RUN mv /opt/praxis/fake-cli.mjs /usr/local/lib/fake-cli.mjs && ln -sf /usr/local/lib/fake-cli.mjs /usr/local/bin/claude && ln -sf /usr/local/lib/fake-cli.mjs /usr/local/bin/codex && rm -rf /opt`))
}

// The web search option of the privacy section (decision 109) reaches the adapter in a real
// container: the harness of the test image refuses a run whose tools do not follow the request (the
// other Docker tests run with the option off, and it refuses the web tools there).
func TestDockerWebSearchOptionReachesTheAdapter(t *testing.T) {
	if os.Getenv("PRAXIS_DOCKER_TEST") != "1" {
		t.Skip("explicit Docker integration test; build test/runner.Dockerfile first")
	}
	e, d, a, _, _ := fixture(t)
	e.Runner = &runner.Docker{Root: e.Root, Instance: "test" + core.ID()[:8]}
	var p core.Product
	if err := e.Store.Get("product", d.ProductID, &p); err != nil {
		t.Fatal(err)
	}
	p.Privacy = &core.Privacy{WebSearch: true}
	if err := e.Store.Put("product", p.ID, p); err != nil {
		t.Fatal(err)
	}
	if err := e.Step(context.Background(), d, stageAgent(a, d.Stage)); err != nil {
		t.Fatal(err)
	}
	if run := lastRun(t, e, d); run.Stage != core.Analysis || run.Status != "passed" || d.Stage != core.Development {
		t.Fatalf("%s %s %s", run.Stage, run.Status, d.Stage)
	}
}
