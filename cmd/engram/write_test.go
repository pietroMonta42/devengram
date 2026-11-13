package main

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// capture runs f with stdout redirected and returns what it printed.
func capture(t *testing.T, f func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	err := f()
	w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	return string(b), err
}

// sandbox makes a fake repo (with a .git folder), a private home and cd's into the repo.
func sandbox(t *testing.T) (repo, home string) {
	t.Helper()
	repo = filepath.Join(t.TempDir(), "shop")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	os.MkdirAll(filepath.Join(repo, "svc", "api"), 0o755)
	os.WriteFile(filepath.Join(repo, "svc", "api", "go.mod"), nil, 0o644)
	os.WriteFile(filepath.Join(repo, "svc", "api", "main.go"), nil, 0o644)
	home = t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("ENGRAM_HOME", "")
	t.Setenv("AI_REPOS_ROOT", filepath.Join(home, "none"))
	old, _ := os.Getwd()
	os.Chdir(repo)
	t.Cleanup(func() { os.Chdir(old) })
	return
}

func privateDir(t *testing.T, home string) string {
	t.Helper()
	es, _ := os.ReadDir(filepath.Join(home, ".engram"))
	if len(es) != 1 || !strings.HasPrefix(es[0].Name(), "shop-") {
		t.Fatalf("private layer folders: %v", es)
	}
	return filepath.Join(home, ".engram", es[0].Name())
}

func TestNewWritesPrivateUnlessShared(t *testing.T) {
	repo, home := sandbox(t)
	if _, err := capture(t, func() error { return cmdNew([]string{"topic", "caching"}) }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(privateDir(t, home), "caching.md")); err != nil {
		t.Error("private page not written:", err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".engram")); err == nil {
		t.Error("shared layer created without --shared")
	}
	out, err := capture(t, func() error {
		return cmdNew([]string{"flow", "--shared", "checkout-chain", "--title", "Checkout: chain"})
	})
	if err != nil || !strings.Contains(out, "created flows/checkout-chain.md  [shared]") {
		t.Fatalf("out=%q err=%v", out, err)
	}
	b, _ := os.ReadFile(filepath.Join(repo, ".engram", "flows", "checkout-chain.md"))
	if !strings.Contains(string(b), `title: "Checkout: chain"`) {
		t.Errorf("title not quoted:\n%s", b)
	}
	if _, err := capture(t, func() error { return cmdNew([]string{"flow", "checkout-chain", "--shared"}) }); err == nil {
		t.Error("overwrote an existing page")
	}
	if _, err := capture(t, func() error { return cmdNew([]string{"flow"}) }); err == nil {
		t.Error("flow without a name accepted")
	}
}

func TestWriteRefusesLegacyPrivateLayer(t *testing.T) {
	_, home := sandbox(t)
	legacy := filepath.Join(home, "ai-repos", "shop", "wiki")
	os.MkdirAll(legacy, 0o755)
	t.Setenv("AI_REPOS_ROOT", filepath.Join(home, "ai-repos"))
	_, err := capture(t, func() error { return cmdNote([]string{"hello"}) })
	if err == nil || !strings.Contains(err.Error(), "legacy") {
		t.Errorf("err = %v, want a legacy refusal", err)
	}
	if es, _ := os.ReadDir(legacy); len(es) != 0 {
		t.Errorf("legacy wiki was written to: %v", es)
	}
	if _, err := os.Stat(filepath.Join(home, ".engram")); err == nil {
		t.Error("a private layer was created next to the legacy one")
	}
}

func TestNoteGoesToPrivateInbox(t *testing.T) {
	_, home := sandbox(t)
	if _, err := capture(t, func() error { return cmdNote([]string{"retry", "is", "idempotent"}) }); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(privateDir(t, home), "inbox.md"))
	if !strings.Contains(string(b), ": retry is idempotent\n") {
		t.Errorf("inbox:\n%s", b)
	}
	if _, err := capture(t, func() error { return cmdNote(nil) }); err == nil {
		t.Error("note without text accepted")
	}
}

func TestInitIndexAndCheckEndToEnd(t *testing.T) {
	repo, _ := sandbox(t)
	out, err := capture(t, func() error { return cmdInit(nil) })
	if err != nil || !strings.Contains(out, "scale small") || !strings.Contains(out, "created index.md") {
		t.Fatalf("init: out=%q err=%v", out, err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".engram", "pages.md")); err != nil {
		t.Error("init did not create pages.md")
	}
	if _, err := capture(t, func() error { return cmdInit([]string{"--scale", "bogus"}) }); err == nil {
		t.Error("bad scale accepted")
	}
	out, err = capture(t, func() error { return cmdCheck(nil) })
	if err != nil || !strings.Contains(out, "no problems") {
		t.Fatalf("check on a fresh skeleton: out=%q err=%v", out, err)
	}

	// a page with a dead link: findings printed, exit signalled, --changed and file filters see it
	p := filepath.Join(repo, ".engram", "bad.md")
	os.WriteFile(p, []byte("---\ntype: topic\ntitle: Bad\n---\n\n[x](./gone.md) `svc/api/missing.go`\n"), 0o644)
	out, err = capture(t, func() error { return cmdCheck(nil) })
	if err != errCheckFailed || !strings.Contains(out, "bad.md:6: error [dead-link]") || !strings.Contains(out, "1 error(s)") {
		t.Errorf("check: out=%q err=%v", out, err)
	}
	if !strings.Contains(out, "warn [missing-path]") || !strings.Contains(out, "warn [orphan]") {
		t.Errorf("missing warnings: %q", out)
	}
	out, err = capture(t, func() error { return cmdCheck([]string{".engram/playbook.md"}) })
	if err != nil || !strings.Contains(out, "no problems") {
		t.Errorf("check one clean file: out=%q err=%v", out, err)
	}
	out, _ = capture(t, func() error { return cmdCheck([]string{"--changed"}) })
	if !strings.Contains(out, "bad.md") {
		t.Errorf("--changed (recent mtime fallback, no git history here) missed the page: %q", out)
	}

	// index adds the new page to the inventory
	if _, err := capture(t, func() error { return cmdIndex(nil) }); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(repo, ".engram", "pages.md"))
	if !strings.Contains(string(b), "[bad.md](./bad.md) | topic | Bad") {
		t.Errorf("pages.md:\n%s", b)
	}
}

func TestInitStorageExternalGoesPrivate(t *testing.T) {
	_, home := sandbox(t)
	cfg := filepath.Join(home, ".config", "engram")
	os.MkdirAll(cfg, 0o755)
	os.WriteFile(filepath.Join(cfg, "config.toml"), []byte("storage = \"external\" # mine\n"), 0o644)
	if _, err := capture(t, func() error { return cmdInit(nil) }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(privateDir(t, home), "index.md")); err != nil {
		t.Error("external storage did not init the private layer:", err)
	}
}

func TestNearVerifyStaleEndToEnd(t *testing.T) {
	repo, _ := sandbox(t)
	g := func(args ...string) {
		t.Helper()
		full := append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)
		if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	os.RemoveAll(filepath.Join(repo, ".git"))
	g("init", "-q")
	g("add", ".")
	g("commit", "-qm", "one")
	if _, err := capture(t, func() error { return cmdNew([]string{"topic", "api-notes", "--shared"}) }); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(repo, ".engram", "api-notes.md")
	b, _ := os.ReadFile(page)
	os.WriteFile(page, []byte(strings.Replace(string(b), "refs: []", "refs:\n  - svc/api/main.go#Run", 1)), 0o644)

	out, err := capture(t, func() error { return cmdNear([]string{"svc/api/main.go"}) })
	if err != nil || !strings.Contains(out, "exact") || !strings.Contains(out, "api-notes.md#") {
		t.Errorf("near: out=%q err=%v", out, err)
	}
	out, _ = capture(t, func() error { return cmdNear([]string{"nothing/here.go"}) })
	if !strings.Contains(out, "nothing known") {
		t.Errorf("near miss: %q", out)
	}

	out, err = capture(t, func() error { return cmdVerify([]string{"api-notes"}) })
	if err != nil || !strings.Contains(out, "verified api-notes.md at ") {
		t.Fatalf("verify: out=%q err=%v", out, err)
	}
	if b, _ := os.ReadFile(page); !strings.Contains(string(b), "verified: ") {
		t.Errorf("no stamp:\n%s", b)
	}
	out, _ = capture(t, func() error { return cmdStale(nil) })
	if !strings.Contains(out, "0 stale") || !strings.Contains(out, "1 up to date") {
		t.Errorf("stale before a change: %q", out)
	}
	os.WriteFile(filepath.Join(repo, "svc", "api", "main.go"), []byte("package main"), 0o644)
	out, _ = capture(t, func() error { return cmdStale(nil) })
	if !strings.Contains(out, "stale    api-notes.md") || !strings.Contains(out, "svc/api/main.go") {
		t.Errorf("stale after a change: %q", out)
	}
}

func TestReadWithoutArgumentsShowsIndexAndOverview(t *testing.T) {
	_, home := sandbox(t)
	dir := filepath.Join(home, "wiki")
	os.MkdirAll(filepath.Join(dir, "api"), 0o755)
	os.WriteFile(filepath.Join(dir, "index.md"), []byte("# Hub\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "project-overview.md"), []byte("# Overview\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "api", "index.md"), []byte("# Api hub\n"), 0o644)
	out, err := capture(t, func() error { return cmdRead([]string{"--dir", dir}) })
	if err != nil || !strings.Contains(out, "# Hub") || !strings.Contains(out, "# Overview") || strings.Contains(out, "Api hub") {
		t.Errorf("out=%q err=%v", out, err)
	}
	out, _ = capture(t, func() error { return cmdRead([]string{"--dir", dir, "--area", "api"}) })
	if strings.TrimSpace(out) != "# Api hub" {
		t.Errorf("--area: %q", out)
	}
	if _, err := capture(t, func() error { return cmdRead([]string{"--dir", t.TempDir()}) }); err == nil {
		t.Error("empty layer should say there is no index")
	}
}

func TestImportMovesLegacyToPrivateLayer(t *testing.T) {
	_, home := sandbox(t)
	legacy := filepath.Join(home, "ai-repos", "shop", "wiki")
	os.MkdirAll(legacy, 0o755)
	os.WriteFile(filepath.Join(legacy, "index.md"), []byte("# Old hub\n"), 0o644)
	t.Setenv("AI_REPOS_ROOT", filepath.Join(home, "ai-repos"))
	if _, err := capture(t, func() error { return cmdNote([]string{"x"}) }); err == nil {
		t.Fatal("legacy write should be refused before import")
	}
	out, err := capture(t, func() error { return cmdImport(nil) })
	if err != nil || !strings.Contains(out, "imported 1 page(s)") {
		t.Fatalf("import: out=%q err=%v", out, err)
	}
	if _, err := capture(t, func() error { return cmdNote([]string{"after import"}) }); err != nil {
		t.Errorf("note after import: %v", err)
	}
	out, _ = capture(t, func() error { return cmdRead(nil) })
	if !strings.Contains(out, "Old hub") || strings.Contains(out, "legacy") {
		t.Errorf("read after import: %q", out)
	}
	if b, _ := os.ReadFile(filepath.Join(legacy, "index.md")); string(b) != "# Old hub\n" {
		t.Error("legacy source changed")
	}
}

func TestCheckHookIsSilentUnlessThePageHasProblems(t *testing.T) {
	repo, _ := sandbox(t)
	if _, err := capture(t, func() error { return cmdInit(nil) }); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(repo, ".engram", "bad.md")
	os.WriteFile(bad, []byte("---\ntype: topic\ntitle: Bad\n---\n\n[x](./gone.md)\n"), 0o644)
	run := func(file string) string {
		out, err := capture(t, func() error {
			return checkHook(strings.NewReader(`{"tool_input":{"file_path":`+strconvQuote(file)+`}}`), common{})
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := run(bad); !strings.Contains(out, `"additionalContext"`) || !strings.Contains(out, "dead-link") {
		t.Errorf("bad page: %q", out)
	}
	if out := run(filepath.Join(repo, ".engram", "playbook.md")); out != "" {
		t.Errorf("clean page should be silent: %q", out)
	}
	if out := run(filepath.Join(repo, "svc", "api", "main.go")); out != "" {
		t.Errorf("non-markdown should be silent: %q", out)
	}
	if out := run(filepath.Join(repo, "README.md")); out != "" {
		t.Errorf("a markdown file outside any layer should be silent: %q", out)
	}
	if out, err := capture(t, func() error { return checkHook(strings.NewReader("not json"), common{}) }); out != "" || err != nil {
		t.Errorf("garbage input: %q %v", out, err)
	}
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestStatsRecordsReadsAndSearchesAndCanBeReset(t *testing.T) {
	_, home := sandbox(t)
	wikiDir := filepath.Join(home, "w")
	os.MkdirAll(wikiDir, 0o755)
	os.WriteFile(filepath.Join(wikiDir, "playbook.md"), []byte("# P\n\n## Rules\n\n| Rule | Why |\n|---|---|\n| Retry docs generation | flaky |\n"), 0o644)
	os.WriteFile(filepath.Join(wikiDir, "index.md"), []byte("# Hub\n"), 0o644)
	t.Setenv("ENGRAM_HOME", wikiDir)
	for _, f := range []func() error{
		func() error { return cmdSearch([]string{"docs", "generation"}) },
		func() error { return cmdRead([]string{"playbook#rules"}) },
		func() error { return cmdSearch([]string{"nothing", "matches"}) },
		func() error { return cmdRead(nil) },
		func() error { return cmdNear([]string{"a/b.go"}) },
		func() error { return cmdGrep([]string{"Retry"}) },
	} {
		if _, err := capture(t, f); err != nil {
			t.Fatal(err)
		}
	}
	out, err := capture(t, func() error { return cmdStats(nil) })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"search      2", "no result: 1 (50%)", "followed by a read within 5 min: 1", "read        1", "+1 start reads", "playbook.md#rules", "nothing matches"} {
		if !strings.Contains(out, want) {
			t.Errorf("stats lacks %q:\n%s", want, out)
		}
	}
	t.Setenv("ENGRAM_NO_STATS", "1")
	if _, err := capture(t, func() error { return cmdSearch([]string{"docs"}) }); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENGRAM_NO_STATS", "")
	if out, _ := capture(t, func() error { return cmdStats(nil) }); !strings.Contains(out, "search      2") {
		t.Errorf("a search with ENGRAM_NO_STATS was recorded:\n%s", out)
	}
	if _, err := capture(t, func() error { return cmdStats([]string{"--reset"}) }); err != nil {
		t.Fatal(err)
	}
	if out, _ := capture(t, func() error { return cmdStats(nil) }); !strings.Contains(out, "no usage recorded yet") {
		t.Errorf("after reset: %q", out)
	}
	if _, err := capture(t, func() error { return cmdStats([]string{"--since", "x"}) }); err == nil {
		t.Error("bad --since accepted")
	}
}

func TestWorksInAFolderWithoutGit(t *testing.T) {
	repo, home := sandbox(t)
	os.RemoveAll(filepath.Join(repo, ".git"))
	os.MkdirAll(filepath.Join(repo, "svc", "api", "sub"), 0o755)

	// where `init` runs is the project root (here a subfolder with a manifest above it must not win)
	if out, err := capture(t, func() error { return cmdInit([]string{"--shared"}) }); err != nil || !strings.Contains(out, "created index.md") {
		t.Fatalf("init: %q %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".engram", "index.md")); err != nil {
		t.Error("the store should sit where init ran:", err)
	}
	os.Chdir(filepath.Join(repo, "svc", "api", "sub")) // deeper folders find it through .engram/
	if _, err := capture(t, func() error { return cmdNote([]string{"no git here"}) }); err != nil {
		t.Fatal(err)
	}
	privateDir(t, home)
	page := filepath.Join(repo, ".engram", "api-notes.md")
	if _, err := capture(t, func() error { return cmdNew([]string{"topic", "api-notes", "--shared"}) }); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(page)
	os.WriteFile(page, []byte(strings.Replace(string(b), "refs: []", "refs:\n  - api/main.go", 1)), 0o644) // tail of svc/api/main.go
	out, err := capture(t, func() error { return cmdCheck([]string{"api-notes.md"}) })
	if err != nil || strings.Contains(out, "missing-ref") {
		t.Errorf("check without git: %q %v", out, err)
	}
	if out, err = capture(t, func() error { return cmdVerify([]string{"api-notes"}) }); err != nil || !strings.Contains(out, " at d:") {
		t.Fatalf("verify: %q %v", out, err)
	}
	if out, _ = capture(t, func() error { return cmdStale(nil) }); !strings.Contains(out, "0 stale") {
		t.Errorf("stale before: %q", out)
	}
	later := time.Now().Add(2 * time.Minute)
	main := filepath.Join(repo, "svc", "api", "main.go")
	os.WriteFile(main, []byte("package main // edited"), 0o644)
	os.Chtimes(main, later, later)
	if out, _ = capture(t, func() error { return cmdStale(nil) }); !strings.Contains(out, "stale    api-notes.md") {
		t.Errorf("stale after: %q", out)
	}
}

func TestInitRefusesTheHomeFolder(t *testing.T) {
	_, home := sandbox(t)
	os.WriteFile(filepath.Join(home, "package.json"), nil, 0o644)
	os.Chdir(home)
	if _, err := capture(t, func() error { return cmdInit(nil) }); err == nil || !strings.Contains(err.Error(), "home folder") {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".engram")); err == nil {
		t.Error(".engram was created in the home folder")
	}
}

func TestPreEditHookEndToEnd(t *testing.T) {
	repo, _ := sandbox(t)
	os.MkdirAll(filepath.Join(repo, ".engram", "svc"), 0o755)
	os.WriteFile(filepath.Join(repo, ".engram", "index.md"), []byte("# Hub\n\n| Repo folder | Wiki |\n|---|---|\n| `svc/` | [svc](./svc/index.md) |\n"), 0o644)
	os.WriteFile(filepath.Join(repo, ".engram", "svc", "playbook.md"), []byte("---\ntype: playbook\ntitle: P\n---\n\n| Rule | Why |\n|---|---|\n| Name booleans isX | bot |\n"), 0o644)
	ev := func(file string) string {
		b, _ := json.Marshal(map[string]any{"session_id": "eng-test-" + filepath.Base(repo), "cwd": repo, "tool_input": map[string]string{"file_path": file}})
		return string(b)
	}
	run := func(file string) string {
		out, err := capture(t, func() error { return cmdPreEdit(strings.NewReader(ev(file))) })
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	defer os.Remove(filepath.Join(os.TempDir(), "engram-hook-eng-test-"+filepath.Base(repo)+".seen"))
	out := run(filepath.Join(repo, "svc", "api", "main.go"))
	if !strings.Contains(out, `"hookEventName":"PreToolUse"`) || !strings.Contains(out, "Name booleans isX") {
		t.Errorf("first edit: %q", out)
	}
	if out := run(filepath.Join(repo, "svc", "api", "main.go")); out != "" {
		t.Errorf("repeat should be silent: %q", out)
	}
	if out := run(filepath.Join(repo, ".engram", "svc", "playbook.md")); out != "" {
		t.Errorf("editing the memory itself should be silent: %q", out)
	}
	if out := run(filepath.Join(os.TempDir(), "elsewhere.go")); out != "" {
		t.Errorf("a file outside the project should be silent: %q", out)
	}
	if out, err := capture(t, func() error { return cmdPreEdit(strings.NewReader("garbage")) }); out != "" || err != nil {
		t.Errorf("garbage: %q %v", out, err)
	}
}
