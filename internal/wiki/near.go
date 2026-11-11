package wiki

import (
	"sort"
	"strings"
)

// Relation says how a path a page mentions relates to the file being asked about.
// Lower is closer.
const (
	RelExact   = iota // the page names exactly this path
	RelSuffix         // the page names it relative to a sub-project (legacy wikis): `components/X.tsx`
	RelInside         // the page names a folder that contains the file (or, for a folder query, a file inside it)
	RelSibling        // the page names a file in the same folder
	RelNone    = -1
)

var relNames = [...]string{"exact", "suffix", "folder", "sibling"}

// RelName is the label printed next to a hit.
func RelName(r int) string { return relNames[r] }

// Relate compares a path token taken from a page with the query path (both repo-root relative).
func Relate(token, query string) int {
	token, query = strings.TrimSuffix(clean(token), "/"), strings.TrimSuffix(clean(query), "/")
	if token == "" || query == "" {
		return RelNone
	}
	switch {
	case token == query:
		return RelExact
	case strings.Contains(token, "/") && strings.HasSuffix(query, "/"+token):
		return RelSuffix
	case strings.HasPrefix(query, token+"/") || strings.HasPrefix(token, query+"/"):
		return RelInside
	}
	if i := strings.LastIndex(token, "/"); i > 0 && pathLike.MatchString(token) {
		if j := strings.LastIndex(query, "/"); j > 0 && token[:i] == query[:j] {
			return RelSibling
		}
	}
	return RelNone
}

// Paths lists every path-looking token of the page: refs plus backticked paths, without duplicates.
func (p *Page) Paths() []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if s = clean(s); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, r := range p.Refs {
		add(r)
	}
	for _, u := range p.Units {
		for _, s := range u.Paths {
			add(s)
		}
	}
	return out
}

// NearHit is a section or row that talks about the queried path.
type NearHit struct {
	Layer, Page, Slug, Kind, Text string
	Rel                           int
}

// Near finds the units whose paths relate to query, closest relation first. A page's refs apply to
// all its units, so a page that lists the file in `refs:` yields its sections.
func Near(pages []*Page, query string, n int) []NearHit {
	var hits []NearHit
	for _, p := range pages {
		for _, u := range p.Units {
			best := RelNone
			for _, t := range u.Paths {
				if r := Relate(t, query); r != RelNone && (best == RelNone || r < best) {
					best = r
				}
			}
			if best == RelNone {
				continue
			}
			hits = append(hits, NearHit{Layer: p.Layer, Page: p.Rel, Slug: u.Slug, Kind: u.Kind, Rel: best,
				Text: excerpt(flat{page: p, unit: u})})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Rel < hits[j].Rel })
	// a page whose refs match every one of its sections would flood the list: keep the first two per page
	perPage := map[string]int{}
	out := hits[:0]
	for _, h := range hits {
		if perPage[h.Layer+h.Page]++; perPage[h.Layer+h.Page] <= 2 {
			out = append(out, h)
		}
	}
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// Ref is the `page#section` form `engram read` accepts.
func (h NearHit) Ref() string {
	if h.Slug == "" {
		return h.Page
	}
	return h.Page + "#" + h.Slug
}
