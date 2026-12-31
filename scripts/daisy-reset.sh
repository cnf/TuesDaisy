#!/usr/bin/env bash
# Forgets the test Daisy of devenv.nix: her data, backups and key. The next start is
# a new one. Nothing outside build/test-daisy is touched.
set -eu
cd "$(dirname "$0")/.."
dir=$(pwd -P)/build/test-daisy

if [ ! -e "$dir" ]; then
  echo "There is no test Daisy yet."
  exit 0
fi
# Processes of other users cannot be looked at, but do not run her either.
if [ -n "$(find /proc/[0-9]*/fd -lname "$dir/*" -print -quit 2>/dev/null)" ]; then
  echo "The test Daisy is running. Stop her first." >&2
  exit 1
fi
rm -rf -- "$dir"
echo "The test Daisy is gone. The next start is a new one."
