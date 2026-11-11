---
name: remember
description: Writes to the repo's engram memory when something would have saved the next session a search - a path, a flow, a symptom row, a standing rule, a user preference. Use at the end of a task after answering "what would have saved me searching, or told me what the user wants?", or when the user says "remember this". Skip one-offs.
---

# Remember

You decide what is worth keeping; the `engram` binary only scaffolds and lints. Nothing is written automatically.

## When
Write when: a path took 3+ searches to find; you traced a chain across 3+ files (a **flow**); a symptom routed wrong twice; the user stated a rule or preference ("always…", repeated twice); the repo layout changed. **Do not** write one-off fixes, ticket ids, branch names, or pasted traces.

## How
1. **Quick fact, unsure where it goes** → `engram note "<one line>"` (private inbox, dated). Fold it into a page later.
2. **Existing page** → find it with `engram search`, edit only that row/section with your normal Edit tool. Backlink stays to the folder `index.md`.
3. **New page** → `engram new <type> <name>` (types: `topic`, `flow`, `decision`, `playbook`, `triage`, `index`; name may carry an area: `backend/api/rate-limit`). It writes to the **private** layer; add `--shared` only when the team should have it (it is committed). Then fill the template and **link the page from an index or routing table** (`engram check` reports orphans).
4. **Code references**: put the files in `refs:` (`path/from/repo/root#symbol`) and write paths in backticks; `engram near <file>` finds them later.
5. After editing: `engram check <page>` (the PostToolUse hook does this for you), then `engram verify <page>` once you confirmed it is still true.

## Shape
Pages are 10–30 lines named for the exact thing, tables over prose, sections under 60 lines, pages under 200. Small specific pages beat longer rows; reachable from an index in ≤2 hops. Never put secrets or machine paths (`C:\Users\…`) in a shared page — `check` warns, it does not block.
