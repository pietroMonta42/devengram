// Package check lints a layer's pages: frontmatter, links, code references, orphans, size budgets,
// and a secrets / machine-path scan. Only structural breakage is an error; everything else warns.
package check

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/pietro/devengram/internal/files"
	"github.com/pietro/devengram/internal/scaffold"
	"github.com/pietro/devengram/internal/store"
	"github.com/pietro/devengram/internal/wiki"
)

// Budgets are soft limits in lines (DESIGN.md §7b).
type Budgets struct{ Hook, Section, Page int }

var DefaultBudgets = Budgets{Hook: 30, Section: 60, Page: 200}

// Finding is one problem. Level is "error" or "warn".
type Finding struct {
	Level, Layer, Page string
	Line               int // 1-based, 0 when the finding is about the whole page
	Code, Msg          string
}

func (f Finding) String() string {
	loc := f.Page
	if f.Line > 0 {
		loc = fmt.Sprintf("%s:%d", f.Page, f.Line)
	}
	return fmt.Sprintf("%s: %s [%s] %s", loc, f.Level, f.Code, f.Msg)
}

// Options controls a run.
type Options struct {
	RepoRoot string   // for refs and backticked paths; "" skips those checks
	Only     []string // layer-relative pages to check (empty = all). Orphans need the whole layer, so they are skipped when set.
	Budgets  Budgets
	Hook     int // lines the session-start output has (0 = unknown, skip)
}

var knownTypes = map[string]bool{"domain guide": true, "layer guide": true, "overview": true, "navigation": true, "index": true, "playbook": true, "triage": true, "flow": true, "topic": true, "decision": true}

var (
	linkRe     = regexp.MustCompile(`\[[^\]]*\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
	backtickRe = regexp.MustCompile("`([^`\\s]+)`")
	headingRe  = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	inlineCode = regexp.MustCompile("`[^`]*`")
	fileLike   = regexp.MustCompile(`^[\w.@+-][\w./@+-]*\.[A-Za-z0-9]{1,8}$`)
	trailPos   = regexp.MustCompile(`(:\d+(-\d+)?)+$`)
)

// Layer lints one layer and returns the findings sorted by page and line.
func Layer(l store.Layer, o Options) ([]Finding, error) {
	if o.Budgets == (Budgets{}) {
		o.Budgets = DefaultBudgets
	}
	pages, err := wiki.Load([]store.Layer{l}, wiki.Filter{All: true})
	if err != nil {
		return nil, err
	}
	all := map[string]*wiki.Page{}
	for _, p := range pages {
		all[p.Rel] = p
	}
	only := map[string]bool{}
	for _, r := range o.Only {
		only[r] = true
	}
	var fs []Finding
	add := func(level string, p *wiki.Page, line int, code, format string, a ...any) {
		fs = append(fs, Finding{Level: level, Layer: l.Label, Page: p.Rel, Line: line, Code: code, Msg: fmt.Sprintf(format, a...)})
	}
	repoFiles := newFileIndex(o.RepoRoot)
	inbound := map[string]bool{}
	for _, p := range pages {
		body := checkFrontmatter(p, add)
		links := checkLinks(l.Dir, p, body, add)
		for _, t := range links {
			if t != p.Rel {
				inbound[t] = true
			}
		}
	}
	for _, p := range pages {
		if len(only) > 0 && !only[p.Rel] {
			continue
		}
		body := frontmatterEnd(p.Lines)
		if o.RepoRoot != "" {
			checkRefs(l.Dir, o.RepoRoot, p, body, repoFiles, add)
		}
		if p.Rel != "log.md" && p.Rel != "inbox.md" {
			checkSize(p, body, o.Budgets, add)
		}
		checkScan(l, p, add)
		if len(only) == 0 && !isRoot(p.Rel) && !inbound[p.Rel] {
			add("warn", p, 0, "orphan", "no page links here (add it to a routing table or an index)")
		}
	}
	if o.Hook > o.Budgets.Hook {
		fs = append(fs, Finding{Level: "warn", Layer: l.Label, Page: "(session-start)", Code: "hook-size",
			Msg: fmt.Sprintf("session-start output is %d lines (budget %d)", o.Hook, o.Budgets.Hook)})
	}
	if len(only) > 0 {
		kept := fs[:0]
		for _, f := range fs {
			if only[f.Page] {
				kept = append(kept, f)
			}
		}
		fs = kept
	}
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].Page != fs[j].Page {
			return fs[i].Page < fs[j].Page
		}
		return fs[i].Line < fs[j].Line
	})
	return fs, nil
}

// isRoot pages are entry points: nothing needs to link to them.
func isRoot(rel string) bool {
	switch path.Base(rel) {
	case "index.md", "pages.md", "README.md", "log.md", "inbox.md":
		return true
	}
	return false
}

func needsFrontmatter(rel string) bool { return !isRoot(rel) }

type adder func(level string, p *wiki.Page, line int, code, format string, a ...any)

// frontmatterEnd returns the index of the first body line (0 when there is no valid frontmatter).
func frontmatterEnd(lines []string) int {
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return 0
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			return i + 1
		}
	}
	return 0
}

func checkFrontmatter(p *wiki.Page, add adder) int {
	hasFM := len(p.Lines) > 0 && strings.TrimSpace(p.Lines[0]) == "---"
	end := frontmatterEnd(p.Lines)
	switch {
	case hasFM && end == 0:
		add("error", p, 1, "frontmatter", "frontmatter opened with '---' but never closed")
		return 0
	case !hasFM:
		if needsFrontmatter(p.Rel) {
			add("warn", p, 0, "frontmatter", "no frontmatter (add type and title)")
		}
		return 0
	}
	keys := map[string]string{}
	for i, l := range p.Lines[1 : end-1] {
		if strings.HasPrefix(l, " ") || strings.HasPrefix(l, "-") || strings.HasPrefix(strings.TrimSpace(l), "#") || strings.TrimSpace(l) == "" {
			continue
		}
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			add("error", p, i+2, "frontmatter", "line is not 'key: value': %q", strings.TrimSpace(l))
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		if _, dup := keys[k]; dup {
			add("error", p, i+2, "frontmatter", "duplicate key %q", k)
		}
		keys[k] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	if t, ok := keys["type"]; !ok || t == "" {
		if needsFrontmatter(p.Rel) {
			add("warn", p, 0, "frontmatter", "missing 'type' (one of: %s)", strings.Join(scaffold.Types, ", "))
		}
	} else if !knownTypes[strings.ToLower(t)] && !knownTypes[strings.ReplaceAll(strings.ToLower(t), "-", " ")] {
		add("warn", p, 0, "frontmatter", "unknown type %q (one of: %s)", t, strings.Join(scaffold.Types, ", "))
	}
	if keys["title"] == "" && needsFrontmatter(p.Rel) {
		add("warn", p, 0, "frontmatter", "missing 'title'")
	}
	return end
}

// proseLines yields (index, line) for body lines outside code fences and outside the inventory block.
func proseLines(p *wiki.Page, from int, skipInventory bool) func(func(int, string) bool) {
	return func(yield func(int, string) bool) {
		fence, inv := false, false
		for i := from; i < len(p.Lines); i++ {
			l := p.Lines[i]
			if strings.HasPrefix(strings.TrimSpace(l), "```") {
				fence = !fence
				continue
			}
			if skipInventory {
				if strings.Contains(l, scaffold.InventoryStart) {
					inv = true
				}
				if inv {
					if strings.Contains(l, scaffold.InventoryEnd) {
						inv = false
					}
					continue
				}
			}
			if !fence && !yield(i, l) {
				return
			}
		}
	}
}

// checkLinks reports dead relative links and returns the layer-relative pages p links to.
// Links inside the generated inventory block do not count as inbound links.
func checkLinks(dir string, p *wiki.Page, body int, add adder) []string {
	var targets []string
	pageDir := path.Dir(p.Rel)
	for i, l := range proseLines(p, body, true) {
		l = inlineCode.ReplaceAllString(l, "")
		for _, m := range linkRe.FindAllStringSubmatch(l, -1) {
			raw := m[1]
			if strings.Contains(raw, "://") || strings.HasPrefix(raw, "mailto:") || strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, "/") {
				continue
			}
			target, frag, _ := strings.Cut(raw, "#")
			target = strings.ReplaceAll(target, "%20", " ")
			rel := path.Clean(path.Join(pageDir, target))
			if strings.HasPrefix(rel, "..") {
				continue // leaves the layer (e.g. a link into the repo): not ours to verify
			}
			abs := filepath.Join(dir, filepath.FromSlash(rel))
			st, err := os.Stat(abs)
			if err != nil {
				add("error", p, i+1, "dead-link", "link target not found: %s", raw)
				continue
			}
			if st.IsDir() {
				rel = path.Join(rel, "index.md")
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
					continue // a folder link without an index: fine, nothing to point at
				}
			}
			targets = append(targets, rel)
			if frag != "" && strings.HasSuffix(rel, ".md") {
				if data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); err == nil && !hasSlug(string(data), frag) {
					add("warn", p, i+1, "dead-anchor", "no heading '#%s' in %s", frag, rel)
				}
			}
		}
	}
	return targets
}

func hasSlug(src, slug string) bool {
	pg := wiki.Parse("", "", "x.md", []byte(src))
	for _, u := range pg.Units {
		if u.Slug == slug && u.Kind == "section" {
			return true
		}
	}
	return false
}

// checkRefs verifies `refs:` entries and backticked file-looking paths against the repo root.
// A path missing on the current branch is a warning, never an error.
func checkRefs(layerDir, root string, p *wiki.Page, body int, files *fileIndex, add adder) {
	exists := func(tok string) bool {
		tok = strings.TrimPrefix(tok, "./")
		for _, base := range []string{root, layerDir, filepath.Join(layerDir, filepath.FromSlash(path.Dir(p.Rel)))} {
			if _, err := os.Stat(filepath.Join(base, filepath.FromSlash(tok))); err == nil {
				return true
			}
		}
		// pages often write paths relative to a sub-project ("Paths relative to frontend/app/src/")
		return files.hasSuffix(tok)
	}
	clean := func(tok string) string {
		tok, _, _ = strings.Cut(tok, "#")
		return trailPos.ReplaceAllString(strings.ReplaceAll(tok, `\`, "/"), "")
	}
	for _, r := range p.Refs {
		if t := clean(r); t != "" && !exists(t) {
			add("warn", p, 0, "missing-ref", "refs: %s does not exist in the repo (not even as the tail of a path)", r)
		}
	}
	for i, l := range proseLines(p, body, true) {
		for _, m := range backtickRe.FindAllStringSubmatch(l, -1) {
			tok := clean(m[1])
			if !strings.Contains(tok, "/") || strings.ContainsAny(tok, "*?{}<>$|()[]~=,;") || strings.Contains(tok, "://") ||
				strings.HasPrefix(tok, "-") || strings.HasPrefix(tok, "@") || !fileLike.MatchString(tok) {
				continue
			}
			if !exists(tok) {
				add("warn", p, i+1, "missing-path", "`%s` does not exist in the repo (not even as the tail of a path)", m[1])
			}
		}
	}
}

func checkSize(p *wiki.Page, body int, b Budgets, add adder) {
	// the generated inventory grows with the store and is nobody's to split: do not count it
	lines := make([]string, 0, len(p.Lines))
	inInv := false
	for _, l := range p.Lines {
		if strings.Contains(l, scaffold.InventoryStart) {
			inInv = true
		}
		if !inInv {
			lines = append(lines, l)
		}
		if strings.Contains(l, scaffold.InventoryEnd) {
			inInv = false
		}
	}
	if len(lines) == 0 {
		return
	}
	body = min(body, len(lines))
	cp := *p
	cp.Lines = lines
	p = &cp
	n := len(p.Lines)
	if strings.TrimSpace(p.Lines[n-1]) == "" {
		n-- // a trailing newline is not a line
	}
	if n > b.Page {
		add("warn", p, 0, "page-size", "%d lines (budget %d): split it when it mixes two questions", n, b.Page)
	}
	// A section is what `read` returns: from a heading to the next heading of the same or higher level.
	type open struct {
		level, start int
		name         string
	}
	var stack []open
	fence := false
	closeTo := func(level, end int) {
		for len(stack) > 0 && stack[len(stack)-1].level >= level {
			s := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			n := end - s.start
			for end-1 >= s.start && strings.TrimSpace(p.Lines[end-1]) == "" {
				end--
				n--
			}
			if s.level > 1 && n > b.Section { // the H1 is the page title, not a section
				add("warn", p, s.start+1, "section-size", "section '%s' is %d lines (budget %d)", s.name, n, b.Section)
			}
		}
	}
	for i := body; i < len(p.Lines); i++ {
		l := p.Lines[i]
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fence = !fence
		}
		if fence {
			continue
		}
		if m := headingRe.FindStringSubmatch(l); m != nil {
			closeTo(len(m[1]), i)
			stack = append(stack, open{len(m[1]), i, m[2]})
		}
	}
	closeTo(1, len(p.Lines))
}

func checkScan(l store.Layer, p *wiki.Page, add adder) {
	for i, line := range p.Lines {
		for _, s := range SecretsIn(line) {
			add("warn", p, i+1, "secret", "possible secret: %s", s)
		}
		if l.Kind == "shared" {
			if m := MachinePathIn(line); m != "" {
				add("warn", p, i+1, "machine-path", "machine-specific path %q in a shared page", m)
			}
		}
	}
}

// fileIndex lists the project's files the first time a path is missing from the root, so a clean
// wiki never pays for it (git ls-files when there is a checkout, a walk otherwise).
type fileIndex struct {
	root  string
	once  sync.Once
	files []string
}

func newFileIndex(root string) *fileIndex { return &fileIndex{root: root} }

func (f *fileIndex) load() { f.files = files.List(f.root) }

// hasSuffix reports whether some file ends with tok (or, for a folder, contains it as a path
// segment run). Bare names never match: only paths with at least one folder.
func (f *fileIndex) hasSuffix(tok string) bool {
	tok = strings.TrimSuffix(strings.TrimPrefix(tok, "./"), "/")
	if f == nil || f.root == "" || !strings.Contains(tok, "/") {
		return false
	}
	f.once.Do(f.load)
	for _, file := range f.files {
		if file == tok || strings.HasSuffix(file, "/"+tok) || strings.Contains(file, "/"+tok+"/") || strings.HasPrefix(file, tok+"/") {
			return true
		}
	}
	return false
}
