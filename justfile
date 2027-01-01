# Justfile setup
# ================================================================================
set shell := ["zsh", "-cu"]

PACKAGE := "packdex"
PACKAGE_BIN := "./bin/" + PACKAGE
PACKAGE_CMD := "./cmd/" + PACKAGE
DESKTOP_PACKAGE := "packdex-desktop"
DESKTOP_BIN := "./bin/" + DESKTOP_PACKAGE
VERSION := `git describe --tags --always --dirty 2>/dev/null || echo dev`
LDFLAGS := "-X main.version=" + VERSION
# Where install puts the binary; for all users: sudo just PREFIX=/usr/local install
PREFIX := env("PREFIX", home_directory() / ".local")
BIN_DIR := PREFIX / "bin"

# Build
# ================================================================================

# Also updates the agent skill in skills/packdex
build:
	mkdir -p bin
	go build -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}}
	sh scripts/skill.sh
	@size=$(stat -c %s {{PACKAGE_BIN}} 2>/dev/null || stat -f %z {{PACKAGE_BIN}} 2>/dev/null); \
	echo "Build size: $(awk "BEGIN {printf \"%.2f MB\", $size/1048576}")"

build-run:
	go build -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}} && {{PACKAGE_BIN}}

# Build the desktop app into bin/packdex-desktop
desktop-build:
	mkdir -p bin
	cd desktop && go build -trimpath -o ../{{DESKTOP_BIN}} .

watch:
	@rg --files | entr -r sh -c 'sleep 0.5; go build -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}}'

dev-build:
	go build -gcflags "all=-N -l" -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}}

# Install the CLI and desktop app in PREFIX/bin (default ~/.local/bin), on Linux with a launcher entry
install: build desktop-build
	install -d "{{BIN_DIR}}"
	install -m 0755 {{PACKAGE_BIN}} "{{BIN_DIR}}/{{PACKAGE}}"
	install -m 0755 {{DESKTOP_BIN}} "{{BIN_DIR}}/{{DESKTOP_PACKAGE}}"
	sh scripts/desktop-entry.sh install "{{PREFIX}}"

# Remove the installed builds from PREFIX/bin
uninstall:
	rm -f "{{BIN_DIR}}/{{PACKAGE}}" "{{BIN_DIR}}/{{DESKTOP_PACKAGE}}"
	sh scripts/desktop-entry.sh remove "{{PREFIX}}"

# Make the copies of assets/icon.svg that the desktop app and the docs use
icon:
	cd desktop && go run ./internal/brand/gen ..

test:
	go test ./...

test-verbose:
	go test -v ./...

clean:
	rm -rf bin

# Documentation
# ================================================================================

# The pages in docs/src/content/docs are written by hand; Astro builds them.
docs-dev:
	cd docs && bun install && bun run dev

docs-build:
	@echo "🏗️  Building documentation site..."
	cd docs && NODE_ENV=production bun run build

docs-preview:
	@echo "👀 Previewing built documentation..."
	cd docs && bun run preview

docs-clean:
	@echo "🧹 Cleaning documentation build artifacts..."
	rm -rf docs/dist docs/.astro docs/node_modules

# Agent-friendly verification (see Makefile for pinned linter/coverage tooling)
# ================================================================================

check:
	make check

# Fast local feedback (no lint, no race, no coverage gate, no secrets, no skill)
check-fast:
	make check-fast

fuzz fuzztime="10s":
	make fuzz FUZZTIME={{fuzztime}}

format:
	make format

format-check:
	make format-check

lint:
	make lint

test-coverage:
	make test-coverage

audit:
	make audit

# Look for committed credentials
secrets:
	make secrets

# Generate the agent skill in skills/packdex
skill:
	make skill

skill-check:
	make skill-check

hooks-install:
	make hooks-install
