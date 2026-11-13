package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hookRepo is a sandbox repo whose `svc/` area has one playbook rule.
func hookRepo(t *testing.T) string {
	t.Helper()
	repo, _ := sandbox(t)
	os.MkdirAll(filepath.Join(repo, ".engram", "svc"), 0o755)
	os.WriteFile(filepath.Join(repo, ".engram", "index.md"), []byte("# Hub\n\n| Repo folder | Wiki |\n|---|---|\n| `svc/` | [svc](./svc/index.md) |\n"), 0o644)
	os.WriteFile(filepath.Join(repo, ".engram", "svc", "playbook.md"), []byte("---\ntype: playbook\ntitle: P\n---\n\n| Rule | Why |\n|---|---|\n| Name booleans isX | bot |\n"), 0o644)
	return repo
}

func preEdit(t *testing.T, repo, session, agent string) string {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"session_id": session, "agent_id": agent, "cwd": repo,
		"tool_input": map[string]string{"file_path": filepath.Join(repo, "svc", "api", "main.go")}})
	out, err := capture(t, func() error { return cmdPreEdit(strings.NewReader(string(b))) })
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// stdinWith returns a pipe-backed *os.File holding s, like the input a hook gets.
func stdinWith(t *testing.T, s string) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.WriteString(s)
	w.Close()
	t.Cleanup(func() { r.Close() })
	return r
}

func TestPreEditIsShownAgainAfterCompactAndForSubagents(t *testing.T) {
	repo := hookRepo(t)
	sid := "eng-compact-" + filepath.Base(filepath.Dir(repo))
	t.Cleanup(func() { forgetOnCompact(stdinWith(t, `{"session_id":"`+sid+`","source":"clear"}`)) })

	if !strings.Contains(preEdit(t, repo, sid, ""), "Name booleans isX") {
		t.Fatal("first edit should show the rule")
	}
	if preEdit(t, repo, sid, "") != "" {
		t.Error("repeat should be silent")
	}
	if !strings.Contains(preEdit(t, repo, sid, "sub-1"), "Name booleans isX") {
		t.Error("a subagent has its own context and should get the rule")
	}
	forgetOnCompact(stdinWith(t, `{"session_id":"`+sid+`","source":"resume"}`))
	if preEdit(t, repo, sid, "") != "" {
		t.Error("resume keeps the transcript: still silent")
	}
	forgetOnCompact(stdinWith(t, `{"session_id":"`+sid+`","source":"compact"}`))
	if !strings.Contains(preEdit(t, repo, sid, ""), "Name booleans isX") {
		t.Error("after a compaction the rule should be shown again")
	}
}

func TestPreEditCanBeSwitchedOff(t *testing.T) {
	repo := hookRepo(t)
	sid := "eng-off-" + filepath.Base(filepath.Dir(repo))
	t.Cleanup(func() { forgetOnCompact(stdinWith(t, `{"session_id":"`+sid+`","source":"clear"}`)) })
	t.Setenv("ENGRAM_PRE_EDIT", "0")
	if out := preEdit(t, repo, sid, ""); out != "" {
		t.Errorf("ENGRAM_PRE_EDIT=0 should silence the hook: %q", out)
	}
	t.Setenv("ENGRAM_PRE_EDIT", "")
	if !strings.Contains(preEdit(t, repo, sid, ""), "Name booleans isX") {
		t.Error("switched back on: nothing was recorded while off, so the rule shows now")
	}
}
