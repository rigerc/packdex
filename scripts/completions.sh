#!/bin/sh
# Writes shell completion files for release archives.
set -eu
cd "$(dirname "$0")/.."
rm -rf completions
mkdir completions
for shell in bash zsh fish powershell; do
	go run ./cmd/packdex completion "$shell" >"completions/packdex.$shell"
done
