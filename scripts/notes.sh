#!/usr/bin/env bash
# Prints what CHANGELOG.md says about a version, and fails if it says nothing: notes.sh 0.20.0
set -euo pipefail
cd "$(dirname "$0")/.."
notes=$(awk -v v="$1" '/^## / { on = ($2 == v); next } on' CHANGELOG.md)
[[ $notes == *[![:space:]]* ]] || { echo "CHANGELOG.md has nothing about $1" >&2; exit 1; }
printf '%s\n' "$notes"
