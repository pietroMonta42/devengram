package verify

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pietro/devengram/internal/store"
	"github.com/pietro/devengram/internal/wiki"
)

func TestStampInsertsAndReplaces(t *testing.T) {
	f := filepath.Join(t.TempDir(), "p.md")
	os.WriteFile(f, []byte("---\r\ntype: topic\r\ntitle: P\r\n---\r\n\r\n# P\r\n"), 0o644)
	if err := Stamp(f, "abc123"); err != nil {
		t.Fatal(err)
	}
	if err := Stamp(f, "def456"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	want := "---\r\ntype: topic\r\ntitle: P\r\nverified: def456\r\n---\r\n\r\n# P\r\n"
	if string(b) != want {
		t.Errorf("got %q\nwant %q", b, want)
	}
	os.WriteFile(f, []byte("# no frontmatter\n"), 0o644)
	if err := Stamp(f, "x"); err == nil {
		t.Error("stamped a page without frontmatter")
	}
	os.WriteFile(f, []byte("---\ntype: topic\n# never closed\n"), 0o644)
	if err := Stamp(f, "x"); err == nil {
		t.Error("stamped a page with unclosed frontmatter")
	}
}

func TestLocate(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "flows"), 0o755)
	os.WriteFile(filepath.Join(dir, "flows", "x.md"), []byte("x"), 0o644)
	layers := []store.Layer{{Kind: "private", Label: "private", Dir: dir}}
	if _, p, err := Locate(layers, "flows/x", ""); err != nil || !strings.HasSuffix(filepath.ToSlash(p), "flows/x.md") {
		t.Errorf("Locate: %q %v", p, err)
	}
	if _, _, err := Locate(layers, "../x", ""); err == nil {
		t.Error("escape accepted")
	}
	if _, _, err := Locate(layers, "nope", ""); err == nil {
		t.Error("missing page found")
	}
	layers[0].Legacy = true
	if _, _, err := Locate(layers, "flows/x", ""); err == nil {
		t.Error("legacy layer written")
	}
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestStaleFollowsReferencedFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	run(t, root, "init", "-q")
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	write("svc/a.go", "1")
	write("svc/b.go", "1")
	write("lib/x.go", "1")
	run(t, root, "add", ".")
	run(t, root, "commit", "-qm", "one")
	head, err := Head(root)
	if err != nil {
		t.Fatal(err)
	}
	write("svc/a.go", "2")
	write("lib/x.go", "2")
	run(t, root, "commit", "-qam", "two")
	write("svc/b.go", "uncommitted") // working tree changes count too

	page := func(rel, verified string, refs ...string) *wiki.Page {
		fm := "---\ntype: topic\ntitle: T\nverified: " + verified + "\nrefs:\n"
		for _, r := range refs {
			fm += "  - " + r + "\n"
		}
		return wiki.Parse("private", "private", rel, []byte(fm+"---\n\n# T\n"))
	}
	pages := []*wiki.Page{
		page("fresh.md", head, "other/none.go"),
		page("sibling.md", head, "svc/c.go"),     // same folder as a changed file: not stale
		page("exact.md", head, "svc/a.go#Run"),   // exact path
		page("folder.md", head, "lib/"),          // folder holding a changed file
		page("work.md", head, "svc/b.go"),        // only changed in the working tree
		page("gone.md", "deadbeef0", "svc/a.go"), // commit unknown
		page("norefs.md", head),                  // nothing to compare
		wiki.Parse("private", "private", "plain.md", []byte("# no stamp\n")),
	}
	rep := Stale(root, pages)
	var stale []string
	for _, s := range rep.Stale {
		stale = append(stale, s.Page)
	}
	if got := strings.Join(stale, ","); got != "exact.md,folder.md,work.md" {
		t.Errorf("stale = %s", got)
	}
	if len(rep.Unknown) != 2 || rep.Fresh != 2 || rep.Unverified != 1 {
		t.Errorf("unknown=%d fresh=%d unverified=%d", len(rep.Unknown), rep.Fresh, rep.Unverified)
	}
}

func TestVerifyAndStaleWithoutGit(t *testing.T) {
	root := t.TempDir() // no .git here
	stamp, err := Head(root)
	if err != nil || !strings.HasPrefix(stamp, "d:") {
		t.Fatalf("Head = %q, %v", stamp, err)
	}
	os.MkdirAll(filepath.Join(root, "svc"), 0o755)
	a, b := filepath.Join(root, "svc", "a.go"), filepath.Join(root, "svc", "b.go")
	os.WriteFile(a, []byte("1"), 0o644)
	os.WriteFile(b, []byte("1"), 0o644)
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(a, old, old)
	os.Chtimes(b, old, old)
	at := time.Now().Add(-time.Hour).Format(dateLayout)
	page := func(rel string, stamp string, ref string) *wiki.Page {
		return wiki.Parse("private", "private", rel, []byte("---\ntype: topic\ntitle: T\nverified: "+stamp+"\nrefs:\n  - "+ref+"\n---\n\n# T\n"))
	}
	pages := []*wiki.Page{
		page("fresh.md", "d:"+at, "svc/a.go"),
		page("commit.md", "abc123def", "svc/a.go"), // a commit stamp, but there is no git
	}
	if rep := Stale(root, pages); len(rep.Stale) != 0 || rep.Fresh != 1 || len(rep.Unknown) != 1 {
		t.Errorf("before the edit: %+v", rep)
	}
	os.WriteFile(b, []byte("2"), 0o644) // now
	pages = append(pages, page("edited.md", "d:"+at, "svc/b.go"), page("folder.md", "d:"+at, "svc/"))
	rep := Stale(root, pages)
	var stale []string
	for _, s := range rep.Stale {
		stale = append(stale, s.Page)
	}
	if strings.Join(stale, ",") != "edited.md,folder.md" || rep.Fresh != 1 {
		t.Errorf("after the edit: stale=%v fresh=%d", stale, rep.Fresh)
	}
}
