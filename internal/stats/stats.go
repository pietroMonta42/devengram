// Package stats keeps local usage counters (DESIGN.md §7, §11): is the memory used, and does it answer?
//
// One line is appended per command, in a tab-separated file that is only ever written with a single
// O_APPEND write (no read, no lock, no parse), so recording costs well under a millisecond. Nothing
// leaves the machine. ENGRAM_NO_STATS=1 turns it off.
//
//	<unix seconds> \t <command> \t <count> \t <detail>
package stats

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pietro/devengram/internal/repo"
)

// Path is where a repo's counters live. It sits beside, not inside, the private layer, so recording
// never creates ~/.engram/<id> (which would shadow a legacy wiki). "" means: do not record.
func Path(info *repo.Info) string {
	if os.Getenv("ENGRAM_NO_STATS") != "" {
		return ""
	}
	if h := os.Getenv("ENGRAM_HOME"); h != "" {
		return filepath.Join(h, ".stats.log")
	}
	if info == nil {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".engram", ".stats", info.ID+".log")
}

var clean = strings.NewReplacer("\t", " ", "\n", " ", "\r", " ")

// Record appends one event. Errors are ignored on purpose: counters must never break a command.
func Record(path, cmd string, count int, detail string) {
	if path == "" {
		return
	}
	if r := []rune(detail); len(r) > 100 {
		detail = string(r[:100])
	}
	line := fmt.Sprintf("%d\t%s\t%d\t%s\n", time.Now().Unix(), cmd, count, clean.Replace(detail))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		if os.IsNotExist(err) && os.MkdirAll(filepath.Dir(path), 0o755) == nil {
			f, err = os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
		}
		if err != nil {
			return
		}
	}
	f.WriteString(line)
	f.Close()
}

// Event is one parsed line.
type Event struct {
	At     time.Time
	Cmd    string
	Count  int
	Detail string
}

// Load reads the events since the given time (zero = all), oldest first.
func Load(path string, since time.Time) ([]Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		p := strings.SplitN(sc.Text(), "\t", 4)
		if len(p) < 3 {
			continue
		}
		ts, err1 := strconv.ParseInt(p[0], 10, 64)
		n, err2 := strconv.Atoi(p[2])
		if err1 != nil || err2 != nil {
			continue
		}
		e := Event{At: time.Unix(ts, 0), Cmd: p[1], Count: n}
		if len(p) == 4 {
			e.Detail = p[3]
		}
		if !e.At.Before(since) {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

// Report is what `engram stats` prints.
type Report struct {
	First, Last                   time.Time
	Searches, ZeroHit, FollowedBy int // searches, searches with no hit, searches followed by a read within FollowWindow
	Reads, StartReads             int
	Nears, NearEmpty              int
	Greps, GrepEmpty              int
	TopPages                      []Count
	ZeroQueries                   []string // most recent first
}

// Count is a name with a number.
type Count struct {
	Name string
	N    int
}

// FollowWindow is how soon after a search a read counts as acting on it.
const FollowWindow = 5 * time.Minute

// Summarize turns events into a report.
func Summarize(ev []Event) Report {
	var r Report
	pages := map[string]int{}
	for i, e := range ev {
		if r.First.IsZero() {
			r.First = e.At
		}
		r.Last = e.At
		switch e.Cmd {
		case "search":
			r.Searches++
			if e.Count == 0 {
				r.ZeroHit++
				r.ZeroQueries = append([]string{e.Detail}, r.ZeroQueries...)
				continue
			}
			for _, n := range ev[i+1:] {
				if n.At.Sub(e.At) > FollowWindow || n.Cmd == "search" {
					break
				}
				if n.Cmd == "read" {
					r.FollowedBy++
					break
				}
			}
		case "read":
			if e.Detail == "(start)" {
				r.StartReads++
			} else {
				r.Reads++
				pages[e.Detail]++
			}
		case "near":
			r.Nears++
			if e.Count == 0 {
				r.NearEmpty++
			}
		case "grep":
			r.Greps++
			if e.Count == 0 {
				r.GrepEmpty++
			}
		}
	}
	for p, n := range pages {
		r.TopPages = append(r.TopPages, Count{p, n})
	}
	sort.Slice(r.TopPages, func(i, j int) bool {
		if r.TopPages[i].N != r.TopPages[j].N {
			return r.TopPages[i].N > r.TopPages[j].N
		}
		return r.TopPages[i].Name < r.TopPages[j].Name
	})
	return r
}

func pct(n, of int) string {
	if of == 0 {
		return "-"
	}
	return fmt.Sprintf("%d%%", (n*100+of/2)/of)
}

// Lines renders the report.
func (r Report) Lines() []string {
	if r.Searches+r.Reads+r.StartReads+r.Nears+r.Greps == 0 {
		return []string{"no usage recorded yet"}
	}
	days := int(r.Last.Sub(r.First).Hours()/24) + 1
	out := []string{
		fmt.Sprintf("engram usage, %s to %s (%d day(s))", r.First.Format("2006-01-02"), r.Last.Format("2006-01-02"), days),
		fmt.Sprintf("  search   %4d   no result: %d (%s)   followed by a read within %d min: %d (%s of the %d that found something)",
			r.Searches, r.ZeroHit, pct(r.ZeroHit, r.Searches), int(FollowWindow.Minutes()), r.FollowedBy, pct(r.FollowedBy, r.Searches-r.ZeroHit), r.Searches-r.ZeroHit),
		fmt.Sprintf("  read     %4d   pages/sections   (+%d start reads)", r.Reads, r.StartReads),
		fmt.Sprintf("  near     %4d   nothing known: %d", r.Nears, r.NearEmpty),
		fmt.Sprintf("  grep     %4d   no match: %d", r.Greps, r.GrepEmpty),
	}
	if len(r.TopPages) > 0 {
		out = append(out, "most read:")
		for i, p := range r.TopPages {
			if i == 8 {
				break
			}
			out = append(out, fmt.Sprintf("  %4d  %s", p.N, p.Name))
		}
	}
	if len(r.ZeroQueries) > 0 {
		out = append(out, "searches with no result (newest first; these are the misses to write pages for):")
		for i, q := range r.ZeroQueries {
			if i == 8 {
				break
			}
			out = append(out, "  "+q)
		}
	}
	return out
}
