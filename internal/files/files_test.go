package files

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestListWalksWithoutGitAndSkipsNoise(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"a.go", "src/b.go", "node_modules/x/y.js", ".hidden/z.txt", "build/o.bin", "docs/readme.md"} {
		p := filepath.Join(root, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o644)
	}
	got := List(root)
	sort.Strings(got)
	if strings.Join(got, ",") != "a.go,docs/readme.md,src/b.go" {
		t.Errorf("List = %v", got)
	}
}
