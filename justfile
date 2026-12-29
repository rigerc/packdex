# Justfile setup
# ================================================================================
set shell := ["zsh", "-cu"]

PACKAGE := "packdex"
PACKAGE_BIN := "./bin/" + PACKAGE
PACKAGE_CMD := "./cmd/" + PACKAGE
VERSION := `git describe --tags --always --dirty 2>/dev/null || echo dev`
LDFLAGS := "-X main.version=" + VERSION

cli_docs := "bin/go-cli-docs"
cli_pack := "bin/go-cli-package"

_install-docs:
	@if [ ! -f ./bin/go-cli-docs ]; then \
		echo "📥 Installing go-cli-docs..."; \
		GOBIN="{{justfile_directory()}}/bin" "$(go env GOROOT)/bin/go" install github.com/imdevan/go-cli-docs/cmd/go-cli-docs@latest; \
	fi

_install-pack:
	@if [ ! -f ./bin/go-cli-package ]; then \
		echo "📥 Installing go-cli-package..."; \
		GOBIN="{{justfile_directory()}}/bin" "$(go env GOROOT)/bin/go" install github.com/imdevan/go-cli-package/cmd/go-cli-package@latest; \
	fi



# Build
# ================================================================================

build:
	go build -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}}
	@size=$(stat -c %s {{PACKAGE_BIN}} 2>/dev/null || stat -f %z {{PACKAGE_BIN}} 2>/dev/null); \
	echo "Build size: $(awk "BEGIN {printf \"%.2f MB\", $size/1048576}")"

build-run:
	go build -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}} && {{PACKAGE_BIN}}

watch:
	@rg --files | entr -r sh -c 'sleep 0.5; go build -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}}'

dev-build:
	go build -gcflags "all=-N -l" -ldflags "{{LDFLAGS}}" -o {{PACKAGE_BIN}} {{PACKAGE_CMD}}

# Install local build globally
install:
	install -m 0755 {{PACKAGE_BIN}} /usr/local/bin/{{PACKAGE}}

# Uninstall local build globally
uninstall:
	rm -f /usr/local/bin/{{PACKAGE}}

test:
	go test ./...

test-verbose:
	go test -v ./...

clean:
	rm -rf bin

# Documentation
# ================================================================================

# docs-init and docs-generate belong to the template demo: they rewrite
# docs/config.mjs, docs/sidebar.mjs and pages from internal/package/package.toml
# and cmd/, over the hand-written packdex pages. Nothing else runs them.
docs-init args="": _install-docs
	{{cli_docs}} init {{args}}

docs-generate args="":  _install-docs
	{{cli_docs}} generate {{args}}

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
	rm -rf docs/dist docs/.astro docs/node_modules docs/src/content/docs/api

# Package management
# ================================================================================

# Rename template based on internal/package/package.toml or pass --package 
sync args="": _install-pack
  {{cli_pack}} sync {{args}}

# Github tag management

tag-list: build _install-pack
	{{cli_pack}} tag list

tag version="": build _install-pack
	{{cli_pack}} tag create {{version}}

tag-delete version="": build _install-pack
	{{cli_pack}} tag delete {{version}}

# Github release (calls tag)

release version="": build _install-pack
	{{cli_pack}} release {{version}}

# Pipeline init

init-homebrew: build _install-pack
	{{cli_pack}} init homebrew

init-aur: build _install-pack
	{{cli_pack}} init aur

init: build _install-pack
	{{cli_pack}} init all

# Package updates

update-homebrew version="": build _install-pack
	{{cli_pack}} update homebrew {{version}}

update-aur version="": build _install-pack
	{{cli_pack}} update aur {{version}}

update version="": build _install-pack
	{{cli_pack}} update all {{version}}


# Publish

publish-homebrew version="": build
	{{cli_pack}} publish homebrew {{version}}

publish-aur version="": build
	{{cli_pack}} publish aur {{version}}

publish version="": build
	{{cli_pack}} publish all {{version}}



# Agent-friendly verification (see Makefile for pinned linter/coverage tooling)
# ================================================================================

check:
	make check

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

hooks-install:
	make hooks-install
