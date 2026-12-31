#!/bin/sh
# Generates the agent skill in skills/packdex from the --help text of packdex.
# Without a binary it builds packdex from the source into a temporary folder;
# pass an already built one (named packdex) to skip that. With --check it
# changes nothing and fails when the skill is outdated.
# Usage: skill.sh [--check] [packdex binary]
set -eu
cd "$(dirname "$0")/.."

check=false
if [ "${1:-}" = --check ]; then
	check=true
	shift
fi
binary=${1:-}
skill=skills/packdex

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
trap 'exit 1' HUP INT TERM

if [ -z "$binary" ]; then
	# The help text does not depend on the version, so the plain build is enough.
	# The binary is named packdex: the generator takes the command name from it.
	mkdir "$tmp/bin"
	binary=$tmp/bin/packdex
	if ! "${GO:-go}" build -o "$binary" ./cmd/packdex >"$tmp/log" 2>&1; then
		cat "$tmp/log" >&2
		exit 1
	fi
fi

# --notes takes a CSV record: the inner double quotes keep the commas in a note.
# The generator does not sort --metadata, so do not pass more than one.
if ! "${GO:-go}" run github.com/yardenshoham/cobra-to-skills@v0.1.0 generate "$binary" \
	--output "$tmp/packdex" \
	--name packdex \
	--license MIT \
	--description "Build and maintain NeoForge, Fabric and Quilt modpacks for Modrinth and CurseForge with the packdex CLI. Use when creating, importing, updating, auditing, installing, test-running or exporting a NeoForge, Fabric or Quilt modpack, when adding or removing mods, resource packs or shaders, or when a folder has packdex.toml or packdex.lock." \
	--notes '"Pass `--json` to get one JSON object on stdout: check `ok`, then read `data`, or `error.code` and `error.hint`. Progress goes to stderr."' \
	--notes '"packdex prompts only in a terminal, and only what a flag, argument, environment variable or stdin can also supply. `--json`, `--yes`, `--no-input`, `PACKDEX_NO_INPUT` and `CI` hold prompts back; with prompts off a command fails fast and names what is missing. The EULA ask is never skipped by `--yes`."' \
	--notes '"Use `-C <folder>` to work on a pack in another folder. Other relative paths in the command then start from that folder too."' \
	--notes '"In a workspace, which has its packs in `packs/<name>/`, name the pack with `--pack <name>`; other relative paths stay as they are. Outside of a pack, a command without it uses the only pack, and fails with `pack_ambiguous` when there are several."' \
	--notes '"Pass `--accept-eula` to `run server` only when the user has said that they accept the Minecraft EULA."' \
	--notes '"Preview a change where the command allows it: `add --dry-run`, `install --dry-run`, `update --check`, `export --check`."' \
	--notes '"Use `--force` and `--overwrite` only when the user agrees: they accept incompatibilities and replace edited files."' \
	--notes '"Change entries with packdex commands. Do not edit `packdex.lock` by hand."' \
	--notes '"Never put a credential in a command or a pack file. Let the user run `packdex config set curseforge_api_key`, which asks for the value."' \
	--notes '"Exit codes: 0 success, 1 other failure, 2 wrong usage, 3 invalid or stale manifest or lock, 4 could not resolve, 5 network or platform failure, 6 integrity failure, 7 blocked by policy or updates found, 8 test server failed."' \
	>"$tmp/log" 2>&1; then
	cat "$tmp/log" >&2
	exit 1
fi

if $check; then
	if ! diff -r "$skill" "$tmp/packdex"; then
		echo "$skill is outdated: run 'just skill' and commit the result" >&2
		exit 1
	fi
	exit 0
fi

# Replaced as a whole, so that pages of removed commands go away.
rm -rf "$skill"
mkdir -p "$(dirname "$skill")"
mv "$tmp/packdex" "$skill"
