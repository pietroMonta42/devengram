package hook

import (
	"os"
	"strings"
	"testing"
)

func TestFileOutsideEveryMappedAreaIsSilent(t *testing.T) {
	ls := layerWith(t, map[string]string{
		"index.md":                   rootIndex,
		"playbook.md":                "---\ntype: playbook\ntitle: Root\n---\n\n| Rule | Why |\n|---|---|\n| Root rule | x |\n",
		"frontend/agent-playbook.md": fePlaybook,
	})
	if out := PreEdit(ls, "docs/FRD.md", memSeen{}); out != "" {
		t.Errorf("unmapped file in a repo with an area table should be silent:\n%s", out)
	}
	if !HasAreaTable(rootIndex) || HasAreaTable("# Hub\n\n| Need | Page |\n|---|---|\n| Rules | [p](./playbook.md) |\n") {
		t.Error("HasAreaTable")
	}
}

func TestForgetResetsEveryAgentOfTheSession(t *testing.T) {
	main := NewFileSeen("sess-forget-1")
	sub := NewFileSeen("sess-forget-1", "agent-7")
	other := NewFileSeen("sess-forget-2")
	defer os.Remove(other.path)
	main.Add("area:x")
	sub.Add("area:y")
	other.Add("area:z")
	if sub.path == main.path || !strings.Contains(sub.path, "agent-7") {
		t.Fatalf("a subagent must have its own file: %s vs %s", sub.path, main.path)
	}
	if NewFileSeen("sess-forget-1", "agent-7").Has("area:x") {
		t.Error("the subagent must not inherit what the main agent was shown")
	}
	Forget("sess-forget-1")
	if NewFileSeen("sess-forget-1").Has("area:x") || NewFileSeen("sess-forget-1", "agent-7").Has("area:y") {
		t.Error("Forget should clear the main agent and its subagents")
	}
	if !NewFileSeen("sess-forget-2").Has("area:z") {
		t.Error("Forget must not touch other sessions")
	}
	Forget("") // no-op
}
