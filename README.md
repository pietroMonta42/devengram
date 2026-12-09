# devengram

A developer's memory for a repository: where to look, triage, rules, flows, and best practices — stored as small Markdown pages, indexed with BM25 (SQLite FTS5), and linked to code paths. Designed to be read in milliseconds by coding agents and developers alike.

The project is **devengram**; the CLI binary and store directory are `engram` (`engram search …`, `.engram/`).

## What It Does

- **Fast local search & reading:** `search` (BM25 over sections and table rows), `grep` (regex), `read` (whole page or `#section`), and `near` (knowledge matching a file or folder path).
- **Structured memory layers:** Supports a shared repo layer (`.engram/`) and a private local layer, with `init`, `new`, `note`, `index`, and `import`.
- **Verification & linting:** `check` validates frontmatter, relative links, anchors, `refs:`, orphans, size budgets, secrets, and machine paths; `verify` and `stale` track whether documented pages still match changed code.
- **Agent hooks & plugin:** `hook session-start` and `hook pre-edit` inject concise context and area-specific rules into Claude Code sessions, backed by the [plugin/devengram](./plugin/devengram) plugin and `stats` usage tracking.

## Local Development (macOS / Linux)

Requires **Go 1.27+**.

```bash
# Build the CLI binary
go build -o bin/engram ./cmd/engram

# Run all tests
go test ./...

# Optional: install `engram` into $GOPATH/bin (or ~/go/bin) so hooks find it on PATH
go install ./cmd/engram
```

On Windows, build `bin/engram.exe` instead (`go build -o bin/engram.exe ./cmd/engram`).

## References & Layout

- Design spec: [DESIGN.md](./DESIGN.md)
- Current handoff & status: [HANDOFF.md](./HANDOFF.md)
- Benchmark vs Python: [docs/bench_search.py](./docs/bench_search.py)

```text
cmd/engram/         CLI entrypoint, write commands, code refs, hook tests
internal/           store, wiki, check, hook, repo, scaffold, stats, verify, files
plugin/devengram/   Claude Code plugin (hooks, skills, evals)
docs/               notes and search benchmarks
```
