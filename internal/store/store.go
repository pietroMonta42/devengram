// Package store resolves which directories hold a repo's memory (DESIGN.md §3, §4).
package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pietro/devengram/internal/repo"
)

// Layer is one directory of pages. A repo has up to two: shared (in the repo) and private (yours).
type Layer struct {
	Kind   string // "shared" | "private"
	Label  string // what to show next to a hit, e.g. "shared", "private", "private(legacy)"
	Dir    string
	Legacy bool // the old ~/ai-repos/<repo>/wiki location, read until `engram import` moves it
}

// Resolve returns the existing layers for the repo, shared first. No config is needed to read.
//
//  1. ENGRAM_HOME overrides everything (tests, CI).
//  2. shared  = <repo root>/.engram/
//  3. private = ~/.engram/<id>/
//  4. legacy  = ~/ai-repos/<repo>/wiki/  (only when there is no private layer yet)
func Resolve(info *repo.Info) []Layer {
	if h := os.Getenv("ENGRAM_HOME"); h != "" {
		return []Layer{{Kind: "private", Label: "env", Dir: h}}
	}
	var out []Layer
	if info == nil {
		return out
	}
	if d := filepath.Join(info.Root, ".engram"); isDir(d) {
		out = append(out, Layer{Kind: "shared", Label: "shared", Dir: d})
	}
	home, _ := os.UserHomeDir()
	if d := filepath.Join(home, ".engram", info.ID); isDir(d) {
		out = append(out, Layer{Kind: "private", Label: "private", Dir: d})
	} else if d := legacyDir(home, info.Name); isDir(d) {
		out = append(out, Layer{Kind: "private", Label: "private(legacy)", Dir: d, Legacy: true})
	}
	return out
}

func legacyDir(home, name string) string {
	root := os.Getenv("AI_REPOS_ROOT")
	if root == "" {
		root = filepath.Join(home, "ai-repos")
	}
	return filepath.Join(root, name, "wiki")
}

// FromDir wraps an explicit directory (--dir) as a single private layer.
func FromDir(dir string) []Layer {
	return []Layer{{Kind: "private", Label: "dir", Dir: dir}}
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// Target picks the layer a write goes to. kind is "shared" or "private".
//
//   - ENGRAM_HOME wins, as for reads.
//   - shared  = <repo root>/.engram/ (created on demand).
//   - private = ~/.engram/<id>/ (created on demand). The legacy ~/ai-repos/<repo>/wiki is never
//     written to: creating ~/.engram/<id> would shadow it (Resolve prefers it), and its pages.md
//     is hand-written in the old layout. Writing there waits for `engram import`.
func Target(info *repo.Info, kind string) (Layer, error) {
	if h := os.Getenv("ENGRAM_HOME"); h != "" {
		return Layer{Kind: kind, Label: "env", Dir: h}, nil
	}
	if info == nil {
		return Layer{}, repo.ErrNotRepo
	}
	if kind == "shared" {
		return Layer{Kind: "shared", Label: "shared", Dir: filepath.Join(info.Root, ".engram")}, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return Layer{}, err
	}
	d := filepath.Join(home, ".engram", info.ID)
	if !isDir(d) && isDir(legacyDir(home, info.Name)) {
		return Layer{}, fmt.Errorf("the private memory of '%s' is still the legacy wiki (%s), which engram does not write to: "+
			"use --shared, set ENGRAM_HOME/--dir, or wait for `engram import`", info.Name, legacyDir(home, info.Name))
	}
	return Layer{Kind: "private", Label: "private", Dir: d}, nil
}

// Storage reads `storage = "in-repo|local|external"` from ~/.config/engram/config.toml (default in-repo).
func Storage() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "in-repo"
	}
	b, err := os.ReadFile(filepath.Join(home, ".config", "engram", "config.toml"))
	if err != nil {
		return "in-repo"
	}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != "storage" {
			continue
		}
		v = strings.Trim(strings.TrimSpace(strings.SplitN(v, "#", 2)[0]), `"'`)
		switch v {
		case "in-repo", "local", "external":
			return v
		}
	}
	return "in-repo"
}

// PrivateDir is ~/.engram/<id>, whether or not it exists and even when a legacy wiki is present
// (the destination of `engram import`).
func PrivateDir(info *repo.Info) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".engram", info.ID), nil
}
