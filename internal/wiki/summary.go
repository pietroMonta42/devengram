package wiki

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// Summary is what the session-start hook prints. It is built only from file names and counts —
// never from page prose — so a page planted by a pull request cannot inject instructions into every
// teammate's session (DESIGN.md §9).
type Summary struct {
	Pages       int
	Flows       int
	TriageRows  int
	PlaybookRow int
	Areas       []string // folders that hold their own index.md + triage/playbook (sub-wikis)
}

// Summarize counts what the loaded pages hold.
func Summarize(pages []*Page) Summary {
	var s Summary
	areas := map[string]bool{}
	hasIndex := map[string]bool{}
	hasTriage := map[string]bool{}
	for _, p := range pages {
		s.Pages++
		dir := ""
		if i := strings.LastIndex(p.Rel, "/"); i >= 0 {
			dir = p.Rel[:i]
		}
		if strings.HasPrefix(p.Rel, "flows/") && baseName(p.Rel) != "index.md" {
			s.Flows++
		}
		base := baseName(p.Rel)
		if base == "index.md" && dir != "" {
			hasIndex[dir] = true
		}
		if p.Type == "triage" || p.Type == "playbook" {
			if dir != "" {
				hasTriage[dir] = true
			}
			for _, u := range p.Units {
				if u.Kind != "row" {
					continue
				}
				if p.Type == "triage" {
					s.TriageRows++
				} else {
					s.PlaybookRow++
				}
			}
		}
	}
	for d := range hasIndex {
		if hasTriage[d] {
			areas[d] = true
		}
	}
	for a := range areas {
		s.Areas = append(s.Areas, safe(a))
	}
	sort.Strings(s.Areas)
	return s
}

// safe keeps a folder name to plain path characters.
func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_./", r) {
			return r
		}
		return -1
	}, s)
}

// Lines renders the summary within maxLines, wrapping the area list at ~100 columns.
func (s Summary) Lines(maxAreaLines int) []string {
	out := []string{fmt.Sprintf("%d pages · %d triage rows · %d playbook rules · %d flows", s.Pages, s.TriageRows, s.PlaybookRow, s.Flows)}
	if len(s.Areas) == 0 {
		return out
	}
	line, lines := "areas:", 0
	for i, a := range s.Areas {
		if len(line)+len(a)+2 > 100 {
			out = append(out, line)
			line, lines = "      ", lines+1
			if lines >= maxAreaLines {
				out = append(out, fmt.Sprintf("      … +%d more (engram search --area <dir>)", len(s.Areas)-i))
				return out
			}
		}
		sep := " "
		if strings.HasSuffix(line, ":") || strings.TrimSpace(line) == "" {
			sep = " "
		} else {
			sep = ", "
		}
		line += sep + a
	}
	return append(out, line)
}
