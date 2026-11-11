// Package wiki parses a layer's Markdown pages into searchable units and answers search/grep/read.
package wiki

import (
	"regexp"
	"strings"
)

// Unit is the smallest thing search returns: a section, or one row of a table.
type Unit struct {
	Page    string // path relative to the layer, forward slashes
	Slug    string // GitHub-style anchor of the heading the unit sits under ("" before the first heading)
	Heading string
	Kind    string // "section" | "row"
	Row     string // rows: "Column: value | Column: value"; sections: ""
	Prose   string // sections: the text under the heading (tables excluded); rows: ""
	Ident   string // page path, tags, refs and backticked paths: what the unit is *about*
	Paths   []string
}

// Page is one parsed Markdown file.
type Page struct {
	Layer    string // the Layer.Label it came from
	Kind     string // layer kind: shared | private
	Rel      string
	Title    string
	Type     string // lowercased: triage, playbook, flow, topic, decision, index, ...
	Tags     []string
	Refs     []string
	Verified string // commit stamped by `engram verify`
	Lines    []string
	Units    []Unit
}

var (
	headingRe  = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	backtickRe = regexp.MustCompile("`([^`\\s]+)`")
	pathLike   = regexp.MustCompile(`[/\\]|\.\w{1,5}(#|$)`)
	slugDrop   = regexp.MustCompile(`[^\p{L}\p{N}\s_-]`)
	wordRe     = regexp.MustCompile(`[\p{L}\p{N}_]+`)
)

// Slug follows GitHub's heading anchors: lowercase, drop punctuation, spaces to hyphens.
func Slug(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	h = slugDrop.ReplaceAllString(h, "")
	return strings.ReplaceAll(strings.Join(strings.Fields(h), " "), " ", "-")
}

// Parse turns file contents into a Page.
func Parse(layerLabel, layerKind, rel string, data []byte) *Page {
	p := &Page{Layer: layerLabel, Kind: layerKind, Rel: rel}
	p.Lines = strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	body := p.frontmatter()
	if p.Title == "" {
		p.Title = strings.TrimSuffix(baseName(rel), ".md")
	}
	p.Type = normType(p.Type, rel)
	p.units(body)
	return p
}

// frontmatter reads the tiny YAML subset we use and returns the index of the first body line.
func (p *Page) frontmatter() int {
	if len(p.Lines) == 0 || strings.TrimSpace(p.Lines[0]) != "---" {
		return 0
	}
	end := -1
	for i := 1; i < len(p.Lines); i++ {
		if strings.TrimSpace(p.Lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return 0
	}
	var listKey string
	for _, l := range p.Lines[1:end] {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "- ") && listKey != "" {
			p.addList(listKey, unquote(strings.TrimPrefix(t, "- ")))
			continue
		}
		k, v, ok := strings.Cut(l, ":")
		if !ok || strings.HasPrefix(l, " ") {
			continue
		}
		k, v, listKey = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v), ""
		switch k {
		case "title":
			p.Title = unquote(v)
		case "type":
			p.Type = unquote(v)
		case "verified":
			p.Verified = unquote(v)
		case "tags", "refs":
			if v == "" {
				listKey = k
				continue
			}
			for _, it := range strings.Split(strings.Trim(v, "[]"), ",") {
				p.addList(k, unquote(strings.TrimSpace(it)))
			}
		}
	}
	return end + 1
}

func (p *Page) addList(k, v string) {
	if v == "" {
		return
	}
	if k == "tags" {
		p.Tags = append(p.Tags, v)
	} else {
		p.Refs = append(p.Refs, v)
	}
}

func unquote(s string) string { return strings.Trim(strings.TrimSpace(s), `"'`) }

func baseName(rel string) string {
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		return rel[i+1:]
	}
	return rel
}

// normType lowercases the frontmatter type and falls back on the file name, so pages written for
// the older agent-wiki ("Triage", "Domain Guide", no frontmatter at all) still filter sensibly.
func normType(t, rel string) string {
	t = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(t)), " ", "-")
	switch t {
	case "domain-guide", "layer-guide", "overview", "navigation":
		t = "topic"
	}
	if t != "" {
		return t
	}
	switch b := strings.TrimSuffix(baseName(rel), ".md"); {
	case b == "index":
		return "index"
	case b == "bug-triage" || b == "triage":
		return "triage"
	case b == "agent-playbook" || b == "playbook":
		return "playbook"
	case strings.HasPrefix(rel, "flows/"):
		return "flow"
	}
	return "topic"
}

// units splits the body into sections and table rows.
func (p *Page) units(from int) {
	ident := strings.Join(append(append([]string{p.Rel}, p.Tags...), p.Refs...), " ")
	for _, r := range p.Refs {
		ident += " " + r
	}
	seen := map[string]int{}
	heading, slug := "", ""
	var prose []string
	var tableHead []string
	inFence, inInventory := false, false

	flush := func() {
		text := strings.TrimSpace(strings.Join(prose, "\n"))
		if text != "" || heading != "" {
			p.Units = append(p.Units, Unit{
				Page: p.Rel, Slug: slug, Heading: heading, Kind: "section", Prose: text,
				Ident: ident + " " + backticked(text), Paths: pathsIn(text, p.Refs),
			})
		}
		prose = prose[:0]
	}
	for _, line := range p.Lines[from:] {
		// the block `engram index` generates repeats titles and paths: keep it out of search
		if strings.Contains(line, "<!-- engram:inventory -->") {
			inInventory = true
		}
		if inInventory {
			if strings.Contains(line, "<!-- /engram:inventory -->") {
				inInventory = false
			}
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
		}
		if !inFence {
			if m := headingRe.FindStringSubmatch(line); m != nil {
				flush()
				heading = m[2]
				slug = Slug(heading)
				if n := seen[slug]; n > 0 {
					seen[slug]++
					slug = slug + "-" + itoa(n)
				} else {
					seen[slug] = 1
				}
				tableHead = nil
				continue
			}
			if cells, ok := tableCells(line); ok {
				switch {
				case tableHead == nil:
					tableHead = cells
				case isSeparator(cells):
				default:
					row := rowText(tableHead, cells)
					p.Units = append(p.Units, Unit{
						Page: p.Rel, Slug: slug, Heading: heading, Kind: "row", Row: row,
						Ident: ident + " " + backticked(row), Paths: pathsIn(row, p.Refs),
					})
				}
				continue
			}
			tableHead = nil
		}
		prose = append(prose, line)
	}
	flush()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func tableCells(line string) ([]string, bool) {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "|") || !strings.HasSuffix(t, "|") || len(t) < 2 {
		return nil, false
	}
	parts := strings.Split(t[1:len(t)-1], "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts, true
}

func isSeparator(cells []string) bool {
	for _, c := range cells {
		if strings.Trim(c, ":- ") != "" {
			return false
		}
	}
	return true
}

func rowText(head, cells []string) string {
	var parts []string
	for i, c := range cells {
		if c == "" {
			continue
		}
		if i < len(head) && head[i] != "" {
			parts = append(parts, head[i]+": "+c)
		} else {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, " | ")
}

// backticked returns the backticked tokens of s, which is how pages name files.
func backticked(s string) string {
	var out []string
	for _, m := range backtickRe.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return strings.Join(out, " ")
}

// pathsIn lists the path-looking backticked tokens plus the page's refs (for `--near` boosts).
func pathsIn(s string, refs []string) []string {
	var out []string
	for _, m := range backtickRe.FindAllStringSubmatch(s, -1) {
		if pathLike.MatchString(m[1]) {
			out = append(out, clean(m[1]))
		}
	}
	for _, r := range refs {
		out = append(out, clean(r))
	}
	return out
}

func clean(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if i := strings.Index(p, "#"); i >= 0 {
		p = p[:i]
	}
	return strings.TrimPrefix(p, "./")
}

// Words lowercases and splits on anything that is not a letter, digit or underscore.
func Words(s string) []string {
	return wordRe.FindAllString(strings.ToLower(s), -1)
}

func norm(s string) string { return strings.Join(Words(s), " ") }
