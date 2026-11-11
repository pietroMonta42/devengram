package wiki

import (
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/pietro/devengram/internal/store"

	_ "modernc.org/sqlite" // pure Go, FTS5 included: no C toolchain, one static binary
)

// Filter narrows what is loaded and searched.
type Filter struct {
	Area  string // path prefix inside a layer, e.g. "backend/orchestrator-worker"
	Type  string // frontmatter type, lowercased
	Layer string // "shared" | "private" | "" for both
	All   bool   // include log.md and inbox.md (excluded by default: they outrank real pages)
}

// Load reads every Markdown page of the layers that passes the filter, in parallel.
func Load(layers []store.Layer, f Filter) ([]*Page, error) {
	type job struct {
		l   store.Layer
		rel string
	}
	var jobs []job
	for _, l := range layers {
		if f.Layer != "" && f.Layer != l.Kind {
			continue
		}
		_ = filepath.WalkDir(l.Dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if p != l.Dir && strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(d.Name(), ".md") {
				return nil
			}
			rel, _ := filepath.Rel(l.Dir, p)
			rel = filepath.ToSlash(rel)
			if !f.All && (rel == "log.md" || rel == "inbox.md") {
				return nil
			}
			if f.Area != "" && !strings.HasPrefix(rel, strings.TrimSuffix(f.Area, "/")+"/") {
				return nil
			}
			jobs = append(jobs, job{l, rel})
			return nil
		})
	}
	pages := make([]*Page, len(jobs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, j job) {
			defer wg.Done()
			defer func() { <-sem }()
			if data, err := os.ReadFile(filepath.Join(j.l.Dir, filepath.FromSlash(j.rel))); err == nil {
				pages[i] = Parse(j.l.Label, j.l.Kind, j.rel, data)
			}
		}(i, j)
	}
	wg.Wait()
	out := pages[:0]
	for _, p := range pages {
		if p != nil && (f.Type == "" || p.Type == f.Type) {
			out = append(out, p)
		}
	}
	return out, nil
}

// Hit is one ranked result.
type Hit struct {
	Layer string
	Page  string
	Slug  string
	Kind  string
	Score float64
	Text  string
}

// Ref is the `page#section` form `engram read` accepts.
func (h Hit) Ref() string {
	if h.Slug == "" {
		return h.Page
	}
	return h.Page + "#" + h.Slug
}

type flat struct {
	page *Page
	unit Unit
}

// Search ranks sections and table rows with an in-memory FTS5 index (BM25, porter stemming).
//
// Columns and weights: title 8 · heading 6 · row 6 · identifiers 3 · prose 1. `near` paths (the files
// being edited) sort matching units first, then units that match more of the query terms, then BM25.
func Search(pages []*Page, query string, n int, near []string) ([]Hit, error) {
	terms := uniq(Words(query))
	if len(terms) == 0 {
		return nil, fmt.Errorf("empty query")
	}
	var units []flat
	for _, p := range pages {
		for _, u := range p.Units {
			units = append(units, flat{p, u})
		}
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`CREATE VIRTUAL TABLE u USING fts5(title, heading, row, prose, ident, tokenize='porter unicode61')`); err != nil {
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	ins, err := tx.Prepare(`INSERT INTO u(rowid,title,heading,row,prose,ident) VALUES (?,?,?,?,?,?)`)
	if err != nil {
		return nil, err
	}
	for i, f := range units {
		if _, err = ins.Exec(i+1, norm(f.page.Title), norm(f.unit.Heading), norm(f.unit.Row), norm(f.unit.Prose), norm(f.unit.Ident)); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}

	quoted := make([]string, len(terms))
	for i, t := range terms {
		quoted[i] = `"` + t + `"`
	}
	rows, err := db.Query(`SELECT rowid, bm25(u, 8, 6, 6, 1, 3) FROM u WHERE u MATCH ?`, strings.Join(quoted, " OR "))
	if err != nil {
		return nil, err
	}
	type cand struct {
		id       int
		score    float64
		coverage int
		near     int
	}
	var cands []cand
	for rows.Next() {
		var c cand
		if err = rows.Scan(&c.id, &c.score); err != nil {
			rows.Close()
			return nil, err
		}
		cands = append(cands, c)
	}
	rows.Close()

	cover := map[int]int{}
	stmt, err := db.Prepare(`SELECT rowid FROM u WHERE u MATCH ?`)
	if err != nil {
		return nil, err
	}
	for _, t := range terms {
		r, err := stmt.Query(`"` + t + `"`)
		if err != nil {
			return nil, err
		}
		for r.Next() {
			var id int
			_ = r.Scan(&id)
			cover[id]++
		}
		r.Close()
	}
	for i := range cands {
		cands[i].coverage = cover[cands[i].id]
		cands[i].near = nearCount(units[cands[i].id-1].unit.Paths, near)
	}
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if a.near != b.near {
			return a.near > b.near
		}
		if a.coverage != b.coverage {
			return a.coverage > b.coverage
		}
		if a.score != b.score {
			return a.score < b.score // bm25() is lower = better
		}
		return a.id < b.id
	})
	cands = dropWeak(cands, func(c cand) (int, int) { return c.near, c.coverage })
	if n > 0 && len(cands) > n {
		cands = cands[:n]
	}
	hits := make([]Hit, len(cands))
	for i, c := range cands {
		f := units[c.id-1]
		hits[i] = Hit{Layer: f.page.Layer, Page: f.page.Rel, Slug: f.unit.Slug, Kind: f.unit.Kind, Score: c.score, Text: excerpt(f)}
	}
	return hits, nil
}

// dropWeak removes hits that match far fewer query terms than the best one, so a good answer is not
// followed by filler that only shares one common word ("generated"). A hit about a file being edited
// (near > 0) always stays. The bar: best coverage minus half of it, rounded down (2 of 2, 2 of 3, 3 of 4).
func dropWeak[T any](cands []T, key func(T) (near, coverage int)) []T {
	top := 0
	for _, c := range cands {
		if _, cov := key(c); cov > top {
			top = cov
		}
	}
	bar := top - (top-1)/2
	out := cands[:0]
	for _, c := range cands {
		if near, cov := key(c); near > 0 || cov >= bar {
			out = append(out, c)
		}
	}
	return out
}

func nearCount(paths, near []string) int {
	n := 0
	for _, want := range near {
		want = clean(want)
		for _, have := range paths {
			if have == want || strings.HasSuffix(have, "/"+want) || strings.HasSuffix(want, "/"+have) {
				n++
				break
			}
		}
	}
	return n
}

func excerpt(f flat) string {
	var s string
	if f.unit.Kind == "row" {
		s = f.unit.Row
	} else {
		s = strings.Join(strings.Fields(f.unit.Prose), " ")
		if s == "" {
			s = f.unit.Heading
		}
	}
	if r := []rune(s); len(r) > 220 {
		s = string(r[:220]) + "…"
	}
	return s
}

func uniq(ss []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range ss {
		if !seen[s] && len([]rune(s)) > 1 {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// GrepHit is one matching line.
type GrepHit struct {
	Layer, Page string
	Line        int
	Text        string
}

// Grep matches a regular expression against every line of the loaded pages.
func Grep(pages []*Page, pattern string, ignoreCase bool, n int) ([]GrepHit, error) {
	if ignoreCase {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	sorted := append([]*Page(nil), pages...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Kind != sorted[j].Kind {
			return sorted[i].Kind == "shared"
		}
		return sorted[i].Rel < sorted[j].Rel
	})
	var out []GrepHit
	for _, p := range sorted {
		for i, l := range p.Lines {
			if re.MatchString(l) {
				out = append(out, GrepHit{p.Layer, p.Rel, i + 1, strings.TrimSpace(l)})
				if n > 0 && len(out) >= n {
					return out, nil
				}
			}
		}
	}
	return out, nil
}
