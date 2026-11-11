---
name: engram-init
description: Creates the engram memory skeleton for the current repo, or adopts an existing agent-wiki folder. Use only when the user asks to init or bootstrap the memory, or after recall found no store.
disable-model-invocation: true
---

# Engram init

Deterministic skeleton only. Do not read source files and do not document modules.

1. `engram where` — shows the repo id and layers. A `private(legacy)` layer means an old `~/ai-repos/<repo>/wiki` exists: run `engram import` (copies it to `~/.engram/<id>`, leaves the source untouched) instead of `init`.
2. No layers: ask where it lives if unclear — **private** (`~/.engram/<id>`, never pushed; `engram init --private`) or **shared** (`<repo>/.engram`, committed; `engram init --shared`). Without a flag the `storage` setting in `~/.config/engram/config.toml` decides (default in-repo = shared).
3. `engram init` picks the scale from folder and manifest names (small: flat · medium: + `flows/` · large: a sub-wiki per deployable) and never overwrites. `--scale small|medium|large` overrides.
4. Look at the root README's first screen and the top-level folder names only; fill the root `index.md` (one sentence on what the project is, 3–7 areas not to confuse) and the "Go to the right wiki first" table. Leave playbooks and triage empty: they grow through `remember`.
5. `engram check` and `engram index`; report the scale and files created. Shared layer: tell the user `.engram/` is theirs to commit.
