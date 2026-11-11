// Package verify stamps pages with the commit they were confirmed at, and finds pages whose
// referenced files changed since (DESIGN.md §8). It calls git: these are not hot-path commands.
package verify

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pietro/devengram/internal/files"
	"github.com/pietro/devengram/internal/store"
	"github.com/pietro/devengram/internal/wiki"
)

func git(root string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

// dateStamp is what a project without git is stamped with: "d:2026-11-11T15:04:05" (local time).
const dateLayout = "2006-01-02T15:04:05"

func hasGit(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil
}

// Head returns what `verify` stamps: the short hash of HEAD in a git checkout, otherwise the
// current date and time ("d:..."), which `stale` compares with file modification times.
func Head(root string) (string, error) {
	if !hasGit(root) {
		return "d:" + time.Now().Format(dateLayout), nil
	}
	h, err := git(root, "rev-parse", "--short=9", "HEAD")
	if err != nil || h == "" {
		return "", fmt.Errorf("cannot read HEAD in %s (no commits yet?)", root)
	}
	return h, nil
}

// Stamp sets `verified: <commit>` in the page's frontmatter, replacing an older stamp, and
// writes the file through a temp file. A page without frontmatter is an error: add it first.
func Stamp(file, commit string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	nl := "\n"
	src := string(b)
	if strings.Contains(src, "\r\n") {
		nl = "\r\n"
		src = strings.ReplaceAll(src, "\r\n", "\n")
	}
	lines := strings.Split(src, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return fmt.Errorf("%s has no frontmatter; add one (engram check says what is missing)", filepath.Base(file))
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return fmt.Errorf("%s: frontmatter is never closed", filepath.Base(file))
	}
	stamp := "verified: " + commit
	done := false
	for i := 1; i < end; i++ {
		if k, _, ok := strings.Cut(lines[i], ":"); ok && strings.ToLower(strings.TrimSpace(k)) == "verified" && !strings.HasPrefix(lines[i], " ") {
			lines[i], done = stamp, true
		}
	}
	if !done {
		lines = append(lines[:end], append([]string{stamp}, lines[end:]...)...)
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".engram-*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.WriteString(strings.ReplaceAll(strings.Join(lines, "\n"), "\n", nl)); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// Locate finds a page file by its layer-relative name ("flows/x" and "flows/x.md" both work).
// kind limits it to "shared" or "private"; legacy layers are refused.
func Locate(layers []store.Layer, page, kind string) (store.Layer, string, error) {
	page = strings.TrimSuffix(filepath.ToSlash(page), ".md") + ".md"
	for _, l := range layers {
		if kind != "" && kind != l.Kind {
			continue
		}
		p := filepath.Join(l.Dir, filepath.FromSlash(page))
		if rel, err := filepath.Rel(l.Dir, p); err != nil || strings.HasPrefix(rel, "..") {
			return l, "", fmt.Errorf("page path escapes the layer: %s", page)
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			if l.Legacy {
				return l, "", fmt.Errorf("%s is in the legacy wiki, which engram does not write to", page)
			}
			return l, p, nil
		}
	}
	return store.Layer{}, "", fmt.Errorf("page not found: %s", page)
}

// Status of one page.
type Status struct {
	Layer, Page, Commit string
	Changed             []string // referenced files that changed since Commit
	Unknown             string   // why it could not be decided (commit gone, nothing referenced)
}

// Report is the result of Stale.
type Report struct {
	Stale      []Status
	Unknown    []Status
	Fresh      int
	Unverified int // pages with no `verified:` stamp
}

// Stale compares every stamped page's referenced paths with `git diff --name-only <commit>`
// (the commit against the working tree, so uncommitted edits count).
func Stale(root string, pages []*wiki.Page) Report {
	var rep Report
	changed := map[string][]string{} // commit -> changed files, one git call per distinct commit
	failed := map[string]bool{}
	var mtimes *mtimeIndex // built on the first date-stamped page
	for _, p := range pages {
		if p.Rel == "log.md" || p.Rel == "inbox.md" {
			continue
		}
		if p.Verified == "" {
			rep.Unverified++
			continue
		}
		if at, ok := parseDateStamp(p.Verified); ok {
			if mtimes == nil {
				mtimes = newMtimeIndex(root, pages)
			}
			st := Status{Layer: p.Layer, Page: p.Rel, Commit: p.Verified}
			paths := p.Paths()
			if len(paths) == 0 {
				st.Unknown = "references no file paths"
				rep.Unknown = append(rep.Unknown, st)
				continue
			}
			st.Changed = mtimes.changed(paths, at)
			if len(st.Changed) > 0 {
				rep.Stale = append(rep.Stale, st)
			} else {
				rep.Fresh++
			}
			continue
		}
		if !hasGit(root) {
			rep.Unknown = append(rep.Unknown, Status{Layer: p.Layer, Page: p.Rel, Commit: p.Verified,
				Unknown: "stamped with a commit but this project has no git to compare (run engram verify again)"})
			continue
		}
		files, seen := changed[p.Verified]
		if !seen && !failed[p.Verified] {
			out, err := git(root, "diff", "--name-only", p.Verified)
			if err != nil {
				failed[p.Verified] = true
			} else {
				for _, f := range strings.Split(out, "\n") {
					if f != "" {
						files = append(files, f)
					}
				}
				changed[p.Verified] = files
			}
		}
		st := Status{Layer: p.Layer, Page: p.Rel, Commit: p.Verified}
		paths := p.Paths()
		switch {
		case failed[p.Verified]:
			st.Unknown = "commit " + p.Verified + " not found (rebase or shallow clone?)"
			rep.Unknown = append(rep.Unknown, st)
			continue
		case len(paths) == 0:
			st.Unknown = "references no file paths"
			rep.Unknown = append(rep.Unknown, st)
			continue
		}
		for _, f := range files {
			for _, t := range paths {
				// only a file the page names, or a folder it names, counts: siblings do not
				if r := wiki.Relate(t, f); r == wiki.RelExact || r == wiki.RelSuffix || (r == wiki.RelInside && isAncestor(t, f)) {
					st.Changed = append(st.Changed, f)
					break
				}
			}
		}
		if len(st.Changed) > 0 {
			rep.Stale = append(rep.Stale, st)
		} else {
			rep.Fresh++
		}
	}
	for _, s := range [][]Status{rep.Stale, rep.Unknown} {
		sort.Slice(s, func(i, j int) bool { return s[i].Page < s[j].Page })
	}
	return rep
}

func parseDateStamp(v string) (time.Time, bool) {
	if !strings.HasPrefix(v, "d:") {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(dateLayout, strings.TrimPrefix(v, "d:"), time.Local)
	return t, err == nil
}

// mtimeIndex is the non-git way to find changes: files modified after the oldest stamp. One pass
// over the project; each page then filters that short list.
type mtimeIndex struct{ files []fileTime }
type fileTime struct {
	rel string
	at  time.Time
}

func newMtimeIndex(root string, pages []*wiki.Page) *mtimeIndex {
	oldest := time.Now()
	for _, p := range pages {
		if t, ok := parseDateStamp(p.Verified); ok && t.Before(oldest) {
			oldest = t
		}
	}
	idx := &mtimeIndex{}
	for _, rel := range files.List(root) {
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil && st.ModTime().After(oldest) {
			idx.files = append(idx.files, fileTime{rel, st.ModTime()})
		}
	}
	return idx
}

func (m *mtimeIndex) changed(paths []string, since time.Time) []string {
	var out []string
	for _, f := range m.files {
		if !f.at.After(since.Add(time.Second)) { // the stamp is truncated to the second
			continue
		}
		for _, t := range paths {
			if r := wiki.Relate(t, f.rel); r == wiki.RelExact || r == wiki.RelSuffix || (r == wiki.RelInside && isAncestor(t, f.rel)) {
				out = append(out, f.rel)
				break
			}
		}
	}
	return out
}

// isAncestor: the page token t is a folder holding file f.
func isAncestor(t, f string) bool {
	t = strings.TrimSuffix(strings.ReplaceAll(t, `\`, "/"), "/")
	return strings.HasPrefix(f, t+"/")
}
