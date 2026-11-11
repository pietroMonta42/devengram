package scaffold

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pietro/devengram/internal/store"
)

var now = time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)

func layer(t *testing.T) store.Layer {
	t.Helper()
	return store.Layer{Kind: "private", Label: "private", Dir: filepath.Join(t.TempDir(), "mem")}
}

func read(t *testing.T, l store.Layer, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(l.Dir, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPagePath(t *testing.T) {
	for _, c := range []struct{ typ, name, want string }{
		{"flow", "ws-reconnect", "flows/ws-reconnect.md"},
		{"topic", "Backend/API/Websocket.md", "backend/api/websocket.md"},
		{"decision", "use-sqlite", "decisions/use-sqlite.md"},
		{"playbook", "", "playbook.md"},
		{"triage", "backend/orders", "backend/orders/triage.md"},
	} {
		got, err := PagePath(c.typ, c.name)
		if err != nil || got != c.want {
			t.Errorf("PagePath(%q,%q) = %q, %v; want %q", c.typ, c.name, got, err, c.want)
		}
	}
	for _, c := range [][2]string{{"flow", ""}, {"topic", "../x"}, {"topic", "a b"}, {"bogus", "x"}, {"topic", "a/../b"}} {
		if got, err := PagePath(c[0], c[1]); err == nil {
			t.Errorf("PagePath(%q,%q) = %q, want an error", c[0], c[1], got)
		}
	}
}

func TestNewPageWritesTemplateAndRegistersInInventory(t *testing.T) {
	l := layer(t)
	rel, err := NewPage(l, "flow", "ws-reconnect", "", now)
	if err != nil || rel != "flows/ws-reconnect.md" {
		t.Fatalf("NewPage = %q, %v", rel, err)
	}
	page := read(t, l, rel)
	for _, want := range []string{"type: flow\n", "title: Ws reconnect\n", "refs: []", "# Ws reconnect", "## Steps"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q:\n%s", want, page)
		}
	}
	pages := read(t, l, "pages.md")
	if !strings.Contains(pages, InventoryStart) || !strings.Contains(pages, "[flows/ws-reconnect.md](./flows/ws-reconnect.md) | flow | Ws reconnect") {
		t.Errorf("inventory missing the page:\n%s", pages)
	}
	if _, err := NewPage(l, "flow", "ws-reconnect", "", now); !errors.Is(err, ErrExists) {
		t.Errorf("second create: %v, want ErrExists", err)
	}
}

func TestIndexKeepsHandWrittenContentAndIsIdempotent(t *testing.T) {
	l := layer(t)
	os.MkdirAll(l.Dir, 0o755)
	hand := "# Pages\n\n| Need | Page |\n|---|---|\n| Rules | [playbook.md](./playbook.md) |\n"
	os.WriteFile(filepath.Join(l.Dir, "pages.md"), []byte(hand), 0o644)
	if _, err := NewPage(l, "playbook", "", "", now); err != nil {
		t.Fatal(err)
	}
	first := read(t, l, "pages.md")
	if !strings.HasPrefix(first, hand) {
		t.Errorf("hand-written part changed:\n%s", first)
	}
	if _, err := NewPage(l, "topic", "caching", "", now); err != nil {
		t.Fatal(err)
	}
	second := read(t, l, "pages.md")
	if strings.Count(second, InventoryStart) != 1 || !strings.Contains(second, "caching.md") || !strings.HasPrefix(second, hand) {
		t.Errorf("block duplicated or hand-written table lost:\n%s", second)
	}
	// text after the block survives a regeneration
	os.WriteFile(filepath.Join(l.Dir, "pages.md"), []byte(second+"\nTail text.\n"), 0o644)
	if err := Index(l); err != nil {
		t.Fatal(err)
	}
	third := read(t, l, "pages.md")
	if !strings.HasSuffix(third, "\nTail text.\n") || strings.Count(third, InventoryStart) != 1 {
		t.Errorf("tail lost:\n%s", third)
	}
	if err := Index(l); err != nil || read(t, l, "pages.md") != third {
		t.Error("index is not idempotent")
	}
}

func TestIndexPreservesCRLF(t *testing.T) {
	l := layer(t)
	os.MkdirAll(l.Dir, 0o755)
	os.WriteFile(filepath.Join(l.Dir, "pages.md"), []byte("# Pages\r\n\r\ntext\r\n"), 0o644)
	if err := Index(l); err != nil {
		t.Fatal(err)
	}
	if got := read(t, l, "pages.md"); strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") {
		t.Errorf("mixed line endings: %q", got)
	}
}

func TestNoteAppendsDatedLinesAtomically(t *testing.T) {
	l := layer(t)
	if _, err := Note(l, "  first\nnote  ", now); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); Note(l, "parallel note body", now) }()
	}
	wg.Wait()
	got := read(t, l, "inbox.md")
	if !strings.HasPrefix(got, "# Inbox") || !strings.Contains(got, "- 2026-11-03: first note\n") {
		t.Errorf("inbox:\n%s", got)
	}
	if n := strings.Count(got, "- 2026-11-03: parallel note body\n"); n != 20 {
		t.Errorf("%d intact parallel lines, want 20:\n%s", n, got)
	}
	if _, err := Note(l, "   ", now); err == nil {
		t.Error("empty note accepted")
	}
}

func TestDetectScales(t *testing.T) {
	mk := func(files ...string) string {
		root := t.TempDir()
		for _, f := range files {
			p := filepath.Join(root, filepath.FromSlash(f))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, nil, 0o644)
		}
		return root
	}
	small, _ := Detect(mk("go.mod", "cmd/x/main.go", "internal/y/y.go", "node_modules/z/package.json", ".git/config"))
	if small.Scale != "small" || len(small.Deployables) != 0 {
		t.Errorf("small: %+v", small)
	}
	med, _ := Detect(mk("web/package.json", "api/pyproject.toml"))
	if med.Scale != "medium" || strings.Join(med.Deployables, ",") != "api,web" {
		t.Errorf("medium: %+v", med)
	}
	large, _ := Detect(mk("backend/a/go.mod", "backend/b/go.mod", "backend/c/Dockerfile", "frontend/package.json", "backend/vendor/x/go.mod"))
	if large.Scale != "large" || len(large.Deployables) != 4 || large.Deployables[0] != "backend/a" {
		t.Errorf("large: %+v", large)
	}
}

func TestInitSkeletonPerScaleAndNeverOverwrites(t *testing.T) {
	l := layer(t)
	plan := Plan{Scale: "large", Deployables: []string{"backend/api", "web"}}
	created, skipped, err := Init(l, "shop", plan, now)
	if err != nil || len(skipped) != 0 {
		t.Fatalf("Init: %v skipped=%v", err, skipped)
	}
	have := map[string]bool{}
	for _, c := range created {
		have[c] = true
	}
	for _, want := range []string{"index.md", "playbook.md", "triage.md", "flows/index.md", "backend/api/index.md", "backend/api/triage.md", "web/playbook.md"} {
		if !have[want] {
			t.Errorf("not created: %s (got %v)", want, created)
		}
	}
	idx := read(t, l, "index.md")
	if !strings.Contains(idx, "| `backend/api/` | [backend/api/index.md](./backend/api/index.md) |") {
		t.Errorf("area table missing:\n%s", idx)
	}
	os.WriteFile(filepath.Join(l.Dir, "playbook.md"), []byte("mine"), 0o644)
	created, skipped, err = Init(l, "shop", plan, now)
	if err != nil || len(created) != 0 || len(skipped) < 7 || read(t, l, "playbook.md") != "mine" {
		t.Errorf("rerun: created=%v skipped=%v err=%v", created, skipped, err)
	}

	small := layer(t)
	created, _, _ = Init(small, "tiny", Plan{Scale: "small"}, now)
	if strings.Join(created, ",") != "index.md,playbook.md,triage.md" {
		t.Errorf("small skeleton: %v", created)
	}
}

func TestExcludeLocalOnce(t *testing.T) {
	git := t.TempDir()
	for i := 0; i < 2; i++ {
		if err := ExcludeLocal(git); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := os.ReadFile(filepath.Join(git, "info", "exclude"))
	if string(b) != ".engram/\n" {
		t.Errorf("exclude = %q", b)
	}
}

func TestImportCopiesPagesKeepsExistingAndLeavesSource(t *testing.T) {
	src := t.TempDir()
	for rel, body := range map[string]string{
		"index.md": "# Hub\n", "pages.md": "# Pages\n\n| a | b |\n", "backend/api/bug-triage.md": "# T\n",
		"notes.txt": "skip me", ".hidden/x.md": "skip me",
	} {
		p := filepath.Join(src, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	l := layer(t)
	os.MkdirAll(l.Dir, 0o755)
	os.WriteFile(filepath.Join(l.Dir, "index.md"), []byte("mine"), 0o644)
	copied, skipped, err := Import(src, l)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(copied, ",") != "backend/api/bug-triage.md,pages.md" || strings.Join(skipped, ",") != "index.md" {
		t.Errorf("copied=%v skipped=%v", copied, skipped)
	}
	if read(t, l, "index.md") != "mine" {
		t.Error("existing page overwritten")
	}
	if got := read(t, l, "pages.md"); !strings.HasPrefix(got, "# Pages\n\n| a | b |\n") || !strings.Contains(got, InventoryStart) {
		t.Errorf("pages.md:\n%s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(src, "pages.md")); string(b) != "# Pages\n\n| a | b |\n" {
		t.Error("source changed")
	}
}
