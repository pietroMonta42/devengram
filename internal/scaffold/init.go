package scaffold

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pietro/devengram/internal/store"
)

// Plan is what Detect found by listing folder and manifest names. No file is opened.
type Plan struct {
	Scale       string   // small | medium | large
	TopDirs     int      // top-level source folders (noise folders excluded)
	Deployables []string // folders (top level or one below) that hold a manifest, e.g. backend/orchestrator-api
}

var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "bin": true, "obj": true,
	"target": true, "out": true, "venv": true, "__pycache__": true, "coverage": true, "tmp": true,
}

var manifests = map[string]bool{
	"package.json": true, "go.mod": true, "pyproject.toml": true, "setup.py": true, "requirements.txt": true,
	"cargo.toml": true, "pom.xml": true, "build.gradle": true, "build.gradle.kts": true, "gemfile": true,
	"composer.json": true, "dockerfile": true, "chart.yaml": true, "mix.exs": true, "deno.json": true,
}

func isManifest(name string) bool {
	n := strings.ToLower(name)
	return manifests[n] || strings.HasSuffix(n, ".csproj") || strings.HasSuffix(n, ".sln") || strings.HasSuffix(n, ".fsproj")
}

func sourceDir(name string) bool {
	return !strings.HasPrefix(name, ".") && !skipDirs[strings.ToLower(name)]
}

// Detect lists the top two levels of root and picks a scale.
//
//	large  >= 4 deployables (a manifest of their own)
//	medium 2-3 deployables, or >= 6 top-level folders
//	small  everything else
func Detect(root string) (Plan, error) {
	top, err := os.ReadDir(root)
	if err != nil {
		return Plan{}, err
	}
	var p Plan
	for _, d := range top {
		if !d.IsDir() || !sourceDir(d.Name()) {
			continue
		}
		p.TopDirs++
		kids, _ := os.ReadDir(filepath.Join(root, d.Name()))
		if hasManifest(kids) {
			p.Deployables = append(p.Deployables, d.Name())
			continue
		}
		for _, k := range kids {
			if !k.IsDir() || !sourceDir(k.Name()) {
				continue
			}
			sub, _ := os.ReadDir(filepath.Join(root, d.Name(), k.Name()))
			if hasManifest(sub) {
				p.Deployables = append(p.Deployables, d.Name()+"/"+k.Name())
			}
		}
	}
	sort.Strings(p.Deployables)
	switch n := len(p.Deployables); {
	case n >= 4:
		p.Scale = "large"
	case n >= 2 || p.TopDirs >= 6:
		p.Scale = "medium"
	default:
		p.Scale = "small"
	}
	return p, nil
}

func hasManifest(es []os.DirEntry) bool {
	for _, e := range es {
		if !e.IsDir() && isManifest(e.Name()) {
			return true
		}
	}
	return false
}

// Init creates the skeleton for plan.Scale in the layer. Existing files are left alone; the
// returned lists say what was created and what was already there.
func Init(l store.Layer, repoName string, plan Plan, now time.Time) (created, skipped []string, err error) {
	files := map[string]string{}
	put := func(typ, area, title string) {
		rel, _ := PagePath(typ, area)
		files[rel] = Template(typ, title, now)
	}
	put("playbook", "", "Playbook")
	put("triage", "", "Triage")
	files["index.md"] = rootIndex(repoName, plan, now)
	if plan.Scale == "medium" || plan.Scale == "large" {
		put("index", "flows", "Flows")
	}
	if plan.Scale == "large" {
		for _, d := range plan.Deployables {
			for _, typ := range []string{"playbook", "triage"} {
				put(typ, d, Title(typ, d))
			}
			files[path.Join(d, "index.md")] = areaIndex(Title("index", d), now)
		}
	}
	rels := make([]string, 0, len(files))
	for r := range files {
		rels = append(rels, r)
	}
	sort.Strings(rels)
	for _, r := range rels {
		err := writeNew(l.Dir, r, files[r])
		switch {
		case err == nil:
			created = append(created, r)
		case errors.Is(err, ErrExists):
			skipped = append(skipped, r)
		default:
			return created, skipped, err
		}
	}
	return created, skipped, Index(l)
}

// areaIndex links the area's playbook and triage so they are not orphans from the first minute.
func areaIndex(title string, now time.Time) string {
	return Template("index", title, now) + "| Need | Page |\n|------|------|\n" +
		"| Rules to follow here | [playbook.md](./playbook.md) |\n| Symptom in this area | [triage.md](./triage.md) |\n"
}

func rootIndex(repoName string, plan Plan, now time.Time) string {
	b := Template("index", repoName+" — index", now)
	b += "Hub: start here, then go to the right page.\n\n"
	b += "| Need | Page |\n|------|------|\n"
	b += "| Rules to follow | [playbook.md](./playbook.md) |\n| Symptom, unknown area | [triage.md](./triage.md) |\n| Everything, generated | [pages.md](./pages.md) |\n"
	if plan.Scale != "small" {
		b += "| A chain across areas | [flows/index.md](./flows/index.md) |\n"
	}
	if plan.Scale == "large" {
		b += "\n## Go to the right wiki first\n\n| Repo folder | Wiki |\n|-------------|------|\n"
		for _, d := range plan.Deployables {
			b += fmt.Sprintf("| `%s/` | [%s](./%s) |\n", d, path.Join(d, "index.md"), path.Join(d, "index.md"))
		}
	}
	return b
}

// ExcludeLocal adds the .engram folder to .git/info/exclude (storage = "local"), once.
func ExcludeLocal(gitDir string) error {
	f := filepath.Join(gitDir, "info", "exclude")
	old, _ := os.ReadFile(f)
	if strings.Contains(string(old), "\n.engram/") || strings.HasPrefix(string(old), ".engram/") {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	w, err := os.OpenFile(f, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	defer w.Close()
	pre := ""
	if len(old) > 0 && !strings.HasSuffix(string(old), "\n") {
		pre = "\n"
	}
	_, err = w.WriteString(pre + ".engram/\n")
	return err
}

// Import copies the Markdown pages of an existing wiki (the agent-wiki layout) into the layer.
// Pages already in the layer are kept, the source is never touched, and the inventory is refreshed.
func Import(src string, l store.Layer) (copied, skipped []string, err error) {
	err = filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != src && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		rel = filepath.ToSlash(rel)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		switch err := writeNew(l.Dir, rel, string(data)); {
		case err == nil:
			copied = append(copied, rel)
		case errors.Is(err, ErrExists):
			skipped = append(skipped, rel)
		default:
			return err
		}
		return nil
	})
	if err != nil {
		return copied, skipped, err
	}
	return copied, skipped, Index(l)
}
