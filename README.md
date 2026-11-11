# devengram

A developer's memory for a repo: where to look, triage, rules, flows, best practices — small Markdown pages,
searchable (BM25) and linkable to code. Written by agents as they work, read in milliseconds.

The project is **devengram**; the command and the store directory are `engram` (`engram search …`, `.engram/`).

- Design: [DESIGN.md](./DESIGN.md)
- Spike (reads): `go build -o bin/engram.exe ./cmd/engram && bin/engram.exe search <wiki-dir> <query>`
- Benchmark vs Python: `docs/bench_search.py`

## Name

Chosen from a list of ~30: *engram* (the physical trace of a memory) was the favourite, but the bare name is taken on npm and PyPI,
so the project is `devengram` (free on both, and "dev" says whose memory it is) while the command stays short.
Other candidates kept for reference: engramwiki, waymem, recallwiki, devwiki, cairn, tacit, sherpa.

## Layout

```
cmd/engram/     the binary (spike: search)
internal/       packages as they appear (store, index, refs, check)
docs/           notes, benchmarks
DESIGN.md
```
