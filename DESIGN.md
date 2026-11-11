# devengram — design (v2, after review)

The project is **devengram**; the command and the store directory are `engram` (`engram search`, `.engram/`).

> A developer's memory for a repo, kept as small Markdown pages next to (or outside) the code.
> It tells an agent **where to look**, **what the rules are**, **how things flow**, and **what the user prefers** —
> in a few lines, fast, without crawling the repo. Not generated documentation.

Successor of the personal `agent-wiki` skill (init/read/update-wiki). Keeps what worked, fixes what did not.
Changes made in the v2 review are marked **(v2)**.

## 1. What it keeps from agent-wiki

- **A pointer, not documentation**: tables over prose, small pages named for the exact thing.
- **Sub-wikis** for big repos (one folder per deployable: `index` + `playbook` + `triage`), flat for small ones.
- **Triage** (symptom → file), **playbook** (standing rules), **flows** (multi-step chains).
- **Growth triggers**: end each task asking "what would have saved me a search?"
- Frontmatter on concept pages; index/pages are reserved files.
- Cheap to read: 1–3 pages per task; session-start output within budget (§7b).

## 2. What is new

| Need | Design |
|------|--------|
| Memory of a developer | Page types beyond triage/rules: `flow`, `topic` (short "what matters about X"), `decision`. Best practices and gotchas are *sections* of playbook/topic pages, not types **(v2)** |
| Search beyond navigation | `engram search` (SQLite FTS5, BM25, porter) + `engram grep` (regex over pages) |
| Direct references to code | `refs:` in frontmatter **plus** backticked paths in the text, found automatically **(v2)**; `engram near <file>`; `engram check` verifies them |
| Not pushed *or* shared | Storage is a setting: default **in-repo**, per-user override **external**; up to two layers (shared + private) **(v2)** |
| Fast reads | One static Go binary instead of Python/Node (§6) |
| Staleness | `verified: <commit>` stamped by `engram verify`; `engram stale` lists pages whose refs changed since |
| Cheap writes | `engram note "…"` drops a line in a private `inbox.md`; folded into real pages later |
| Preferences | Per-repo preferences are playbook rows; cross-repo ones stay in `CLAUDE.md`/memory |

## 3. Layers: shared and private **(v2)**

v1 draft collapsed everything into one store. The review found the case that breaks it: *a repo where the team committed `.engram/` and you also want notes that are never pushed.* With one store you either write into the team's pages or you cannot read the team's pages. So a repo has **up to two layers**, searched together and labelled in results:

| Layer | Where | Pushed | Created when |
|-------|-------|--------|--------------|
| **shared** | `<repo>/.engram/` | yes (it is the repo's memory) | `storage = "in-repo"` (default) |
| **private** | `~/.engram/<id>/` (or `.engram/` excluded via `.git/info/exclude` in `local` mode) | never | `storage = "external"` / `"local"`, or on first private write |

- A user with `storage = "external"` and no `.engram/` in the repo has **one** layer (private) — today's situation. Nothing extra to manage.
- A repo with a committed `.engram/` plus your private layer has two. `engram new` and `engram note` write to the **private** layer unless `--shared`; reads merge both.
- A global `user` layer is still out of scope: cross-repo preferences live in `~/.claude/CLAUDE.md` and Claude's memory.

## 4. Storage modes and resolution

Global default in `~/.config/engram/config.toml`:

```toml
storage = "in-repo"      # in-repo | local | external   (used by `init` and by first writes)
```

Resolution of the layers, per call, no config needed to *read*:
1. `ENGRAM_HOME` env overrides everything (tests, CI).
2. shared = `<repo root>/.engram/` if it exists.
3. private = `~/.engram/<id>/` if it exists (or the excluded `.engram/` for `local`).
4. Legacy: `~/ai-repos/<repo>/wiki/` is read as a private layer until `engram import` moves it **(v2)**.

`<id>` = repo folder name + 6 hex of the remote URL (or of the first commit when there is no remote), e.g. `momentum-3fa9c1` **(v2)**. The folder name alone collides across forks and generic names (`app`, `api`). Linked worktrees resolve to the main checkout's id, so they share the private layer.

Caveat of `local` mode: the files live in the checkout, not in git, so a **new worktree does not have them**. Use `external` if worktrees matter (they do for momentum) **(v2)**.

Git is optional: without a `.git`, the root is the nearest folder with `.engram/`, else with a project manifest (never home), and `verify`/`stale` fall back to file modification times. Repo root is found by walking up to `.git` in Go — a `.git` *file* is followed to the common dir for worktrees. No `git` subprocess: spawning it costs ~25 ms and a second process on every call **(v2)**.

## 5. Layout

```
.engram/                         # shared layer; the private layer has the same shape
  index.md                       # hub + "go to the right wiki first" table (large repos)
  pages.md                       # routing (hand-written) + inventory (generated block, see below)
  playbook.md  triage.md
  flows/<verb-noun>.md           # chains that cross areas
  <area>/                        # sub-wiki per deployable (large repos only)
    index.md  playbook.md  triage.md  <topic>.md ...
  log.md                         # PRIVATE layer only: in git, `git log` is the log **(v2)**
  inbox.md                       # PRIVATE layer only: an append-only file always conflicts in git **(v2)**
  .index.db                      # optional persistent search index (git-ignored)
```

- `pages.md` has a hand-written routing table plus an **inventory block between markers** (`<!-- engram:inventory -->`) that `engram index` regenerates from frontmatter. `engram new` never edits a hand-written table, only that block **(v2)** — rewriting Markdown tables in place is fragile.
- Scale is picked at `engram init` by heuristics (top-level folders, manifests): **small** = flat; **medium** = flat + `flows/`; **large** = sub-wiki per deployable.
- The page format stays compatible with the current `agent-wiki` pages, so the momentum wiki imports as-is.

### Page types (v2: reduced)

`index`, `playbook`, `triage`, `flow`, `topic`, `decision`. Frontmatter: `type`, `title`, optional `refs`, `verified`, `tags`. `practice` and `gotcha` from the first draft overlapped with playbook/topic/triage and are now sections (`## Gotchas`).

## 6. Why Go (measured, and corrected)

Same job in every case: open an FTS5 index over the real 60-page / 214-section momentum wiki and run one BM25 query. Wall time of the **whole process** as launched from Git Bash on this Windows machine, warm, 5 runs:

| Case | Whole process | Above the floor |
|------|---------------|-----------------|
| Floor: `bash -c true` / the Go binary doing nothing | 84–93 ms | — |
| **Go binary**, full search | 104–118 ms | **~25 ms** |
| Python called directly (`python.exe script.py`), full search | 168–193 ms | ~70 ms |
| `uv run python script.py`, full search | 219–301 ms | ~135 ms |
| Node (`node:sqlite`), start only | 251–271 ms | ~170 ms |

"Startup" = the time before our code starts: the OS launches the program and an interpreter has to boot and import its modules on **every** call; a Go binary has none of that. (The first draft compared Go's in-process time with other runtimes' whole-process time, which flattered Go; this table is like-for-like.) Go wins by 45–110 ms per call, and the work itself is tiny (parse 30 ms, index 6 ms, query 1 ms).

Rust: not installed; on Windows `rustup` needs the Visual Studio Build Tools (several GB) or MinGW, neither present. It would shave ~10–15 ms off Go's ~25 ms, invisible next to the ~85 ms process floor. The CLI is language-independent, so it can be swapped later.
Reads need no database file for small wikis (index in memory per call, as OpenWiki does); a persistent `.index.db` (rebuilt by mtime) only pays off past a few hundred pages.

## 7. Commands

```
engram where                    print the resolved layers and the repo id
engram hook session-start       store path(s), area table, playbook headlines — headings only, no page prose (see §9)
engram search <q> [-n 5] [--area A] [--type triage|flow|…] [--layer shared|private]
engram grep <regex> [--type …]  exact/regex over pages, with file:line
engram read <page>[#section]    print one section, not the page
engram near <file|dir>          pages whose refs point at / next to this path
engram new <type> <name>        template (frontmatter + sections); registers in the inventory block
engram note "<text>"            append to the private inbox.md with date
engram verify <page>            stamp `verified:` with the current HEAD after a human/agent confirmed it **(v2)**
engram check [--changed]        frontmatter, dead links, missing refs, orphans, size budgets, secrets
engram stale                    pages whose referenced files changed since `verified:`
engram index                    regenerate inventory blocks (and the persistent index if enabled)
engram init [--scale auto]      create the skeleton (deterministic: folders, templates, scale detection)
engram import <dir>             adopt an existing wiki (agent-wiki layout)
engram stats                    local usage counters (opens per page, search hits) — answers "is it used?"
```

**Search units** are sections and **table rows**, not whole pages. A row becomes `column: value` text under its section heading and carries its table header, so "symptom" and "look first" are both searchable and the hit reads like the row. Code fences count as prose. `log.md`/`inbox.md` are excluded unless `--all` (the spike showed `log.md` outranking real pages).
Weights (the spike, after OpenWiki's): title 8 · heading 6 · row/symptom 6 · identifiers (path, tags, refs) 3 · prose 1. A hit whose refs match the file being edited sorts first.

## 7b. Size budgets (soft, configurable)

Warnings from `engram check`, tunable in `config.toml`; none blocks a write.

| What | Default | Why |
|------|---------|-----|
| Session-start output | 30 lines | Printed into every session, so it costs tokens always |
| A section (what `read` returns) | 60 lines | The real unit of reading |
| A page | 200 lines (warn 300) | Reads and search return sections, so pages can be longer |
| Pages per area | no limit | `search` and the inventory keep many small pages cheap to reach |

Too segmented? Only if hops grow: **≤ 2 hops from an index**. Split a page when it mixes two questions, not because it got long.

## 8. Code references (v2: no new syntax)

```yaml
---
type: flow
title: Subagent cards chain
refs:
  - backend/.../claude_runtime/frames.py#_on_subagent_message
  - frontend/app/src/workspace/components/MessageParts.tsx#groupSteps
verified: 3f2a9c1
---
```

- The first draft invented `[[src:path#L10-40]]`; GitHub would show it literally. Instead `check`/`near` also treat any **backticked token that is an existing repo path** (``backend/x/y.py``) as a reference. Writers just write paths the way they already do.
- Paths are relative to the **repo root** (found as in §4), so they work from either layer and any worktree. A path missing on the current branch is a warning, not an error.
- `#symbol` is a plain text match (no language server); `#L10-40` a line range. Optional range hash (`check --hash`) detects drift without a model.
- `verified: <commit>` + `git diff --name-only <commit>..HEAD` finds stale pages; if the commit is gone (rebase, shallow clone) it falls back to the range hash, else reports "unknown" **(v2)**.
- `engram near MessageParts.tsx` answers "what do I already know about this file?" — also usable from a hook before an edit.

## 9. Agent integration

- **Division of labour (v2).** The binary is deterministic: resolve, search, read, scaffold, lint. The *judgement* — what is worth writing, which area a fact belongs to — is the agent's, via the skills. `init` creates folders and templates; it does not write knowledge.
- **Packaging (v2).** The plugin does **not** bundle the binary: five OS builds × ~10 MB, and a `bin/` shell shim would add an 85 ms bash spawn on every call (hooks cannot branch by OS either). The plugin's hooks and skills call `engram` from `PATH`; the binary is installed separately (release download, winget/brew, or `go install`). If it is missing, the hook prints nothing and the skills say how to install it.
- **Claude Code plugin** (`devengram`): skills `recall` (read), `remember` (write), `engram-init`; SessionStart hook `engram hook session-start`.
- **When to write (decided).** No hook forces a write at the end of a task. The agent decides when something is worth keeping — the end-of-task question ("what would have saved me a search?") lives in the `remember` skill's description and rules, and `engram note` is a tool the agent calls when it judges a fact worth keeping. Nothing is written automatically.
- **Write feedback (v2).** A PostToolUse hook on Write/Edit inside a layer runs `engram check --changed` (frontmatter valid, links, secrets) so mistakes surface immediately.
- **Prompt-injection safety (v2).** The session-start hook prints **only generated content** (paths, titles, area names, counts) — never prose from pages. In `in-repo` mode a PR could otherwise plant instructions that every teammate's agent reads at startup. Page prose arrives only through `search`/`read` tool results, like any repo file.
- **Concurrency (v2).** Agents edit pages with their normal Edit/Write tools; the tool only appends to `inbox.md` (atomic append) and scaffolds. Parallel subagents writing the same page remain the agent's problem; `check` is the safety net.
- **Other agents**: in-repo mode can add a managed block to `AGENTS.md`/`CLAUDE.md` pointing at `.engram/index.md` and `engram search`, only with `engram init --agents-md` (it edits team files).
- **MCP** (later): `engram_search` / `engram_read`, read-only and model-free, if hooks and the CLI prove not enough.
- **Name collision (v2).** `engram` may already exist on someone's `PATH`; `engram where` prints its own version and path, and the plugin checks it before relying on it.

## 10. Non-goals

- No generated documentation, no diagrams, no model calls inside the tool (OpenWiki covers that; `refs:` can point at its pages).
- No embeddings in v1 (BM25 on small, hand-written pages is enough; revisit if recall misses show up in `stats`).
- No sync service: git is the sync for the shared layer, nothing for the private one.
- No scopes beyond shared/private (no global `user` layer).

## 11. How we will know it works (v2)

- `engram stats` + the `claude plugin eval` suite (cases already written for agent-wiki): reads per task, share of tasks answered from the store, wrong or stale answers.
- Parity gate before retiring `agent-wiki`: the momentum wiki imports cleanly, the eval suite passes at least as well, session-start output is within budget.
- Kill criterion: if after a month `stats` shows searches rarely hit and pages rarely open, stop adding features.

## 12. MVP order (status)

1. `where`, `hook session-start`, `read`, `search`, `grep` — **done** (v0.1.0-dev, 12 unit tests; see HANDOFF.md).
2. `new`, `note`, `check`, `index`, `init` (write path and lint) — **done** (33 tests; see HANDOFF.md).
3. `near` + `refs:` + `verify` + `stale` — **done**.
4. Plugin (skills, hooks) + evals; import of the momentum wiki — **done** (evals to review; see HANDOFF.md).
5. `stats` (**done**), persistent index, AGENTS.md block, MCP.

Measured on the real momentum wiki (59 pages), whole process from Git Bash, 5 runs, against an 84–88 ms process floor: `hook session-start` 88–108 ms, `search` 95–104 ms, `read` 79–90 ms, `grep` 88–104 ms — i.e. 0–15 ms of our own work.

## 13. Decisions

- **Layers:** shared + private, private supported from v1 (accepted).
- **Install:** `go install` plus a downloadable binary; the plugin calls `engram` from `PATH` (accepted).
- **Secrets in the shared layer:** `check` warns, never blocks (accepted).
- **`engram note`:** no hook forces it; the agent decides (accepted).
- **Rust:** only if a measurable need appears.

## 14. Open questions

- Should `engram init` offer to write the `AGENTS.md` block, or only print it?
- Persistent index: switch on by page count, or only by explicit config?
