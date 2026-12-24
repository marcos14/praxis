package deploy

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The image of the controller copies the sources one by one, so a folder the binary embeds and the
// image does not copy builds everywhere but there: the tests pass and the publication stops the
// controller and fails to build the new one. Every embedded pattern has its line in the Dockerfile.
func TestControllerImageCopiesWhatIsEmbedded(t *testing.T) {
	source, err := os.ReadFile("embed.go")
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile("controller.Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	copied := map[string]bool{}
	for _, line := range strings.Split(string(image), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] != "COPY" || strings.HasPrefix(fields[1], "--") {
			continue
		}
		for _, src := range fields[1 : len(fields)-1] {
			copied[src] = true
		}
	}
	patterns := regexp.MustCompile(`(?m)^//go:embed (.+)$`).FindAllStringSubmatch(string(source), -1)
	if len(patterns) < 4 {
		t.Fatal("embed.go changed its form: this test no longer sees what it embeds", patterns)
	}
	for _, m := range patterns {
		for _, pattern := range strings.Fields(m[1]) {
			name := strings.TrimPrefix(pattern, "all:")
			if !copied["deploy/"+name] {
				t.Errorf("controller.Dockerfile does not copy deploy/%s, which embed.go embeds", name)
			}
		}
	}
}
