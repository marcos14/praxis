package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestObservationPreservesHermeticGateBinding(t *testing.T) {
	root, executor, demand := fakeReuseDocker(t)
	ctx, cacheIdentity, err := executor.PrepareGateReuse(context.Background(), demand)
	if err != nil {
		t.Fatal(err)
	}
	// A health observation cannot inspect a moved tag again or turn the network
	// back on after cache eligibility fixed the image and required isolation.
	if err := os.WriteFile(filepath.Join(root, "image"), []byte("sha256:"+strings.Repeat("b", 64)+"|linux|amd64|null\n"), 0600); err != nil {
		t.Fatal(err)
	}
	observed, identity, image, err := executor.PrepareObservation(ctx, demand, false)
	if err != nil || identity != cacheIdentity || image != "sha256:"+strings.Repeat("a", 64) {
		t.Fatal("observation changed the established image or identity", err)
	}
	workspace := filepath.Join(root, "runs", "observed", "gates")
	if err := os.MkdirAll(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if result, err := executor.Check(observed, demand, workspace, demand.Product.Checks[0], nil); err != nil || !result.Passed {
		t.Fatal(result, err)
	}
	created, err := os.ReadFile(filepath.Join(root, "create"))
	if err != nil || !strings.Contains(string(created), "\n--network=none\n") || !strings.Contains(string(created), "\n/bin/sh\n"+image+"\n") {
		t.Fatal("observation relaxed the actual gate invocation", string(created), err)
	}
	// The inverse order may tighten isolation, but keeps the original image and
	// does not mutate its parent context, used by an independent observation.
	online, firstIdentity, firstImage, err := executor.PrepareObservation(context.Background(), demand, false)
	if err != nil {
		t.Fatal(err)
	}
	bound, secondIdentity, err := executor.PrepareGateReuse(online, demand)
	if err != nil || secondIdentity != firstIdentity {
		t.Fatal("cache replaced the observed runtime", err)
	}
	if image, flags := gateImage(bound, demand.Product.RunnerImage, nil); image != firstImage || len(flags) != 1 || flags[0] != "--network=none" {
		t.Fatal("cache did not tighten the existing binding", image, flags)
	}
	if _, flags := gateImage(online, demand.Product.RunnerImage, nil); len(flags) != 0 {
		t.Fatal("child binding mutated parent context")
	}
}
