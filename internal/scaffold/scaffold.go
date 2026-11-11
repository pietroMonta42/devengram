// Package scaffold is the deterministic write path: page templates, the inventory block, the inbox.
//
// It never writes knowledge. Judgement (what to keep, where it belongs) is the agent's (DESIGN.md §9).
package scaffold

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/pietro/devengram/internal/store"
	"github.com/pietro/devengram/internal/wiki"
)

// Types are the page types `new` can create.
var Types = []string{"index", "playbook", "triage", "flow", "topic", "decision"}

const (
	InventoryStart = "<!-- engram:inventory -->"
	InventoryEnd   = "<!-- /engram:inventory -->"
)

// ErrExists is returned (wrapped) instead of overwriting a page.
var ErrExists = errors.New("already exists")

var segRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// PagePath maps `new <type> <name>` to a path inside the layer.
//
//	flow      flows/<name>.md
//	decision  decisions/<name>.md
//	topic     <name>.md                (name may carry an area: backend/api/websocket)
//	index, playbook, triage   <area>/<type>.md   (name is the area, optional)
func PagePath(typ, name string) (string, error) {
	typ = strings.ToLower(typ)
	name = strings.Trim(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), `\`, "/"), "/")
	name = strings.TrimSuffix(name, ".md")
	var segs []string
	if name != "" {
		segs = strings.Split(name, "/")
		for _, s := range segs {
			if !segRe.MatchString(s) || strings.Contains(s, "..") {
				return "", fmt.Errorf("bad name segment %q: use lowercase letters, digits, '-', '_', '.'", s)
			}
		}
	}
	switch typ {
	case "index", "playbook", "triage":
		return path.Join(append(segs, typ+".md")...), nil
	case "flow", "decision", "topic":
		if name == "" {
			return "", fmt.Errorf("a %s needs a name: engram new %s <name>", typ, typ)
		}
		switch typ {
		case "flow":
			segs = append([]string{"flows"}, segs...)
		case "decision":
			segs = append([]string{"decisions"}, segs...)
		}
		return path.Join(segs...) + ".md", nil
	}
	return "", fmt.Errorf("unknown type %q (one of: %s)", typ, strings.Join(Types, ", "))
}

// Title derives a page title from the last path segment: "ws-reconnect" -> "Ws reconnect".
func Title(typ, name string) string {
	name = strings.TrimSuffix(strings.Trim(strings.ReplaceAll(name, `\`, "/"), "/"), ".md")
	last := name
	if i := strings.LastIndex(name, "/"); i >= 0 {
		last = name[i+1:]
	}
	if last == "" {
		return strings.ToUpper(typ[:1]) + typ[1:]
	}
	last = strings.NewReplacer("-", " ", "_", " ").Replace(last)
	t := strings.ToUpper(last[:1]) + last[1:]
	if typ == "playbook" || typ == "triage" || typ == "index" {
		return t + " " + typ
	}
	return t
}

// Template returns the page text for a type.
func Template(typ, title string, now time.Time) string {
	fm := fmt.Sprintf("---\ntype: %s\ntitle: %s\nrefs: []\n---\n\n# %s\n\n", typ, yamlStr(title), title)
	switch typ {
	case "playbook":
		return fm + "## Rules\n\n| Rule | Why / where |\n|------|-------------|\n\n## Gotchas\n\n"
	case "triage":
		return fm + "## Symptoms\n\n| Symptom | Look first | Then |\n|---------|------------|------|\n\n"
	case "flow":
		return fm + "## Steps\n\n| # | Step | Where |\n|---|------|-------|\n\n## Gotchas\n\n"
	case "decision":
		return fm + "Decided " + now.Format("2006-01-02") + ".\n\n## Decision\n\n## Why\n\n## Consequences\n\n"
	case "index":
		return fm + "## Pages\n\n"
	}
	return fm + "## What matters\n\n## Where\n\n## Gotchas\n\n"
}

func yamlStr(s string) string {
	if strings.ContainsAny(s, `:#"'[]{}`) || s != strings.TrimSpace(s) {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}

// NewPage creates a page from its template in the layer and refreshes the inventory.
// It never overwrites. It returns the path relative to the layer.
func NewPage(l store.Layer, typ, name, title string, now time.Time) (string, error) {
	rel, err := PagePath(typ, name)
	if err != nil {
		return "", err
	}
	if title == "" {
		title = Title(typ, name)
	}
	if err := writeNew(l.Dir, rel, Template(strings.ToLower(typ), title, now)); err != nil {
		return "", err
	}
	if err := Index(l); err != nil {
		return rel, fmt.Errorf("page created, inventory not updated: %w", err)
	}
	return rel, nil
}

// writeNew creates rel inside dir and fails if it exists (O_EXCL: no check-then-write race).
func writeNew(dir, rel, text string) error {
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("%s %w", rel, ErrExists)
		}
		return err
	}
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Note appends one dated line to the layer's inbox.md. A single O_APPEND write per call keeps
// concurrent agents from interleaving.
func Note(l store.Layer, text string, now time.Time) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "", fmt.Errorf("empty note")
	}
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(l.Dir, "inbox.md")
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()
	line := fmt.Sprintf("- %s: %s\n", now.Format("2006-01-02"), text)
	if st, err := f.Stat(); err == nil && st.Size() == 0 {
		line = "# Inbox\n\nRaw notes, newest last. Fold them into real pages, then delete the line.\n\n" + line
	}
	if _, err := f.WriteString(line); err != nil {
		return "", err
	}
	return p, nil
}

// reserved files are not part of the inventory.
func reserved(rel string) bool {
	switch rel {
	case "pages.md", "log.md", "inbox.md", "README.md":
		return true
	}
	return false
}

// Index regenerates the inventory block in the layer's pages.md, creating the file or the block
// when missing and leaving everything outside the markers untouched.
func Index(l store.Layer) error {
	pages, err := wiki.Load([]store.Layer{l}, wiki.Filter{})
	if err != nil {
		return err
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].Rel < pages[j].Rel })
	var b strings.Builder
	b.WriteString(InventoryStart + "\n")
	b.WriteString("<!-- generated by `engram index`; edit outside this block -->\n\n")
	b.WriteString("| Page | Type | Title |\n|------|------|-------|\n")
	for _, p := range pages {
		if reserved(p.Rel) {
			continue
		}
		fmt.Fprintf(&b, "| [%s](./%s) | %s | %s |\n", p.Rel, p.Rel, p.Type, strings.ReplaceAll(p.Title, "|", `\|`))
	}
	b.WriteString(InventoryEnd)

	file := filepath.Join(l.Dir, "pages.md")
	old, err := os.ReadFile(file)
	var out string
	switch {
	case os.IsNotExist(err):
		out = "---\ntype: index\ntitle: Pages\n---\n\n# Pages\n\n## Inventory\n\n" + b.String() + "\n"
	case err != nil:
		return err
	default:
		out = replaceBlock(string(old), b.String())
	}
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	if string(old) == out {
		return nil
	}
	return writeAtomic(file, out)
}

func replaceBlock(src, block string) string {
	nl := "\n"
	if strings.Contains(src, "\r\n") {
		nl = "\r\n"
		src = strings.ReplaceAll(src, "\r\n", "\n")
	}
	var out string
	s := strings.Index(src, InventoryStart)
	e := strings.Index(src, InventoryEnd)
	if s >= 0 && e > s {
		out = src[:s] + block + src[e+len(InventoryEnd):]
	} else {
		out = strings.TrimRight(src, "\n") + "\n\n## Inventory\n\n" + block + "\n"
	}
	return strings.ReplaceAll(out, "\n", nl)
}

// writeAtomic writes through a temp file in the same directory, then renames over the target.
func writeAtomic(file, text string) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), ".engram-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.WriteString(text); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, file); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}
