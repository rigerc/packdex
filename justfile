# Justfile setup
# ================================================================================
set shell := ["zsh", "-cu"]

PACKAGE := "packdex"
PACKAGE_BIN := "./bin/" + PACKAGE
PACKAGE_CMD := "./cmd/" + PACKAGE
VERSION := `git describe --tags --always --dirty 2>/dev/null || echo dev`
LDFLAGS := "-X main.version=" + VERSION
# Where install puts the binary; for all users: sudo just PREFIX=/usr/local install
PREFIX := env("PREFIX", home_directory() / ".local")
BIN_DIR := PREFIX / "bin"

# Build
# ================================================================================

# Also updates the agent skill in skills/packdex
build:
	go build -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}}
	sh scripts/skill.sh
	@size=$(stat -c %s {{PACKAGE_BIN}} 2>/dev/null || stat -f %z {{PACKAGE_BIN}} 2>/dev/null); \
	echo "Build size: $(awk "BEGIN {printf \"%.2f MB\", $size/1048576}")"

build-run:
	go build -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}} && {{PACKAGE_BIN}}

watch:
	@rg --files | entr -r sh -c 'sleep 0.5; go build -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}}'

dev-build:
	go build -gcflags "all=-N -l" -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}}

# Install local build in PREFIX/bin (default ~/.local/bin)
install:
	install -d "{{BIN_DIR}}"
	install -m 0755 {{PACKAGE_BIN}} "{{BIN_DIR}}/{{PACKAGE}}"

# Remove the installed build from PREFIX/bin
uninstall:
	rm -f "{{BIN_DIR}}/{{PACKAGE}}"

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
