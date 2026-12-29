#!/usr/bin/env bash
# docs/api.md must list the same API routes, and docs/configuration.md the same
# TUESDAISY_* variables, as the code.
# It compares names only, not what the text says about them.
set -u
export LC_ALL=C
cd "$(dirname "$0")/.." || exit 2

route='(GET|POST|PUT|PATCH|DELETE) /[^ `"?]*'
code() { find main.go internal -name '*.go' ! -name '*_test.go' -exec cat {} +; }

code_routes=$(code | grep -E 'mux\.Handle' | grep -oE "$route" | grep -vx 'GET /' | sed 's/{[a-z]*}/ID/g' | sort -u)
readme_routes=$(grep -E '^\| `' docs/api.md | grep -oE "$route" | sort -u)
code_vars=$(code | grep -oE '"TUESDAISY_[A-Z_]+"' | tr -d '"' | sort -u)
readme_vars=$(grep -oE '^\| `TUESDAISY_[A-Z_]+`' docs/configuration.md | grep -oE 'TUESDAISY_[A-Z_]+' | sort -u)

if [ -z "$code_routes" ] || [ -z "$code_vars" ]; then
  echo "readme-check: found no routes or variables in the code; fix this script" >&2
  exit 2
fi

status=0
report() { # FILE MESSAGE LINES
  [ -z "$3" ] && return
  status=1
  while IFS= read -r line; do echo "$1: $2: $line"; done <<<"$3"
}
report docs/api.md "missing route" "$(comm -23 <(echo "$code_routes") <(echo "$readme_routes"))"
report docs/api.md "route not in the code" "$(comm -13 <(echo "$code_routes") <(echo "$readme_routes"))"
report docs/configuration.md "missing variable" "$(comm -23 <(echo "$code_vars") <(echo "$readme_vars"))"
report docs/configuration.md "variable not in the code" "$(comm -13 <(echo "$code_vars") <(echo "$readme_vars"))"
[ $status = 0 ] && echo "Docs: routes and variables match the code."
exit $status
