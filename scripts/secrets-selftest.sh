#!/bin/sh
# Checks that .gitleaks.toml catches a CurseForge key and a Modrinth token in the
# forms people use, and leaves references to one alone. Usage: secrets-selftest.sh <gitleaks...>
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT

# Random and built here, so that this file holds nothing that looks like a key.
body=$(head -c 400 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | cut -c1-53)
key='$2a$10$'"$body"
mkdir "$dir/bad" "$dir/good"
printf 'CURSEFORGE_API_KEY=%s\n' "$key" >"$dir/bad/plain.env"
printf "CURSEFORGE_API_KEY='%s'\n" "$key" >"$dir/bad/quoted.env"
printf '[credentials]\ncurseforge_api_key = "%s"\n' "$key" >"$dir/bad/config.toml"
printf 'const key = "%s"\n' "$key" >"$dir/bad/key.go"
printf 'curl -H "x-api-key: %s" https://api.curseforge.com\n' "$key" >"$dir/bad/call.sh"
printf 'CURSEFORGE_API_KEY=%s\n' "$body" >"$dir/bad/other-format.env"
printf 'MODRINTH_TOKEN=mrp_%s\n' "$body" >"$dir/bad/modrinth.env"
printf 'my token is mrp_%s, thanks\n' "$body" >"$dir/bad/modrinth.md"

printf 'CURSEFORGE_API_KEY=\n' >"$dir/good/empty.env"
printf 'CURSEFORGE_API_KEY: ${{ secrets.CURSEFORGE_API_KEY }}\n' >"$dir/good/workflow.yml"
printf 'CURSEFORGE_API_KEY="$MY_OWN_CURSEFORGE_KEY_VARIABLE"\n' >"$dir/good/run.sh"
printf 'case "curseforge_api_key":\n\tcfg.Credentials.CurseForgeAPIKey = value\n' >"$dir/good/switch.go"

scan() { "$@" dir --config "$root/.gitleaks.toml" --redact --no-banner --log-level error "$file"; }

failed=0
for file in "$dir"/bad/*; do
  if scan "$@" >/dev/null 2>&1; then
    echo "missed the key in ${file##*/}" >&2
    failed=1
  fi
done
for file in "$dir"/good/*; do
  if ! scan "$@"; then
    echo "false alarm in ${file##*/}, or the scanner did not run" >&2
    failed=1
  fi
done
[ "$failed" = 0 ] && echo 'secret rules: ok'
exit "$failed"
