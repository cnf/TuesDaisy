#!/usr/bin/env bash
# Complexity and import rules (pitlord.json), and the docs check when enabled.
# Exit: 0 clean, 1 a rule is broken, 2 the check itself could not run.
set -u
cd "$(dirname "$0")/.." || exit 2

log=$(mktemp) || exit 2
trap 'rm -f "$log"' EXIT

refresh() {
  if [ -d .warlock/lexicon ]; then
    lexicon scan --repo . >"$log" 2>&1 || return 1
  else
    lexicon init --repo . >"$log" 2>&1 || return 1
  fi
  arcana sync --register >>"$log" 2>&1
}

# Arcana 0.7.0 can fail to update its graph after repeated edits of a new file.
# The graph is derived, so rebuild it once.
if ! refresh; then
  rm -rf .warlock/arcana
  if ! refresh; then
    cat "$log"
    echo "code-check: could not index the code" >&2
    exit 2
  fi
fi

status=0
pitlord check --policy pitlord.json
case $? in
  0) ;;
  1) status=1 ;;
  *) echo "code-check: pitlord could not run" >&2; exit 2 ;;
esac

if [ "${CODE_CHECK_DOCS:-0}" = 1 ]; then
  scribe check --repo . --all || status=1
  scripts/readme-check.sh || status=1
else
  echo "Docs: not checked (CODE_CHECK_DOCS in devenv.nix)."
fi
exit $status
