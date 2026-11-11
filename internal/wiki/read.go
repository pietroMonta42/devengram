package wiki

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pietro/devengram/internal/store"
)

// Section is the text `engram read` prints.
type Section struct {
	Layer string
	Page  string
	Slug  string
	Text  string
}

// Read returns `page` (optionally `page#section`) from every layer that has it. The page may omit ".md".
// A section runs from its heading to the next heading of the same or a higher level (subsections included).
func Read(layers []store.Layer, ref, layerKind string) ([]Section, error) {
	page, slug, _ := strings.Cut(ref, "#")
	page = strings.TrimPrefix(filepath.ToSlash(page), "./")
	if !strings.HasSuffix(page, ".md") {
		page += ".md"
	}
	slug = strings.TrimPrefix(slug, "#")
	var out []Section
	for _, l := range layers {
		if layerKind != "" && l.Kind != layerKind {
			continue
		}
		path := filepath.Join(l.Dir, filepath.FromSlash(page))
		if !within(l.Dir, path) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		text, ok := section(string(data), slug)
		if !ok {
			continue
		}
		out = append(out, Section{Layer: l.Label, Page: page, Slug: slug, Text: text})
	}
	if len(out) == 0 {
		if slug != "" {
			return nil, fmt.Errorf("no section %q in page %q (try `engram search`)", slug, page)
		}
		return nil, fmt.Errorf("no page %q (try `engram search`)", page)
	}
	return out, nil
}

// within refuses `../` escapes: refs come from tool arguments an agent may have been handed by a page.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

func section(src, slug string) (string, bool) {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	if slug == "" {
		return strings.TrimRight(src, "\n"), true
	}
	lines := strings.Split(src, "\n")
	seen := map[string]int{}
	start, level := -1, 0
	inFence := false
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			inFence = !inFence
		}
		if inFence {
			continue
		}
		m := headingRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		s := Slug(m[2])
		if n := seen[s]; n > 0 {
			seen[s]++
			s = s + "-" + itoa(n)
		} else {
			seen[s] = 1
		}
		if start >= 0 {
			if len(m[1]) <= level {
				return strings.TrimRight(strings.Join(lines[start:i], "\n"), "\n"), true
			}
			continue
		}
		if s == slug {
			start, level = i, len(m[1])
		}
	}
	if start < 0 {
		return "", false
	}
	return strings.TrimRight(strings.Join(lines[start:], "\n"), "\n"), true
}
