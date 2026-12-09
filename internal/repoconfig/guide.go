package repoconfig

import (
	"context"
	"fmt"
	"github.com/marcos14/praxis/internal/core"
	"github.com/marcos14/praxis/internal/gitops"
	"strconv"
	"strings"
)

// GuideFile is the guide of a product read as a source of another one (decision 31): a
// description of where things are in its repository, relative to core.ConfigDir. It is the only
// file of a source the platform presents to the stages; the rest of the source is data.
const GuideFile = "fonte.md"

// ReadGuide reads core.ConfigDir/GuideFile from commit sha of the clone at repo (never from a
// workspace). A commit without the file returns an empty text and no warning; a file that is
// not a regular UTF-8 text file, or passes MaxFileSize, returns a warning instead of the text.
func ReadGuide(ctx context.Context, repo, sha string) (text, warning string, err error) {
	return ReadText(ctx, repo, sha, GuideFile)
}

// ReadText reads the text file core.ConfigDir/file from commit sha of the clone at repo, with
// the rules of ReadGuide: the guide of a source, or the guidance of the product for the triage
// of its cards (core.TriageGuideFile).
func ReadText(ctx context.Context, repo, sha, file string) (text, warning string, err error) {
	name := core.ConfigDir + "/" + file
	tree, err := gitops.Run(ctx, repo, "", "", nil, "ls-tree", "-l", "-z", "--full-tree", sha, "--", name)
	if err != nil {
		return "", "", fmt.Errorf("leitura de %s: %w", name, err)
	}
	meta, path, ok := strings.Cut(strings.TrimRight(string(tree), "\x00"), "\t")
	fields := strings.Fields(meta)
	if !ok || path != name || len(fields) != 4 {
		return "", "", nil
	}
	if fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
		return "", name + ": não é um arquivo comum; ignorado", nil
	}
	if size, _ := strconv.ParseInt(fields[3], 10, 64); size > MaxFileSize {
		return "", fmt.Sprintf("%s: excede %d KB; ignorado", name, MaxFileSize>>10), nil
	}
	blobs, err := catBlobs(ctx, repo, []string{fields[2]})
	if err != nil {
		return "", "", fmt.Errorf("leitura de %s: %w", name, err)
	}
	c := &Config{}
	s, ok := c.text(File{Path: name, Data: blobs[0]})
	if !ok {
		return "", strings.Join(c.Warnings, "; "), nil
	}
	return strings.TrimSpace(s), "", nil
}
