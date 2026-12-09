package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pietro/devengram/internal/check"
	"github.com/pietro/devengram/internal/repo"
	"github.com/pietro/devengram/internal/scaffold"
	"github.com/pietro/devengram/internal/store"
)

// writeLayer picks the layer a write goes to: --dir, else ENGRAM_HOME, else shared/private of the repo.
func writeLayer(dir string, shared bool) (store.Layer, *repo.Info, error) {
	cwd, _ := os.Getwd()
	info, ferr := repo.Find(cwd)
	return layerFor(info, ferr, dir, shared)
}

// layerFor is writeLayer for an already-found project (ferr: why there is none).
func layerFor(info *repo.Info, ferr error, dir string, shared bool) (store.Layer, *repo.Info, error) {
	if dir != "" {
		kind := "private"
		if shared {
			kind = "shared"
		}
		return store.Layer{Kind: kind, Label: "dir", Dir: dir}, info, nil
	}
	if ferr != nil && os.Getenv("ENGRAM_HOME") == "" {
		return store.Layer{}, nil, ferr
	}
	kind := "private"
	if shared {
		kind = "shared"
	}
	l, err := store.Target(info, kind)
	return l, info, err
}

func cmdNew(args []string) error {
	var dir, title string
	var shared bool
	fs := newFlags("new")
	fs.StringVar(&dir, "dir", "", "write into this directory instead of resolving the repo's layer")
	fs.StringVar(&title, "title", "", "page title (default: derived from the name)")
	fs.BoolVar(&shared, "shared", false, "write to the shared layer (<repo>/.engram) instead of the private one")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 1 || len(pos) > 2 {
		return fmt.Errorf("usage: engram new <type> [name] [--shared] [--title T]   types: %s", strings.Join(scaffold.Types, " "))
	}
	name := ""
	if len(pos) == 2 {
		name = pos[1]
	}
	l, _, err := writeLayer(dir, shared)
	if err != nil {
		return err
	}
	rel, err := scaffold.NewPage(l, pos[0], name, title, time.Now())
	if rel != "" {
		fmt.Printf("created %s  [%s] %s\n", rel, l.Kind, filepath.Join(l.Dir, filepath.FromSlash(rel)))
	}
	return err
}

func cmdNote(args []string) error {
	var dir string
	fs := newFlags("note")
	fs.StringVar(&dir, "dir", "", "write into this directory instead of the private layer")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) == 0 {
		return fmt.Errorf(`usage: engram note "<text>"`)
	}
	l, _, err := writeLayer(dir, false)
	if err != nil {
		return err
	}
	text := strings.Join(pos, " ")
	for _, s := range check.SecretsIn(text) {
		fmt.Fprintf(os.Stderr, "engram: warning: the note looks like it holds a secret: %s\n", s)
	}
	p, err := scaffold.Note(l, text, time.Now())
	if err != nil {
		return err
	}
	fmt.Println("noted in", p)
	return nil
}

func cmdIndex(args []string) error {
	var c common
	fs := newFlags("index")
	c.bind(fs)
	if _, err := parse(fs, args); err != nil {
		return err
	}
	layers, _, err := c.layers()
	if err != nil {
		return err
	}
	for _, l := range layers {
		if c.layer != "" && c.layer != l.Kind {
			continue
		}
		if l.Legacy {
			fmt.Printf("skipped %s: legacy layer, engram does not write there (use `engram import`)\n", l.Dir)
			continue
		}
		if err := scaffold.Index(l); err != nil {
			return err
		}
		fmt.Printf("indexed %s  [%s]\n", filepath.Join(l.Dir, "pages.md"), l.Label)
	}
	if len(layers) == 0 {
		fmt.Println("no layers to index")
	}
	return nil
}

// errCheckFailed makes `check` exit 1 after printing its findings (no extra message).
var errCheckFailed = errors.New("check found errors")

// recentWindow is how recent a private-layer file must be for `check --changed` (no git there).
const recentWindow = 10 * time.Minute

func cmdCheck(args []string) error {
	var c common
	var changed, hook bool
	fs := newFlags("check")
	c.bind(fs)
	fs.BoolVar(&hook, "hook", false, "PostToolUse hook mode: read the tool call from stdin, lint the page just written")
	fs.BoolVar(&changed, "changed", false, "only pages changed in git (shared layer) or modified in the last 10 minutes (private layer)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if hook {
		return checkHook(os.Stdin, c)
	}
	layers, info, err := c.layers()
	if err != nil {
		return err
	}
	opts := check.Options{}
	if info != nil {
		opts.RepoRoot = info.Root
	} else if cwd, _ := os.Getwd(); cwd != "" {
		if i, err := repo.Find(cwd); err == nil {
			opts.RepoRoot = i.Root
		}
	}
	if len(layers) > 0 {
		opts.Hook = len(sessionStart(layers, info))
	}
	errs, warns := 0, 0
	checked := 0
	for _, l := range layers {
		if c.layer != "" && c.layer != l.Kind {
			continue
		}
		checked++
		o := opts
		if len(pos) > 0 {
			if o.Only = onlyPages(l, pos); len(o.Only) == 0 {
				continue
			}
		} else if changed {
			if o.Only = changedPages(l, info); len(o.Only) == 0 {
				continue
			}
		}
		fnds, err := check.Layer(l, o)
		if err != nil {
			return err
		}
		for _, f := range fnds {
			if f.Level == "error" {
				errs++
			} else {
				warns++
			}
			fmt.Printf("[%s] %s\n", f.Layer, f)
		}
	}
	if checked == 0 {
		fmt.Println("engram check: no layers")
		return nil
	}
	if errs+warns == 0 {
		fmt.Println("engram check: no problems")
		return nil
	}
	fmt.Printf("engram check: %d error(s), %d warning(s)\n", errs, warns)
	if errs > 0 {
		return errCheckFailed
	}
	return nil
}

// onlyPages maps the files named on the command line to layer-relative pages of l.
func onlyPages(l store.Layer, files []string) []string {
	var out []string
	lDir := resolveSymlinks(l.Dir)
	for _, f := range files {
		abs := resolveSymlinks(f)
		if rel, err := filepath.Rel(lDir, abs); err == nil && !strings.HasPrefix(rel, "..") && fileExists(abs) {
			out = append(out, filepath.ToSlash(rel))
		} else if fileExists(filepath.Join(l.Dir, filepath.FromSlash(f))) {
			out = append(out, filepath.ToSlash(f))
		}
	}
	return out
}

func fileExists(p string) bool { st, err := os.Stat(p); return err == nil && !st.IsDir() }

// changedPages: for a layer inside the repo, what `git status` reports; otherwise recent mtimes.
func changedPages(l store.Layer, info *repo.Info) []string {
	var out []string
	if l.Kind == "shared" && info != nil && info.Git {
		cmd := exec.Command("git", "-C", info.Root, "status", "--porcelain", "-uall", "--", l.Dir)
		if b, err := cmd.Output(); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if len(line) < 4 || !strings.HasSuffix(line, ".md") {
					continue
				}
				p := strings.TrimSpace(line[3:])
				if i := strings.Index(p, " -> "); i >= 0 {
					p = p[i+4:]
				}
				abs := filepath.Join(info.Root, filepath.FromSlash(strings.Trim(p, `"`)))
				if rel, err := filepath.Rel(l.Dir, abs); err == nil && !strings.HasPrefix(rel, "..") && fileExists(abs) {
					out = append(out, filepath.ToSlash(rel))
				}
			}
			return out
		}
	}
	cut := time.Now().Add(-recentWindow)
	_ = filepath.WalkDir(l.Dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".md") {
			if st, err := d.Info(); err == nil && st.ModTime().After(cut) {
				rel, _ := filepath.Rel(l.Dir, p)
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	return out
}

func cmdInit(args []string) error {
	var dir, scale string
	var shared, private bool
	fs := newFlags("init")
	fs.StringVar(&dir, "dir", "", "create the skeleton in this directory")
	fs.StringVar(&scale, "scale", "auto", "auto | small | medium | large")
	fs.BoolVar(&shared, "shared", false, "shared layer (<repo>/.engram)")
	fs.BoolVar(&private, "private", false, "private layer (~/.engram/<id>)")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	if scale != "auto" && scale != "small" && scale != "medium" && scale != "large" {
		return fmt.Errorf("--scale must be auto, small, medium or large")
	}
	cwd, _ := os.Getwd()
	info, err := repo.Find(cwd)
	if err == repo.ErrNotRepo || (err == nil && !info.Git && !isDirPath(filepath.Join(info.Root, ".engram"))) {
		// no git and no store yet: where you run `init` is the project root, not a guess from manifests
		info, err = repo.Local(cwd), nil
	}
	if err != nil {
		return err
	}
	if home, _ := os.UserHomeDir(); home != "" && sameDir(home, info.Root) && dir == "" && os.Getenv("ENGRAM_HOME") == "" {
		return fmt.Errorf("refusing to init in your home folder (%s): cd into a project first", info.Root)
	}
	storage := store.Storage()
	if !shared && !private {
		shared = storage != "external" // in-repo and local both live in <repo>/.engram
	}
	if shared && private {
		return fmt.Errorf("--shared and --private are exclusive")
	}
	l, _, err := layerFor(info, nil, dir, shared)
	if err != nil {
		return err
	}
	plan, err := scaffold.Detect(info.Root)
	if err != nil {
		return err
	}
	if scale != "auto" {
		plan.Scale = scale
	}
	created, skipped, err := scaffold.Init(l, info.Name, plan, time.Now())
	if err != nil {
		return err
	}
	if storage == "local" && shared && info.Git && dir == "" && os.Getenv("ENGRAM_HOME") == "" {
		if err := scaffold.ExcludeLocal(filepath.Join(info.MainRoot, ".git")); err != nil {
			fmt.Fprintln(os.Stderr, "engram: warning: could not update .git/info/exclude:", err)
		}
	}
	fmt.Printf("scale %s (%d top-level folders, %d with a manifest)  [%s] %s\n", plan.Scale, plan.TopDirs, len(plan.Deployables), l.Kind, l.Dir)
	for _, f := range created {
		fmt.Println("  created", f)
	}
	for _, f := range skipped {
		fmt.Println("  kept   ", f)
	}
	fmt.Println("  fill the tables by hand or with the agent; `engram check` lists what is missing")
	return nil
}

func cmdImport(args []string) error {
	var shared bool
	fs := newFlags("import")
	fs.BoolVar(&shared, "shared", false, "import into the shared layer (<repo>/.engram) instead of the private one")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return fmt.Errorf("usage: engram import [<wiki-dir>] [--shared]")
	}
	cwd, _ := os.Getwd()
	info, err := repo.Find(cwd)
	if err != nil {
		return err
	}
	var src string
	if len(pos) == 1 {
		src = pos[0]
	} else {
		for _, l := range store.Resolve(info) {
			if l.Legacy {
				src = l.Dir
			}
		}
		if src == "" {
			return fmt.Errorf("no legacy wiki found for '%s'; pass the folder: engram import <wiki-dir>", info.Name)
		}
	}
	if st, err := os.Stat(src); err != nil || !st.IsDir() {
		return fmt.Errorf("not a folder: %s", src)
	}
	dest := store.Layer{Kind: "private", Label: "private"}
	if shared {
		dest = store.Layer{Kind: "shared", Label: "shared", Dir: filepath.Join(info.Root, ".engram")}
	} else if dest.Dir, err = store.PrivateDir(info); err != nil {
		return err
	}
	if h := os.Getenv("ENGRAM_HOME"); h != "" {
		dest.Dir = h
	}
	if abs, _ := filepath.Abs(src); filepath.Clean(abs) == filepath.Clean(dest.Dir) {
		return fmt.Errorf("source and destination are the same folder")
	}
	copied, skipped, err := scaffold.Import(src, dest)
	fmt.Printf("imported %d page(s) into %s  [%s]; kept %d already there\n", len(copied), dest.Dir, dest.Kind, len(skipped))
	if err != nil {
		return err
	}
	fmt.Printf("the source %s was not changed; engram now reads %s instead of it (delete the old folder when you are happy)\n", src, dest.Label)
	return nil
}

// checkHook is `engram check --hook`: a PostToolUse hook reads the tool call as JSON on stdin and,
// when the edited file is a page of a layer, lints just that page. Silent when clean or unrelated;
// otherwise it hands the findings back to the agent as additionalContext.
func checkHook(in io.Reader, c common) error {
	var ev struct {
		ToolInput struct {
			FilePath string `json:"file_path"`
		} `json:"tool_input"`
	}
	if json.NewDecoder(in).Decode(&ev) != nil || ev.ToolInput.FilePath == "" || !strings.HasSuffix(ev.ToolInput.FilePath, ".md") {
		return nil
	}
	layers, info, err := c.layers()
	if err != nil || len(layers) == 0 {
		return nil // a hook must never break a session
	}
	opts := check.Options{}
	if info != nil {
		opts.RepoRoot = info.Root
	}
	var lines []string
	for _, l := range layers {
		if l.Legacy {
			continue
		}
		o := opts
		if o.Only = onlyPages(l, []string{ev.ToolInput.FilePath}); len(o.Only) == 0 {
			continue
		}
		fnds, err := check.Layer(l, o)
		if err != nil {
			return nil
		}
		for _, f := range fnds {
			lines = append(lines, fmt.Sprintf("[%s] %s", f.Layer, f))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	if len(lines) > 12 {
		lines = append(lines[:12], fmt.Sprintf("… +%d more (engram check)", len(lines)-12))
	}
	out := map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName":     "PostToolUse",
		"additionalContext": "engram check on the page you just wrote:\n" + strings.Join(lines, "\n"),
	}}
	return json.NewEncoder(os.Stdout).Encode(out)
}

func isDirPath(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

// sameDir compares two folders after resolving symlinks and Windows short names.
func sameDir(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}
