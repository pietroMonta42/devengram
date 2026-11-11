#!/usr/bin/env bash
# A repo with no engram store at all.
set -e
echo "# Demo shop" > README.md
git init -q .
git add -A
git -c user.email=eval@example.com -c user.name=eval commit -qm init
