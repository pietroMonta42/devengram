// Package repo finds the repository a command runs in, without spawning git.
//
// Walking up to `.git` in-process saves a ~25 ms subprocess on every call (see DESIGN.md §4).
package repo

import (
	"bufio"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ErrNotRepo is returned when no project root can be found above the folder.
var ErrNotRepo = errors.New("no project found here (no .git, no .engram/, no manifest in this folder or above)")

// Info describes the checkout a command runs in.
type Info struct {
	Root     string // working tree this command runs in (a linked worktree has its own)
	MainRoot string // the main checkout; linked worktrees resolve to it so they share a private layer
	Name     string // folder name of MainRoot
	Git      bool   // a git checkout: HEAD, ls-files and status are available
	ID       string // Name + 6 hex of the remote URL (or of MainRoot's path when there is no remote)
}

// Find walks up from start looking for the project root. Git is a plus, not a requirement:
//
//  1. the nearest `.git` (folder, or file for a linked worktree): exact root, remote-based id, worktrees;
//  2. else the nearest folder holding a `.engram/` (a shared layer defines its project);
//  3. else the nearest folder with a project manifest (package.json, go.mod, pyproject.toml, ...).
func Find(start string) (*Info, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return nil, err
	}
	var withEngram, withManifest string
	home, _ := os.UserHomeDir()
	home = real(home) // temp and home paths may use 8.3 short names on Windows
	for {
		g := filepath.Join(dir, ".git")
		if st, err := os.Stat(g); err == nil {
			info := &Info{Root: dir, MainRoot: dir, Git: true}
			common := g
			if !st.IsDir() { // linked worktree or submodule: `.git` is a file "gitdir: <path>"
				if gd, ok := readGitdir(g, dir); ok {
					common = commonDir(gd)
					if filepath.Base(common) == ".git" {
						info.MainRoot = filepath.Dir(common)
					}
				}
			}
			info.Name = filepath.Base(info.MainRoot)
			info.ID = info.Name + "-" + shortHash(remoteURL(common), info.MainRoot)
			return info, nil
		}
		// The home folder (and anything above it) is never a project: it holds ~/.engram and often a stray manifest.
		if !atOrAbove(real(dir), home) {
			if withEngram == "" && isDir(filepath.Join(dir, ".engram")) {
				withEngram = dir
			}
			if withManifest == "" && hasManifest(dir) {
				withManifest = dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if withEngram != "" {
		return Local(withEngram), nil
	}
	if withManifest != "" {
		return Local(withManifest), nil
	}
	return nil, ErrNotRepo
}

// Local describes a project folder that is not a git checkout: its id comes from the folder path.
func Local(dir string) *Info {
	dir, _ = filepath.Abs(dir)
	name := filepath.Base(dir)
	return &Info{Root: dir, MainRoot: dir, Name: name, ID: name + "-" + shortHash("", dir)}
}

// real resolves symlinks and Windows short names, falling back to the path as given.
func real(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// atOrAbove: dir is home itself or one of its ancestors.
func atOrAbove(dir, home string) bool {
	if home == "" {
		return false
	}
	rel, err := filepath.Rel(dir, home)
	return err == nil && !strings.HasPrefix(rel, "..")
}

func isDir(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

var manifestNames = []string{"package.json", "go.mod", "pyproject.toml", "setup.py", "Cargo.toml", "pom.xml",
	"build.gradle", "build.gradle.kts", "Gemfile", "composer.json", "mix.exs", "deno.json", "Makefile"}

func hasManifest(dir string) bool {
	for _, m := range manifestNames {
		if st, err := os.Stat(filepath.Join(dir, m)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

func readGitdir(file, base string) (string, bool) {
	b, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(b))
	if !strings.HasPrefix(line, "gitdir:") {
		return "", false
	}
	p := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	return filepath.Clean(p), true
}

// commonDir follows a worktree's gitdir to the shared git directory via its `commondir` file.
func commonDir(gitdir string) string {
	b, err := os.ReadFile(filepath.Join(gitdir, "commondir"))
	if err != nil {
		return gitdir
	}
	p := strings.TrimSpace(string(b))
	if !filepath.IsAbs(p) {
		p = filepath.Join(gitdir, p)
	}
	return filepath.Clean(p)
}

var urlRe = regexp.MustCompile(`^\s*url\s*=\s*(.+?)\s*$`)

// remoteURL returns origin's URL (or the first remote's) from the git config, "" when none.
func remoteURL(commonGitDir string) string {
	f, err := os.Open(filepath.Join(commonGitDir, "config"))
	if err != nil {
		return ""
	}
	defer f.Close()
	var first, origin string
	inRemote, inOrigin := false, false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			inRemote = strings.HasPrefix(line, "[remote ")
			inOrigin = line == `[remote "origin"]`
			continue
		}
		if !inRemote {
			continue
		}
		if m := urlRe.FindStringSubmatch(line); m != nil {
			if first == "" {
				first = m[1]
			}
			if inOrigin {
				origin = m[1]
			}
		}
	}
	if origin != "" {
		return origin
	}
	return first
}

// NormalizeURL makes ssh/https/.git variants of one remote hash the same.
func NormalizeURL(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	u = strings.TrimSuffix(u, ".git")
	u = strings.TrimSuffix(u, "/")
	for _, p := range []string{"https://", "http://", "ssh://", "git://"} {
		u = strings.TrimPrefix(u, p)
	}
	if i := strings.Index(u, "@"); i >= 0 {
		u = u[i+1:]
	}
	return strings.Replace(u, ":", "/", 1)
}

func shortHash(remote, mainRoot string) string {
	key := NormalizeURL(remote)
	if key == "" {
		key = filepath.ToSlash(filepath.Clean(mainRoot))
	}
	sum := sha1.Sum([]byte(key))
	return hex.EncodeToString(sum[:])[:6]
}
