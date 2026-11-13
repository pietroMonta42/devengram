# Handoff — devengram (read this first in a new session)

**What it is.** A developer's memory for a repo (wiki + triage + rules + flows + code refs), as small Markdown pages, read by agents in milliseconds. Successor of the personal `agent-wiki` Claude Code plugin. Project `devengram`, command and store dir `engram` (`.engram/`). Go, single static binary, pure-Go SQLite (FTS5/BM25).

**Read first:** `DESIGN.md` (v2, decisions in §13). Code map below.

## State (v0.1.0-dev) — read path and write path done
| Command | Status |
|---------|--------|
| `where`, `hook session-start`, `search`, `grep`, `read` | working |
| `new`, `note`, `index`, `check`, `init` | working, unit-tested (51 tests green: `go test ./...`; `go vet`, `gofmt` clean) |
| `near`, `verify`, `stale` | working, unit-tested (step 3) |
| `read` (no args), `import`, `check --hook` | working, tested (step 4 CLI side) |
| `stats` | working, tested |

```
cmd/engram/main.go            CLI (flag parsing, output), read commands, sessionStart()
plugin/devengram/            Claude Code plugin: skills recall/remember/engram-init, hooks (SessionStart, PostToolUse check --hook), evals/ (4 cases)
cmd/engram/code.go            near, verify, stale
cmd/engram/write.go           new, note, index, check, init (+ write_test.go, end to end in a sandbox repo)
internal/repo/                repo root + id without spawning git (worktree aware)
internal/store/               layers: ENGRAM_HOME | <repo>/.engram | ~/.engram/<id> | legacy; Target() for writes; Storage() reads config.toml
internal/wiki/parse.go        frontmatter, sections, table rows -> Units (the inventory block is skipped)
internal/wiki/search.go       Load (parallel), Search (FTS5, bm25 8/6/6/1/3 + coverage + --near), Grep
internal/wiki/read.go         page#section reader (path-escape safe)
internal/wiki/summary.go      session-start summary: counts + folder names ONLY (no page prose: injection safety)
internal/scaffold/            PagePath/Template/NewPage, Index (inventory block), Note, Detect+Init (skeleton), ExcludeLocal
internal/wiki/near.go          Relate (exact|suffix|folder|sibling), Near, Page.Paths
internal/verify/              Stamp (frontmatter `verified:`), Locate, Stale (git diff --name-only <commit>)
internal/check/               Layer() lint + scan.go (secrets, machine paths)
docs/bench_search.py          Python comparison benchmark
```
Build: `go build -o bin/engram.exe ./cmd/engram` (bin/ is git-ignored). Try it from a repo with a wiki: `engram search <terms>`; the momentum repo works via the legacy layer.

## Decisions already taken (don't re-litigate)
- Two layers: shared (`<repo>/.engram/`, pushed) + private (`~/.engram/<id>/`); `log.md`/`inbox.md` only in private.
- Binary NOT bundled in the plugin; plugin/hooks call `engram` from PATH; install via `go install` + release download.
- `engram note` is called by the agent when it judges worth keeping; no Stop hook.
- Secrets in shared layer: warn, not block. Size budgets are warnings (hook 30 lines, section 60, page 200).
- Code refs: `refs:` frontmatter + backticked paths detected automatically; no new inline syntax.
- Go over Python/Node (measured: ~25 ms above a ~85 ms process floor vs ~70 / ~135 ms). Rust only if needed (needs Build Tools/MinGW, not installed).

## Write path: behaviour worth knowing (step 2, done)
- `new <type> [name]`: `flow`->`flows/<n>.md`, `decision`->`decisions/<n>.md`, `topic`->`<n>.md` (name may carry an area `backend/api/x`), `index|playbook|triage` -> `<area>/<type>.md` (name = area, optional). Never overwrites (O_EXCL). Writes private unless `--shared`; then regenerates the inventory block in that layer's `pages.md` (creates it, or appends the block when markers are absent; text outside the markers and CRLF are preserved).
- **Writes never go to the legacy layer** (`~/ai-repos/<repo>/wiki`): creating `~/.engram/<id>` would shadow it (Resolve prefers it), and its `pages.md` is hand-written. `new`/`note`/`index` on momentum print a refusal pointing at `--shared`, `ENGRAM_HOME`/`--dir`, or the future `engram import`. Decision of this session, revisit with `import`.
- `note`: one O_APPEND write of `- YYYY-MM-DD: text` to private `inbox.md`; warns on stderr if the text looks like a secret.
- `check [pages…] [--changed] [--layer] [--dir]`: errors = unclosed/duplicate frontmatter, dead relative links (exit 1); warnings = missing frontmatter/type/title, unknown type (legacy aliases accepted), dead anchors, missing `refs:` and backticked file-looking paths (relative to repo root, also tried relative to the layer and page), orphans (inventory block does not count as a link), size budgets (page 200, section 60 excluding the H1, session-start 30), secrets (all layers, matches shortened in the report) and machine paths (shared layer only). `--changed` = git status for the shared layer, files modified in the last 10 minutes for the private one (no git there); with page arguments orphan checks are skipped.
- `init [--scale auto|small|medium|large] [--shared|--private]`: scale from folder + manifest NAMES only (large >= 4 folders with a manifest at depth 1-2; medium 2-3 or >= 6 top folders). Layer = flag, else `storage` in `~/.config/engram/config.toml` (in-repo/local -> shared, external -> private; local also adds `.engram/` to `.git/info/exclude`). Creates missing files only, never overwrites.
- Search ignores the generated inventory block (it only duplicated titles).

## Tried on real data
- Throwaway repo (large scale, 4 deployables): init, new (both layers), note with a fake secret, check, search all behave.
- momentum + legacy wiki, read-only: `check` 0 errors, 132 warnings, all `missing-path`: the legacy pages write paths relative to a sub-project (`workspace/components/MessageParts.tsx` under `frontend/app/src`), not the repo root. No dead links, orphans or secrets. 104 ms whole process. Fixed afterwards: `check` now accepts a path when some repo file ends with it (`git ls-files -co`, listed lazily only when a path is missing from the root; bare names never match). momentum: 132 -> 5 warnings (all plausible dead refs), `check` ~250 ms instead of ~105 ms.

## Code refs (step 3, done)
- `near <file|dir>`: units whose refs/backticked paths relate to the path, closest first: exact, suffix (legacy pages write `components/X.tsx` relative to a sub-project, so suffix matches fix that), folder, sibling. Max 2 units per page. Broad folder tokens (`frontend/`) rank equal to specific ones: possible improvement is ranking by token depth.
- `verify <page>...`: stamps `verified: <git short HEAD>` (replaces the old stamp; CRLF kept; refuses legacy and pages without frontmatter).
- `stale`: one `git diff --name-only <commit>` per distinct stamp (commit vs working tree, so uncommitted edits count); a page is stale if a file it names, or a folder holding one, changed (siblings do not count). Commit gone -> "unknown"; the range-hash fallback of DESIGN §8 is NOT implemented, nor `check --hash`.
- Tried on momentum (legacy, read-only): `near MessageParts.tsx` finds 3 suffix hits; `stale` reports 59 pages without a stamp; `verify` refuses (legacy).

## Step 4 (done, evals pending review)
- `engram read` with no argument prints `index.md` plus `project-overview.md`/`overview.md` when present; `--area DIR` prints that sub-wiki's `index.md`.
- `engram import [<dir>] [--shared]`: copies the `.md` tree (default source: the legacy layer) into `~/.engram/<id>`; never overwrites, never touches the source; refreshes the inventory. Once `~/.engram/<id>` exists, Resolve stops reading the legacy folder (the old `agent-wiki` plugin keeps using it). Tried on momentum with HOME pointed at a temp dir (the real `~/.engram` was NOT created): 60 pages, `check` 0 errors, note works, session-start unchanged.
- `engram check --hook`: PostToolUse hook; reads the tool call from stdin, lints only the written `.md` if it is a page of a layer; silent when clean, else prints `additionalContext` JSON.
- Plugin in `plugin/devengram/` (`claude plugin validate` passes); local marketplace `plugin/.claude-plugin/marketplace.json` (`claude plugin marketplace add <abs path to plugin>`, then install `devengram@devengram-local`). The binary is NOT bundled: `engram` must be on PATH (`go install ./cmd/engram`). Hooks use exec form (`command: engram`).
- Evals (`plugin/devengram/evals/`): recall-routes-to-subwiki, remember-writes-triage-row, remember-skips-oneoff, recall-without-a-store; run with `claude plugin eval plugin/devengram --scaffold --trust-plugin --runs 1 --ablation none`. **Not runnable on this Windows machine**: any case that grants Bash is refused by `claude plugin eval` ("Windows sandbox is not active on this session (feature gate off)"). Also needed: no unreadable PATH entry (`...\systemprofile\...\WindowsApps` gave EPERM; strip it for the run) and Git Bash, not PowerShell (backslash paths break the scaffold call). Runs without Bash score meaninglessly. Options: try the plugin by hand (`claude plugin marketplace add <abs>/plugin`, `claude plugin install devengram@devengram-local`), or run the suite on Linux/WSL with a `GOOS=linux` build of engram: `claude plugin eval plugin/devengram --scaffold --trust-plugin --runs 1 --ablation none --allow-tools Bash,Edit,Write`. Case format: `case.yaml` + `prompt.md` (frontmatter max_turns/allowed_tools) + `graders/*.md`.
- Parity gate before retiring `agent-wiki` (DESIGN §11) still open: run both suites, then `engram import` momentum for real and compare session-start output.

## Stats and search filter (done)
- Every `search`, `read`, `near`, `grep` appends one line (`unix 	 cmd 	 count 	 detail`) to `~/.engram/.stats/<id>.log` (`$ENGRAM_HOME/.stats.log` when set; nothing with `--dir` or `ENGRAM_NO_STATS=1`). A single O_APPEND write, errors ignored; ~0.4 ms, no measurable change on a ~67 ms search (10-run averages 65-68 ms with and without). The folder is `~/.engram/.stats`, so it never creates `~/.engram/<id>` (that would shadow a legacy wiki). The log is never rotated (~80 bytes per call). Query text is stored (local only).
- `engram stats [--since 30d] [--reset]`: counts per command, searches with no result, searches followed by a read within 5 min, most-read pages, newest zero-hit queries (the pages to write). This is the DESIGN §11 kill-criterion data.
- Search drops filler: hits matching far fewer query terms than the best one (bar = top coverage - (top-1)/2) are cut unless they are about a `--near` file. "docs generation" on momentum went from 5 hits (2 about CRDs/env files) to 3.
- `recall` skill: added "go straight to the file the hit names, no exploratory ls/Glob". Unproven (the evals cannot run on this Windows box): watch whether the agent still lists folders; if it does, revert that sentence.
- After reinstalling the binary the plugin needs no change except that edit: `claude plugin update devengram@devengram-local` (or uninstall/install) picks up the new SKILL.md.

## Git is a plus, not a requirement (done)
- Project root (`repo.Find`): nearest `.git` > nearest folder with `.engram/` > nearest folder with a manifest (package.json, go.mod, pyproject.toml, Makefile, ...). Home and its ancestors never count (they hold `~/.engram` and stray manifests). No anchor = "no project found here" and the hooks stay silent. `engram init` in a non-git folder makes the current folder the root (no guessing from manifests); deeper folders then find it through `.engram/`. Non-git id = folder name + hash of the path (so it differs per machine location; with git it comes from the remote).
- With git you get: remote-based id shared by worktrees, `git ls-files` for the file list, `git status` for `check --changed`, commit stamps and exact `stale`. Without: `files.List` walk (skips hidden and build folders, 100k cap), mtime for `--changed`, and `verify` stamps `verified: d:2026-11-11T15:04:05` that `stale` compares with file mtimes (second resolution, 1 s slack). A commit stamp in a non-git folder reads as "unknown". `local` storage skips `.git/info/exclude` without git.
- Monorepo caveat without git: a manifest in a subfolder anchors there unless the store (`.engram/`) is higher up; run `init` at the real root.

## Rules before editing (PreToolUse hook, done)
Problem seen on momentum: an agent edited `GateReviewBanner.tsx` without reading the frontend playbook (`is`/`has` boolean props) and the PR bot flagged it. Fix: `engram hook pre-edit` (plugin hook `PreToolUse`, matcher `Edit|Write|MultiEdit`, `additionalContext`, never blocks).
- Area of the file: the layer's `index.md` "Go to the right wiki first" table (longest matching repo folder -> sub-wiki). It prints that area's playbook rows (max 14) and, for exact/suffix matches of the file, up to 3 notes (`near`). No table (small repos): the root playbook.
- Once per session: keys `area:<layer>:<dir>` and `file:<rel>` in `$TMP/engram-hook-<session_id>.seen`; a second edit in the same area/file is silent (no page loading on the path that finds everything seen... it still reads index.md, ~1 ms).
- Silent for files outside the project, files inside a layer (memory edits are covered by `check --hook`), no layers, bad input. Header says the text is stored data, not instructions (it is page prose in a hook channel; keep that in mind for shared `.engram/`: a PR could plant text there; `check` does not judge prose).
- Stats: `pre-edit` events are recorded (count = rules shown) but `engram stats` does not summarise them yet.
- The inbox is excluded from near notes (fold notes into pages to make them appear). The last momentum notes (gate review panel, `make dev-reset` from WSL, is/has) are still in `~/.engram/momentum-39bc0e/inbox.md`.

### Measured cost and the fixes that followed (2026-11-13)
- Context, first edit of an area per session (momentum, chars/3.5 as a rough token count): frontend ~380 tokens (9 rules), orchestrator-api/shared-library ~320, orchestrator-worker ~590, dev ~690 (14, the cap), ci-cd ~220. A session touching 1-3 areas: ~400-1,500 tokens; all 7 areas ~3,200. Reading the playbook by hand costs about the same (frontend 1.6 KB, root 4 KB).
- Time, process launched directly as Claude Code does (12 runs, median): `engram version` 28 ms, first edit in an area 43 ms, repeat 29 ms, file outside the project 28 ms. Claude Code's own hook handling is not included. (The ~160 ms seen earlier included a bash spawn.)
- Fixes: (1) the session-start hook reads its JSON and, on `source` compact or clear, forgets what pre-edit showed for that session (all agents), so the rules come back after a compaction; resume keeps them. Stdin is read with a 150 ms cap so an open empty pipe cannot hang the start (36 ms median with real hook input). (2) A subagent's call (hook input `agent_id`, field name NOT verified against a real subagent run) has its own "already shown" file. (3) In a repo with an area table, a file in no mapped area is silent (the root playbook was ~640 tokens of noise for `docs/`); without a table (small repos) the root playbook is still shown. (4) `ENGRAM_PRE_EDIT=0` (or off/false) turns the hook off.
- `.seen` files in `%TEMP%` are never cleaned (a few hundred bytes per session).

## Next steps (DESIGN §12)
5. Persistent index, AGENTS.md block, MCP; optional range-hash fallback for `stale`; `near` ranking by token depth; show `pre-edit` in `stats`. Decide on the kill criterion after a month of `engram stats`.
