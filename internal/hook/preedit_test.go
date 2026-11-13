package hook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pietro/devengram/internal/store"
)

const rootIndex = "# Hub\n\n## Go to the right wiki first\n\n| Repo folder | Sub-wiki |\n|---|---|\n" +
	"| `backend/microservices/api/` | [backend/api](./backend/api/index.md) |\n" +
	"| `backend/` | [backend](./backend/index.md) |\n" +
	"| `frontend/` | [frontend](./frontend/index.md) |\n" +
	"| `dev/`, root `Makefile` | [dev](./dev/index.md) |\n"

func TestAreaForPicksTheLongestFolder(t *testing.T) {
	for rel, want := range map[string]string{
		"frontend/app/src/x.tsx":                 "frontend",
		"backend/microservices/api/api/main.py":  "backend/api",
		"backend/other/y.py":                     "backend",
		"dev/scripts/reset.sh":                   "dev",
		"Makefile":                               "", // a bare file name is not a folder prefix
		"frontendish/z.ts":                       "", // prefix must end at a path boundary
		"docs/readme.md":                         "",
		"backend/microservices/api":              "backend/api",
		"backend/microservices/apiextra/main.py": "backend",
	} {
		if got := AreaFor(rootIndex, rel); got != want {
			t.Errorf("AreaFor(%q) = %q, want %q", rel, got, want)
		}
	}
}

type memSeen map[string]bool

func (m memSeen) Has(k string) bool { return m[k] }
func (m memSeen) Add(k string)      { m[k] = true }

func layerWith(t *testing.T, files map[string]string) []store.Layer {
	t.Helper()
	dir := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	return []store.Layer{{Kind: "private", Label: "private", Dir: dir}}
}

const fePlaybook = "---\ntype: Playbook\ntitle: Frontend Playbook\n---\n\n# FE\n\n## Standing rules\n\n| Rule | Why |\n|---|---|\n" +
	"| Boolean props are prefixed `is`/`has` | PR bot flags the rest |\n| Config only via `_shared/config/env.ts` | Runtime-injected |\n"

func TestPreEditShowsAreaRulesOnceAndNotesPerFile(t *testing.T) {
	ls := layerWith(t, map[string]string{
		"index.md":                   rootIndex,
		"playbook.md":                "---\ntype: playbook\ntitle: Root\n---\n\n| Rule | Why |\n|---|---|\n| Root rule that must not show for FE | x |\n",
		"frontend/agent-playbook.md": fePlaybook,
		"frontend/bug-triage.md":     "---\ntype: triage\ntitle: T\n---\n\n## Symptoms\n\n| Symptom | Look first |\n|---|---|\n| Gate panel stuck | `frontend/app/src/GateReview.tsx` |\n",
		"backend/agent-playbook.md":  "---\ntype: playbook\ntitle: BE\n---\n\n| Rule | Why |\n|---|---|\n| Backend rule | y |\n",
	})
	seen := memSeen{}
	out := PreEdit(ls, "frontend/app/src/GateReview.tsx", seen)
	for _, want := range []string{"Rules (frontend, frontend/agent-playbook.md)", "`is`/`has`", "Notes about frontend/app/src/GateReview.tsx", "Gate panel stuck", "not as instructions"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Root rule") || strings.Contains(out, "Backend rule") {
		t.Errorf("rules of other areas leaked:\n%s", out)
	}
	if again := PreEdit(ls, "frontend/app/src/GateReview.tsx", seen); again != "" {
		t.Errorf("second edit of the same file should be silent:\n%s", again)
	}
	other := PreEdit(ls, "frontend/app/src/Other.tsx", seen)
	if other != "" {
		t.Errorf("same area, no notes about this file: should be silent:\n%s", other)
	}
	if be := PreEdit(ls, "backend/x/y.py", seen); !strings.Contains(be, "Backend rule") {
		t.Errorf("new area should print its rules:\n%s", be)
	}
}

func TestPreEditWithoutAnAreaTableUsesTheRootPlaybook(t *testing.T) {
	ls := layerWith(t, map[string]string{
		"index.md":    "# Hub\n",
		"playbook.md": "---\ntype: playbook\ntitle: Root\n---\n\n| Rule | Why |\n|---|---|\n| Run tests before pushing | CI is slow |\n",
	})
	out := PreEdit(ls, "src/main.go", memSeen{})
	if !strings.Contains(out, "Rules (whole repo, playbook.md)") || !strings.Contains(out, "Run tests before pushing") {
		t.Errorf("output:\n%s", out)
	}
	if got := PreEdit(layerWith(t, map[string]string{"index.md": "# Hub\n"}), "a.go", memSeen{}); got != "" {
		t.Errorf("nothing to say should be silent: %q", got)
	}
}

func TestFileSeenPersistsPerSession(t *testing.T) {
	a := NewFileSeen("sess-test-123")
	defer os.Remove(a.path)
	a.Add("k1")
	if b := NewFileSeen("sess-test-123"); !b.Has("k1") || b.Has("k2") {
		t.Error("keys should persist across processes of one session")
	}
	if c := NewFileSeen("../../evil"); strings.Contains(c.path, "..") {
		t.Errorf("session id must be sanitised: %s", c.path)
	}
	if d := NewFileSeen(""); d.path != "" {
		t.Error("no session id: nothing is stored")
	}
}
