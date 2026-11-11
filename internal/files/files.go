// Package files lists a project's files with git when there is a checkout, with a plain walk otherwise.
package files

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "bin": true, "obj": true, "target": true,
	"out": true, "venv": true, ".venv": true, "__pycache__": true, "coverage": true, ".next": true,
}

const maxFiles = 100000

// List returns the project's files, relative to root with forward slashes. With git: tracked and
// untracked files minus ignored ones. Without: a walk that skips hidden and build folders.
func List(root string) []string {
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		if out, err := exec.Command("git", "-C", root, "ls-files", "-co", "--exclude-standard").Output(); err == nil {
			var res []string
			for _, l := range strings.Split(string(out), "\n") {
				if l = strings.TrimSpace(l); l != "" {
					res = append(res, l)
				}
			}
			return res
		}
	}
	var res []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && (strings.HasPrefix(d.Name(), ".") || skipDirs[d.Name()]) {
				return filepath.SkipDir
			}
			return nil
		}
		if len(res) >= maxFiles {
			return filepath.SkipAll
		}
		rel, _ := filepath.Rel(root, p)
		res = append(res, filepath.ToSlash(rel))
		return nil
	})
	return res
}
