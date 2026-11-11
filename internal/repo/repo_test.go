package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFindWalksUpToGitDir(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, ".git", "config"), "[remote \"origin\"]\n\turl = git@github.com:acme/shop.git\n")
	deep := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	info, err := Find(deep)
	if err != nil {
		t.Fatal(err)
	}
	if info.Root != root || info.MainRoot != root || info.Name != filepath.Base(root) {
		t.Errorf("info: %+v", info)
	}
}

func TestIDIgnoresRemoteSpelling(t *testing.T) {
	ssh, https := t.TempDir(), t.TempDir()
	write(t, filepath.Join(ssh, ".git", "config"), "[remote \"origin\"]\n\turl = git@github.com:Acme/Shop.git\n")
	write(t, filepath.Join(https, ".git", "config"), "[remote \"origin\"]\n\turl = https://github.com/acme/shop\n")
	a, _ := Find(ssh)
	b, _ := Find(https)
	if a.ID[len(a.ID)-6:] != b.ID[len(b.ID)-6:] {
		t.Errorf("same remote must give the same suffix: %s vs %s", a.ID, b.ID)
	}
}

func TestLinkedWorktreeResolvesToMainCheckout(t *testing.T) {
	base := t.TempDir()
	main := filepath.Join(base, "momentum")
	wt := filepath.Join(base, "momentum-wt")
	gitdir := filepath.Join(main, ".git", "worktrees", "wt")
	write(t, filepath.Join(main, ".git", "config"), "[core]\n")
	write(t, filepath.Join(gitdir, "commondir"), "../..\n")
	write(t, filepath.Join(wt, ".git"), "gitdir: "+gitdir+"\n")
	info, err := Find(wt)
	if err != nil {
		t.Fatal(err)
	}
	if info.Root != wt || info.MainRoot != main || info.Name != "momentum" {
		t.Errorf("worktree must resolve to the main checkout: %+v", info)
	}
	mainInfo, _ := Find(main)
	if info.ID != mainInfo.ID {
		t.Errorf("worktree and main must share one id: %s vs %s", info.ID, mainInfo.ID)
	}
}

func TestNotARepo(t *testing.T) {
	if _, err := Find(t.TempDir()); err != ErrNotRepo {
		// a temp dir under a repo would find that repo; only assert when none encloses it
		if err == nil {
			t.Skip("temp dir is inside a git repository")
		}
		t.Errorf("want ErrNotRepo, got %v", err)
	}
}

func TestFindWithoutGit(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "proj", "src", "deep")
	os.MkdirAll(sub, 0o755)

	if _, err := Find(sub); err != ErrNotRepo {
		t.Errorf("nothing to anchor on: err = %v", err)
	}
	os.WriteFile(filepath.Join(root, "proj", "go.mod"), nil, 0o644)
	i, err := Find(sub)
	if err != nil || i.Root != filepath.Join(root, "proj") || i.Git || !strings.HasPrefix(i.ID, "proj-") {
		t.Errorf("manifest root: %+v %v", i, err)
	}
	// a .engram/ closer to the start wins over a manifest further up
	os.MkdirAll(filepath.Join(root, "proj", "src", ".engram"), 0o755)
	if i, _ := Find(sub); i.Root != filepath.Join(root, "proj", "src") {
		t.Errorf(".engram root: %+v", i)
	}
	// git wins over everything and is flagged
	os.MkdirAll(filepath.Join(root, "proj", ".git"), 0o755)
	if i, _ := Find(sub); i.Root != filepath.Join(root, "proj") || !i.Git {
		t.Errorf("git root: %+v", i)
	}
	if a, b := Local(sub), Local(sub); a.ID != b.ID || a.ID == Local(filepath.Join(root, "proj")).ID {
		t.Errorf("Local ids: %s %s", a.ID, b.ID)
	}
}
