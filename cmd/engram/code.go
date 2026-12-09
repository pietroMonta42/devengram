package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pietro/devengram/internal/hook"
	"github.com/pietro/devengram/internal/repo"
	"github.com/pietro/devengram/internal/stats"
	"github.com/pietro/devengram/internal/verify"
	"github.com/pietro/devengram/internal/wiki"
)

// resolveSymlinks returns an absolute path with symlinks resolved on the longest existing prefix.
func resolveSymlinks(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	var tail []string
	cur := abs
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{r}, tail...)
			return filepath.Join(parts...)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

// repoRel turns a file argument (absolute, or relative to the current folder) into a path
// relative to the repo root, with forward slashes. Outside the repo it is returned as typed.
func repoRel(root, arg string) string {
	abs := resolveSymlinks(arg)
	if root != "" {
		if rel, err := filepath.Rel(resolveSymlinks(root), abs); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(arg)
}

func cmdNear(args []string) error {
	var c common
	n := 10
	fs := newFlags("near")
	c.bind(fs)
	fs.IntVar(&n, "n", 10, "max results")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: engram near <file|dir> [flags]")
	}
	layers, info, err := c.layers()
	if err != nil {
		return err
	}
	root := ""
	if info != nil {
		root = info.Root
	}
	query := repoRel(root, pos[0])
	pages, err := wiki.Load(layers, c.filter())
	if err != nil {
		return err
	}
	hits := wiki.Near(pages, query, n)
	defer stats.Record(stats.Path(info), "near", len(hits), query)
	if len(hits) == 0 {
		fmt.Printf("nothing known about %s\n", query)
		return nil
	}
	multi := len(layers) > 1
	for _, h := range hits {
		tag := ""
		if multi {
			tag = "  [" + h.Layer + "]"
		}
		fmt.Printf("%-8s %s%s\n         %s\n", wiki.RelName(h.Rel), h.Ref(), tag, h.Text)
	}
	return nil
}

func cmdVerify(args []string) error {
	var c common
	fs := newFlags("verify")
	c.bind(fs)
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: engram verify <page>...   (stamps the current HEAD after you confirmed the page is still true)")
	}
	layers, info, err := c.layers()
	if err != nil {
		return err
	}
	root := ""
	if info != nil {
		root = info.Root
	} else if cwd, _ := os.Getwd(); cwd != "" {
		if i, e := repo.Find(cwd); e == nil {
			root = i.Root
		}
	}
	if root == "" {
		return fmt.Errorf("verify needs a project folder (no .git, .engram or manifest found)")
	}
	head, err := verify.Head(root)
	if err != nil {
		return err
	}
	for _, name := range pos {
		l, file, err := verify.Locate(layers, name, c.layer)
		if err != nil {
			return err
		}
		if err := verify.Stamp(file, head); err != nil {
			return err
		}
		fmt.Printf("verified %s at %s  [%s]\n", strings.TrimPrefix(filepath.ToSlash(strings.TrimPrefix(file, l.Dir)), "/"), head, l.Label)
	}
	return nil
}

func cmdStale(args []string) error {
	var c common
	fs := newFlags("stale")
	c.bind(fs)
	if _, err := parse(fs, args); err != nil {
		return err
	}
	layers, info, err := c.layers()
	if err != nil {
		return err
	}
	if info == nil {
		return fmt.Errorf("stale needs a project folder (no .git, .engram or manifest found)")
	}
	pages, err := wiki.Load(layers, c.filter())
	if err != nil {
		return err
	}
	rep := verify.Stale(info.Root, pages)
	multi := len(layers) > 1
	for _, s := range rep.Stale {
		tag := ""
		if multi {
			tag = " [" + s.Layer + "]"
		}
		more := ""
		if len(s.Changed) > 3 {
			more = fmt.Sprintf(" (+%d)", len(s.Changed)-3)
			s.Changed = s.Changed[:3]
		}
		fmt.Printf("stale    %s%s  verified %s; changed: %s%s\n", s.Page, tag, s.Commit, strings.Join(s.Changed, ", "), more)
	}
	for _, s := range rep.Unknown {
		fmt.Printf("unknown  %s  verified %s; %s\n", s.Page, s.Commit, s.Unknown)
	}
	fmt.Printf("%d stale, %d unknown, %d up to date, %d without a verified stamp (engram verify <page>)\n",
		len(rep.Stale), len(rep.Unknown), rep.Fresh, rep.Unverified)
	return nil
}

func cmdStats(args []string) error {
	var since string
	var reset bool
	fs := newFlags("stats")
	fs.StringVar(&since, "since", "", "only the last N days, e.g. 30d (default: everything)")
	fs.BoolVar(&reset, "reset", false, "delete the recorded counters")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	info, err := repo.Find(cwd)
	if err != nil && os.Getenv("ENGRAM_HOME") == "" {
		return err
	}
	path := stats.Path(info)
	if path == "" {
		return fmt.Errorf("no counters for this folder (ENGRAM_NO_STATS set, or not in a repo)")
	}
	if reset {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		fmt.Println("counters deleted:", path)
		return nil
	}
	var from time.Time
	if since != "" {
		d, err := strconv.Atoi(strings.TrimSuffix(since, "d"))
		if err != nil || d < 1 {
			return fmt.Errorf("--since wants a number of days, like 30d")
		}
		from = time.Now().AddDate(0, 0, -d)
	}
	ev, err := stats.Load(path, from)
	if os.IsNotExist(err) {
		fmt.Println("no usage recorded yet")
		return nil
	}
	if err != nil {
		return err
	}
	for _, l := range stats.Summarize(ev).Lines() {
		fmt.Println(l)
	}
	return nil
}

// cmdPreEdit is `engram hook pre-edit`, a PreToolUse hook on Edit/Write: before a file is edited it
// hands the agent the rules of that file's area and any notes about the file (once per session).
// It must never block or break a tool call, so every problem ends in silence.
func cmdPreEdit(in io.Reader) error {
	if v := os.Getenv("ENGRAM_PRE_EDIT"); v == "0" || v == "off" || v == "false" {
		return nil
	}
	var ev struct {
		SessionID string `json:"session_id"`
		AgentID   string `json:"agent_id"` // set for a subagent's tool calls (own context, own "already shown")
		Cwd       string `json:"cwd"`
		ToolInput struct {
			FilePath string `json:"file_path"`
		} `json:"tool_input"`
	}
	if json.NewDecoder(in).Decode(&ev) != nil || ev.ToolInput.FilePath == "" {
		return nil
	}
	if ev.Cwd != "" {
		_ = os.Chdir(ev.Cwd)
	}
	var c common
	layers, info, err := c.layers()
	if err != nil || len(layers) == 0 || info == nil {
		return nil
	}
	file := ev.ToolInput.FilePath
	if !filepath.IsAbs(file) {
		file = filepath.Join(info.Root, file)
	}
	rel := repoRel(info.Root, file)
	if rel == filepath.ToSlash(file) && filepath.IsAbs(file) {
		return nil // outside the project
	}
	for _, l := range layers {
		if r, err := filepath.Rel(resolveSymlinks(l.Dir), resolveSymlinks(file)); err == nil && !strings.HasPrefix(r, "..") {
			return nil // editing the memory itself: the PostToolUse check covers that
		}
	}
	text := hook.PreEdit(layers, rel, hook.NewFileSeen(ev.SessionID, ev.AgentID))
	if text == "" {
		return nil
	}
	stats.Record(stats.Path(info), "pre-edit", strings.Count(text, "\n- "), rel)
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName":     "PreToolUse",
		"additionalContext": text,
	}})
}
