#!/usr/bin/env bash
# A tiny repo plus a shared engram store (.engram/) for it.
set -e
mkdir -p .engram/services/checkout .engram/services/auth services/checkout/src services/auth/src
echo "# Demo shop" > README.md
echo "def add_to_cart(): ..." > services/checkout/src/cart.py
echo "def login(): ..." > services/auth/src/session.py
git init -q .
git add -A
git -c user.email=eval@example.com -c user.name=eval commit -qm init

cat > .engram/index.md <<'MD'
---
type: index
title: Demo shop — index
---

# Demo shop

## Go to the right wiki first

| Repo folder | Wiki |
|-------------|------|
| `services/checkout/` | [services/checkout](./services/checkout/index.md) |
| `services/auth/` | [services/auth](./services/auth/index.md) |

| Need | Page |
|------|------|
| Rules before editing | [playbook.md](./playbook.md) |
| Symptom, unknown area | [triage.md](./triage.md) |
MD
cat > .engram/playbook.md <<'MD'
---
type: playbook
title: Playbook
---

# Playbook

## Rules

| Rule | Why |
|------|-----|
| Prefer the sub-wiki playbook for project rules | Keeps the root short |
MD
cat > .engram/triage.md <<'MD'
---
type: triage
title: Triage
---

# Triage

## Symptoms

| Symptom | Look first |
|---------|------------|
| Cart total wrong | services/checkout |
MD
cat > .engram/services/checkout/index.md <<'MD'
---
type: index
title: Checkout
---

# Checkout

Cart and order totals. Start at `services/checkout/src/cart.py`.

| Need | Page |
|------|------|
| Symptom in checkout | [triage.md](./triage.md) |
MD
cat > .engram/services/checkout/triage.md <<'MD'
---
type: triage
title: Checkout triage
refs:
  - services/checkout/src/cart.py
---

# Checkout triage

## Symptoms

| Symptom | Look first |
|---------|------------|
| Cart total wrong | `services/checkout/src/cart.py` |
MD
cat > .engram/services/auth/index.md <<'MD'
---
type: index
title: Auth
---

# Auth

Login and sessions. Start at `services/auth/src/session.py`.

| Need | Page |
|------|------|
| Symptom in auth | [triage.md](./triage.md) |
MD
cat > .engram/services/auth/triage.md <<'MD'
---
type: triage
title: Auth triage
---

# Auth triage

## Symptoms

| Symptom | Look first |
|---------|------------|
| 401 on every request | `services/auth/src/session.py` |
MD
