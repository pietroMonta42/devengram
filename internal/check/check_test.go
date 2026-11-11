package check

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pietro/devengram/internal/store"
)

func setup(t *testing.T, repoFiles []string, files map[string]string) (store.Layer, string) {
	t.Helper()
	root := t.TempDir()
	for _, f := range repoFiles {
		p := filepath.Join(root, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	dir := filepath.Join(root, ".engram")
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	return store.Layer{Kind: "shared", Label: "shared", Dir: dir}, root
}

func codes(fs []Finding, page string) map[string]int {
	m := map[string]int{}
	for _, f := range fs {
		if f.Page == page {
			m[f.Level+":"+f.Code]++
		}
	}
	return m
}

const good = "---\ntype: topic\ntitle: Good\nrefs:\n  - src/a.go#Run\n---\n\n# Good\n\n## What matters\n\nSee `src/a.go:10` and [other](./other.md#what-matters).\n"

func TestCleanLayerHasNoFindings(t *testing.T) {
	l, root := setup(t, []string{"src/a.go"}, map[string]string{
		"index.md":       "# Hub\n\n[good](./good.md) [other](other.md) [dir](./flows/)\n",
		"good.md":        good,
		"flows/index.md": "# Flows\n",
		"other.md":       "---\ntype: decision\ntitle: Other\n---\n\n# Other\n\n## What matters\n\ntext\n",
	})
	fs, err := Layer(l, Options{RepoRoot: root})
	if err != nil || len(fs) != 0 {
		t.Fatalf("findings=%v err=%v", fs, err)
	}
}

func TestFrontmatterProblems(t *testing.T) {
	l, root := setup(t, nil, map[string]string{
		"index.md":  "[a](a.md) [b](b.md) [c](c.md) [d](d.md)\n",
		"a.md":      "---\ntype: topic\ntitle: A\n\n# never closed\n",
		"b.md":      "# no frontmatter\n",
		"c.md":      "---\ntype: gizmo\ntitle: C\n---\n",
		"d.md":      "---\ntype: topic\ntype: flow\ntitle: D\nnot a pair\n---\n",
		"inbox.md":  "just notes\n",
		"README.md": "readme\n",
	})
	fs, _ := Layer(l, Options{RepoRoot: root})
	if c := codes(fs, "a.md"); c["error:frontmatter"] != 1 {
		t.Errorf("a: %v", c)
	}
	if c := codes(fs, "b.md"); c["warn:frontmatter"] != 1 {
		t.Errorf("b: %v", c)
	}
	if c := codes(fs, "c.md"); c["warn:frontmatter"] != 1 {
		t.Errorf("c: %v", c)
	}
	if c := codes(fs, "d.md"); c["error:frontmatter"] != 2 {
		t.Errorf("d: %v", c)
	}
	if len(codes(fs, "inbox.md"))+len(codes(fs, "README.md")) != 0 {
		t.Errorf("reserved pages flagged: %v", fs)
	}
}

func TestDeadLinksAnchorsAndOrphans(t *testing.T) {
	l, root := setup(t, nil, map[string]string{
		"index.md": "[ok](./ok.md) [dead](./nope.md) [bad anchor](./ok.md#zzz) [web](https://x.y/z) [self](#top)\n" +
			"`[in code](./ghost.md)`\n```\n[fence](./ghost2.md)\n```\n",
		"ok.md":     "---\ntype: topic\ntitle: Ok\n---\n\n# Ok\n",
		"lonely.md": "---\ntype: topic\ntitle: Lonely\n---\n\n# Lonely\n",
		"pages.md":  "<!-- engram:inventory -->\n| [lonely.md](./lonely.md) |\n<!-- /engram:inventory -->\n",
	})
	fs, _ := Layer(l, Options{RepoRoot: root})
	c := codes(fs, "index.md")
	if c["error:dead-link"] != 1 || c["warn:dead-anchor"] != 1 || len(c) != 2 {
		t.Errorf("index: %v (%v)", c, fs)
	}
	if c := codes(fs, "lonely.md"); c["warn:orphan"] != 1 {
		t.Errorf("the inventory block must not count as a link: %v", c)
	}
	if c := codes(fs, "ok.md"); len(c) != 0 {
		t.Errorf("ok.md: %v", c)
	}
}

func TestMissingRefsAndBacktickedPaths(t *testing.T) {
	l, root := setup(t, []string{"src/real.go", "docs/guide.md"}, map[string]string{
		"index.md": "[t](./t.md)\n",
		"t.md": "---\ntype: topic\ntitle: T\nrefs:\n  - src/gone.go#X\n  - src/real.go#Y\n---\n\n# T\n\n" +
			"`src/real.go:12` `src/missing.go` `docs/guide.md#top` `a/b/*.go` `<dir>/x.py` `--flag/x.txt` `https://x.io/a.js` `index.md`\n" +
			"```\n`src/in-fence.go`\n```\n",
	})
	fs, _ := Layer(l, Options{RepoRoot: root})
	var msgs []string
	for _, f := range fs {
		if f.Page == "t.md" {
			msgs = append(msgs, f.Code+" "+f.Msg)
		}
	}
	joined := strings.Join(msgs, "\n")
	if len(msgs) != 2 || !strings.Contains(joined, "missing-ref refs: src/gone.go#X") || !strings.Contains(joined, "missing-path `src/missing.go`") {
		t.Errorf("findings:\n%s", joined)
	}
	if fs2, _ := Layer(l, Options{}); len(codes(fs2, "t.md")) != 0 {
		t.Errorf("without a repo root refs are skipped: %v", fs2)
	}
}

func TestSizeBudgets(t *testing.T) {
	var b strings.Builder
	b.WriteString("---\ntype: topic\ntitle: Big\n---\n\n# Big\n\n## Long\n")
	for i := 0; i < 70; i++ {
		b.WriteString("line\n")
	}
	b.WriteString("\n## Short\n\nok\n\n```\n## not a heading\n```\n")
	l, root := setup(t, nil, map[string]string{"index.md": "[b](big.md)\n", "big.md": b.String()})
	fs, _ := Layer(l, Options{RepoRoot: root, Budgets: Budgets{Hook: 30, Section: 60, Page: 80}, Hook: 41})
	c := codes(fs, "big.md")
	if c["warn:section-size"] != 1 || c["warn:page-size"] != 1 {
		t.Errorf("big.md: %v", c)
	}
	if codes(fs, "(session-start)")["warn:hook-size"] != 1 {
		t.Errorf("hook size not reported: %v", fs)
	}
	fs, _ = Layer(l, Options{RepoRoot: root})
	if c := codes(fs, "big.md"); c["warn:section-size"] != 1 || c["warn:page-size"] != 0 {
		t.Errorf("default budgets: %v", c)
	}
}

func TestSecretsAndMachinePaths(t *testing.T) {
	body := "---\ntype: topic\ntitle: S\n---\n\n# S\n\n" +
		"key AKIAABCDEFGHIJKLMNOP\n" +
		"password: hunter2hunter2\n" +
		"password: <your-password>\n" +
		"password = getPassword()\n" +
		"db postgres://admin:s3cretpw@db.internal/app\n" +
		"open C:\\Users\\pietro\\work\\x and /home/bob/proj/\n" +
		"plain text about passwords\n"
	l, root := setup(t, nil, map[string]string{"index.md": "[s](s.md)\n", "s.md": body})
	fs, _ := Layer(l, Options{RepoRoot: root})
	var secrets, paths int
	for _, f := range fs {
		switch f.Code {
		case "secret":
			secrets++
			if strings.Contains(f.Msg, "hunter2hunter2") || strings.Contains(f.Msg, "AKIAABCDEFGHIJKLMNOP") {
				t.Errorf("report repeats the secret: %s", f.Msg)
			}
			if f.Level != "warn" {
				t.Errorf("secrets must only warn: %v", f)
			}
		case "machine-path":
			paths++
		}
	}
	if secrets != 3 || paths != 1 {
		t.Errorf("secrets=%d paths=%d, want 3 and 1: %v", secrets, paths, fs)
	}
	// private layers keep machine paths, still flag secrets
	l.Kind = "private"
	fs, _ = Layer(l, Options{RepoRoot: root})
	for _, f := range fs {
		if f.Code == "machine-path" {
			t.Errorf("machine path flagged in a private layer: %v", f)
		}
	}
}

func TestOnlyRestrictsPagesAndSkipsOrphans(t *testing.T) {
	l, root := setup(t, nil, map[string]string{
		"index.md": "[a](a.md)\n",
		"a.md":     "---\ntype: topic\ntitle: A\n---\n\n[x](./nope.md)\n",
		"b.md":     "# b, no frontmatter\n",
	})
	fs, _ := Layer(l, Options{RepoRoot: root, Only: []string{"a.md"}})
	if len(fs) != 1 || fs[0].Code != "dead-link" {
		t.Errorf("findings: %v", fs)
	}
}

func TestSubProjectRelativePathsMatchByTail(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	l, root := setup(t, []string{"frontend/app/src/workspace/MessageParts.tsx", "frontend/app/src/api/sse.ts"}, map[string]string{
		"index.md": "[t](./t.md)\n",
		"t.md": "---\ntype: topic\ntitle: T\nrefs:\n  - workspace/MessageParts.tsx#groupSteps\n  - nowhere/Gone.tsx\n---\n\n# T\n\n" +
			"`workspace/MessageParts.tsx` `app/src/api/sse.ts` `api/sse.ts` `sse.ts` `src/api/missing.ts`\n",
	})
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	fs, _ := Layer(l, Options{RepoRoot: root})
	var msgs []string
	for _, f := range fs {
		if f.Page == "t.md" {
			msgs = append(msgs, f.Msg)
		}
	}
	joined := strings.Join(msgs, "\n")
	if len(msgs) != 2 || !strings.Contains(joined, "nowhere/Gone.tsx") || !strings.Contains(joined, "src/api/missing.ts") {
		t.Errorf("want only the two dead paths:\n%s", joined)
	}
}

func TestGeneratedInventoryIsNotCountedInSizeBudgets(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Pages\n\n## Inventory\n\n<!-- engram:inventory -->\n")
	for i := 0; i < 300; i++ {
		b.WriteString("| row |\n")
	}
	b.WriteString("<!-- /engram:inventory -->\n")
	l, root := setup(t, nil, map[string]string{"index.md": "[p](pages.md)\n", "pages.md": b.String()})
	fs, _ := Layer(l, Options{RepoRoot: root})
	if c := codes(fs, "pages.md"); len(c) != 0 {
		t.Errorf("inventory counted: %v", c)
	}
}
