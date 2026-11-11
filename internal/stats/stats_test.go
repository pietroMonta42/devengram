package stats

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecordLoadSummarize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "x.log") // the folder is created on demand
	Record(path, "search", 3, "docs generation")
	Record(path, "read", 1, "a.md#rules")
	Record(path, "search", 0, "weird\tquery\nwith tabs")
	Record(path, "search", 2, "second")
	Record(path, "search", 1, "third, not followed")
	Record(path, "read", 1, "a.md#rules")
	Record(path, "read", 4, "(start)")
	Record(path, "near", 0, "x/y.go")
	Record(path, "grep", 2, "foo")
	ev, err := Load(path, time.Time{})
	if err != nil || len(ev) != 9 {
		t.Fatalf("Load: %d events, %v", len(ev), err)
	}
	r := Summarize(ev)
	if r.Searches != 4 || r.ZeroHit != 1 || r.FollowedBy != 2 || r.Reads != 2 || r.StartReads != 1 || r.Nears != 1 || r.NearEmpty != 1 || r.Greps != 1 {
		t.Errorf("report: %+v", r)
	}
	if len(r.TopPages) != 1 || r.TopPages[0] != (Count{"a.md#rules", 2}) {
		t.Errorf("top pages: %+v", r.TopPages)
	}
	if len(r.ZeroQueries) != 1 || r.ZeroQueries[0] != "weird query with tabs" {
		t.Errorf("zero queries: %q", r.ZeroQueries)
	}
	out := strings.Join(r.Lines(), "\n")
	for _, want := range []string{"search      4", "no result: 1 (25%)", "most read:", "searches with no result"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if got, _ := Load(path, time.Now().Add(time.Hour)); len(got) != 0 {
		t.Error("--since should drop old events")
	}
}

func TestRecordIsSilentAndOffSwitchWorks(t *testing.T) {
	Record("", "search", 1, "x") // no path: no-op
	Record(filepath.Join(t.TempDir(), "f", "g"), "x", 1, "")
	t.Setenv("ENGRAM_NO_STATS", "1")
	t.Setenv("ENGRAM_HOME", t.TempDir())
	if Path(nil) != "" {
		t.Error("ENGRAM_NO_STATS should disable recording")
	}
	t.Setenv("ENGRAM_NO_STATS", "")
	if p := Path(nil); !strings.HasSuffix(filepath.ToSlash(p), "/.stats.log") {
		t.Errorf("path = %q", p)
	}
	if _, err := os.Stat(os.Getenv("ENGRAM_HOME")); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkRecord(b *testing.B) {
	path := filepath.Join(b.TempDir(), "x.log")
	for i := 0; i < b.N; i++ {
		Record(path, "search", 3, "docs generation")
	}
}
