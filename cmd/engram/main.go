// engram — a developer's memory for a repo. See DESIGN.md.
//
// Read path: where, hook session-start, search, grep, read. Write path (write.go): new, note, index, check, init.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/pietro/devengram/internal/hook"
	"github.com/pietro/devengram/internal/repo"
	"github.com/pietro/devengram/internal/stats"
	"github.com/pietro/devengram/internal/store"
	"github.com/pietro/devengram/internal/wiki"
)

const version = "0.1.0-dev"

const usage = `engram ` + version + ` — a developer's memory for a repo

  engram where                         the repo, its id and the layers found
  engram hook session-start            short context block for a SessionStart hook
  engram hook pre-edit                 PreToolUse hook: rules of the file's area + notes about it, once per session
  engram search <terms> [flags]        BM25 over sections and table rows
  engram grep <regex> [flags]          regex over page lines
  engram read [<page>[#section]]       print one section or page; no argument = index.md + project overview (--area DIR = that sub-wiki's index)

  engram new <type> [name] [--shared]  page from a template, registered in pages.md (types: index playbook triage flow topic decision)
  engram note "<text>"                 dated line appended to the private inbox.md
  engram index                         regenerate the inventory block of pages.md
  engram check [pages…] [--changed]    lint: frontmatter, links, refs, orphans, sizes, secrets (exit 1 on errors only)
  engram init [--scale auto|small|medium|large] [--shared|--private]   skeleton from folder and manifest names
  engram import [<wiki-dir>] [--shared]  copy an agent-wiki folder (default: the legacy one) into the layer
  engram stats [--since 30d] [--reset]  local usage counters: is the memory used, and does it answer?
  engram near <file|dir>               what the memory knows about a path (exact, suffix, folder, sibling)
  engram verify <page>...              stamp verified: <HEAD> after you confirmed the page is still true
  engram stale                         stamped pages whose referenced files changed since

flags (search/grep/read): --area DIR  --type TYPE  --layer shared|private  --all  --dir PATH
search: -n N (default 5, max 20)  --near FILE (repeatable; hits about that file first)
grep:   -i  -n N (default 50)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	args := os.Args[2:]
	switch os.Args[1] {
	case "where":
		run(cmdWhere(args))
	case "hook":
		if len(args) == 1 && args[0] == "session-start" {
			run(cmdHook())
			return
		}
		if len(args) == 1 && args[0] == "pre-edit" {
			run(cmdPreEdit(os.Stdin))
			return
		}
		fmt.Fprintln(os.Stderr, "usage: engram hook session-start | pre-edit")
		os.Exit(2)
	case "search":
		run(cmdSearch(args))
	case "grep":
		run(cmdGrep(args))
	case "read":
		run(cmdRead(args))
	case "new":
		run(cmdNew(args))
	case "note":
		run(cmdNote(args))
	case "index":
		run(cmdIndex(args))
	case "check":
		run(cmdCheck(args))
	case "init":
		run(cmdInit(args))
	case "import":
		run(cmdImport(args))
	case "stats":
		run(cmdStats(args))
	case "near":
		run(cmdNear(args))
	case "verify":
		run(cmdVerify(args))
	case "stale":
		run(cmdStale(args))
	case "version", "--version":
		fmt.Println("engram", version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

func run(err error) {
	if err != nil {
		if err != errCheckFailed {
			fmt.Fprintln(os.Stderr, "engram:", err)
		}
		os.Exit(1)
	}
}

// common holds the flags every reading command shares.
type common struct {
	dir, area, typ, layer string
	all                   bool
}

func (c *common) bind(fs *flag.FlagSet) {
	fs.StringVar(&c.dir, "dir", "", "read this directory as a single layer instead of resolving the repo's")
	fs.StringVar(&c.area, "area", "", "only pages under this folder")
	fs.StringVar(&c.typ, "type", "", "only pages of this type (triage, playbook, flow, topic, …)")
	fs.StringVar(&c.layer, "layer", "", "shared | private")
	fs.BoolVar(&c.all, "all", false, "include log.md and inbox.md")
}

func (c *common) filter() wiki.Filter {
	return wiki.Filter{Area: c.area, Type: strings.ToLower(c.typ), Layer: c.layer, All: c.all}
}

// layers resolves the layers for the current directory (or --dir).
func (c *common) layers() ([]store.Layer, *repo.Info, error) {
	if c.dir != "" {
		return store.FromDir(c.dir), nil, nil
	}
	cwd, _ := os.Getwd()
	info, err := repo.Find(cwd)
	if err != nil && os.Getenv("ENGRAM_HOME") == "" {
		return nil, nil, err
	}
	return store.Resolve(info), info, nil
}

// parse allows flags after positional arguments (`engram search heartbeat -n 3`).
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

func cmdWhere(args []string) error {
	var c common
	fs := newFlags("where")
	c.bind(fs)
	if _, err := parse(fs, args); err != nil {
		return err
	}
	layers, info, err := c.layers()
	if err != nil {
		return err
	}
	exe, _ := os.Executable()
	fmt.Printf("engram %s (%s)\n", version, exe)
	if info != nil {
		fmt.Printf("repo    %s\nroot    %s\nmain    %s\nid      %s\n", info.Name, info.Root, info.MainRoot, info.ID)
	}
	if len(layers) == 0 {
		fmt.Println("layers  none (no .engram/ in the repo, no ~/.engram/<id>/)")
	}
	for _, l := range layers {
		fmt.Printf("layer   %-16s %s\n", l.Label, l.Dir)
	}
	return nil
}

func cmdHook() error {
	forgetOnCompact(os.Stdin)
	var c common
	layers, info, err := c.layers()
	if err != nil {
		return nil // not a repo: stay silent, a hook must never break a session
	}
	for _, l := range sessionStart(layers, info) {
		fmt.Println(l)
	}
	return nil
}

// sessionStart is the text of the SessionStart hook: generated content only, no page prose.
func sessionStart(layers []store.Layer, info *repo.Info) []string {
	name := "?"
	if info != nil {
		name = info.Name
	}
	if len(layers) == 0 {
		return []string{fmt.Sprintf("engram: no memory store for repo '%s' yet.", name)}
	}
	pages, _ := wiki.Load(layers, wiki.Filter{})
	byLayer := map[string]int{}
	for _, p := range pages {
		byLayer[p.Layer]++
	}
	out := []string{fmt.Sprintf("engram: memory for repo '%s' — search it before crawling the repo.", name)}
	for _, l := range layers {
		out = append(out, fmt.Sprintf("  %-16s %s (%d pages)", l.Label, l.Dir, byLayer[l.Label]))
	}
	for _, line := range wiki.Summarize(pages).Lines(6) {
		out = append(out, "  "+line)
	}
	return append(out, "  use: engram search <terms> · engram read <page>[#section] · engram grep <regex> · engram where")
}

func cmdSearch(args []string) error {
	var c common
	var near multi
	n := 5
	fs := newFlags("search")
	c.bind(fs)
	fs.IntVar(&n, "n", 5, "number of results (max 20)")
	fs.Var(&near, "near", "a file being edited; hits about it come first (repeatable)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: engram search <terms> [flags]")
	}
	if n < 1 || n > 20 {
		n = 5
	}
	layers, info, err := c.layers()
	if err != nil {
		return err
	}
	pages, err := wiki.Load(layers, c.filter())
	if err != nil {
		return err
	}
	hits, err := wiki.Search(pages, strings.Join(pos, " "), n, near)
	if err != nil {
		return err
	}
	defer stats.Record(stats.Path(info), "search", len(hits), strings.Join(pos, " "))
	if len(hits) == 0 {
		fmt.Printf("no matches for: %s\n", strings.Join(pos, " "))
		return nil
	}
	multiLayer := len(layers) > 1
	for i, h := range hits {
		tag := ""
		if multiLayer {
			tag = "  [" + h.Layer + "]"
		}
		fmt.Printf("%d. %s%s\n   %s\n", i+1, h.Ref(), tag, h.Text)
	}
	return nil
}

func cmdGrep(args []string) error {
	var c common
	var ic bool
	n := 50
	fs := newFlags("grep")
	c.bind(fs)
	fs.BoolVar(&ic, "i", false, "ignore case")
	fs.IntVar(&n, "n", 50, "max matching lines")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: engram grep <regex> [flags]")
	}
	layers, info, err := c.layers()
	if err != nil {
		return err
	}
	pages, err := wiki.Load(layers, c.filter())
	if err != nil {
		return err
	}
	hits, err := wiki.Grep(pages, pos[0], ic, n)
	if err != nil {
		return err
	}
	defer stats.Record(stats.Path(info), "grep", len(hits), pos[0])
	if len(hits) == 0 {
		fmt.Printf("no matches for: %s\n", pos[0])
		return nil
	}
	for _, h := range hits {
		fmt.Printf("%s:%d: %s\n", h.Page, h.Line, h.Text)
	}
	return nil
}

func cmdRead(args []string) error {
	var c common
	fs := newFlags("read")
	c.bind(fs)
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return fmt.Errorf("usage: engram read [<page>[#section]] [--area DIR]")
	}
	layers, info, err := c.layers()
	if err != nil {
		return err
	}
	refs := pos
	if len(pos) == 0 {
		refs = startPages(c.area)
	}
	var secs []wiki.Section
	for _, ref := range refs {
		got, err := wiki.Read(layers, ref, c.layer)
		if err != nil {
			if len(pos) == 1 {
				return err
			}
			continue // start pages are best effort
		}
		secs = append(secs, got...)
	}
	if len(secs) == 0 {
		return fmt.Errorf("no index.md to start from (try `engram search <terms>`)")
	}
	if len(pos) == 0 {
		defer stats.Record(stats.Path(info), "read", len(secs), "(start)")
	} else {
		defer stats.Record(stats.Path(info), "read", len(secs), secs[0].Page+"#"+secs[0].Slug)
	}
	multi := len(layers) > 1
	for i, s := range secs {
		if i > 0 {
			fmt.Println()
		}
		if multi || len(refs) > 1 {
			fmt.Printf("<!-- %s: %s -->\n", s.Layer, s.Page)
		}
		fmt.Println(s.Text)
	}
	return nil
}

// startPages are what `engram read` prints with no argument: the hub, and the project overview
// when there is one. With --area, that sub-wiki's index instead.
func startPages(area string) []string {
	if area = strings.Trim(area, "/"); area != "" {
		return []string{area + "/index"}
	}
	return []string{"index", "project-overview", "overview"}
}

// forgetOnCompact reads the SessionStart input (when there is one: a terminal gives none) and, if the
// conversation was compacted or cleared, forgets which rules the pre-edit hook already showed.
func forgetOnCompact(in *os.File) {
	if st, err := in.Stat(); err != nil || st.Mode()&os.ModeCharDevice != 0 {
		return
	}
	type input struct {
		SessionID string `json:"session_id"`
		Source    string `json:"source"`
	}
	// A hook's stdin holds its JSON at once; an open pipe with nothing in it (a mintty terminal, a
	// wrapper script) must not hang the session start, so give up after a short wait.
	got := make(chan input, 1)
	go func() {
		var ev input
		if json.NewDecoder(in).Decode(&ev) == nil {
			got <- ev
		}
	}()
	select {
	case ev := <-got:
		if ev.Source == "compact" || ev.Source == "clear" {
			hook.Forget(ev.SessionID)
		}
	case <-time.After(150 * time.Millisecond):
	}
}
