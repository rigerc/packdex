# Quality checks from go-agentic-template, adapted to the larger CLI codebase.
GO ?= go
BIN := dist/packdex
LINTER_BIN := ./custom-gcl
COVERAGE_FILE := coverage.out
COVERAGE_MIN ?= 80
TEST_LOG := dist/test.log
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)
# Parallel jobs of `make check`, and the parallelism inside the two heavy ones,
# kept low enough not to overload a developer machine.
JOBS ?= 3
TEST_PROCS ?= 4
# Optional per-package test concurrency; empty keeps Go's GOMAXPROCS default.
TEST_PARALLEL ?=
TEST_PARALLEL_FLAG := $(if $(TEST_PARALLEL),-parallel $(TEST_PARALLEL),)
LINT_PROCS ?= 4
# Group the output of parallel jobs where make supports it (not macOS make 3.81).
SYNC := $(if $(filter output-sync,$(.FEATURES)),--output-sync=target)
FUZZTIME ?= 10s
# Finds committed credentials; .gitleaks.toml has the rules.
GITLEAKS := $(GO) run github.com/zricethezav/gitleaks/v8@v8.30.1
# Each of these packages needs COVERAGE_MIN on its own.
COVERED_PACKAGES := ./internal/app/... ./internal/cli/... ./internal/model/... \
	./internal/platform/... ./internal/catalog/... ./internal/manifest/... ./internal/lock/... \
	./internal/httpx/... ./internal/jar/... ./internal/fetch/... ./internal/license/... \
	./internal/loader/... ./internal/resolve/... ./internal/install/... ./internal/pkgio/... ./internal/userconfig/... \
	./internal/secrets/... ./internal/site/... ./internal/workspace/... \
	./internal/launcher ./internal/launcher/prism ./internal/launcher/pandora \
	./internal/launcher/cmdlauncher ./internal/gameopts ./internal/server/... ./internal/memory ./internal/sysmem
GO_DIRS := cmd internal scripts skills tests

.PHONY: check fix format format-check vet lint lint-custom test test-package test-coverage fuzz build run audit secrets secrets-staged secrets-selftest skill skill-check hooks-install clean

# The parts are independent. Tests run once: test-coverage is the race run.
check:
	@$(MAKE) --no-print-directory -j$(JOBS) $(SYNC) format-check vet lint-custom test-coverage build secrets skill-check

fix: format

format:
	@find $(GO_DIRS) -type f -name '*.go' -exec gofmt -w {} +

format-check:
	@unformatted="$$(find $(GO_DIRS) -type f -name '*.go' -exec gofmt -l {} +)"; \
	if [ -n "$$unformatted" ]; then \
	  printf 'Files need gofmt:\n%s\n' "$$unformatted"; exit 1; \
	fi

# Lint every package with the plugin-based anti-slop custom linter; go vet
# covers the whole project as well, and all tests run with -race. The live tag
# adds the live tests to vet and lint without running them.
$(LINTER_BIN): .custom-gcl.yml
	@command -v golangci-lint >/dev/null 2>&1 || { \
	  echo 'golangci-lint v2.15.0 is required for the custom linter'; exit 1; \
	}
	golangci-lint custom

vet:
	$(GO) vet -tags live ./...

lint-custom: $(LINTER_BIN)
	$(LINTER_BIN) run --concurrency $(LINT_PROCS) --build-tags live ./...

lint: vet lint-custom

test:
	$(GO) test -race ./...

# Fast feedback on one package without waiting for the repository-wide suite.
# This still uses the race detector and atomic coverage instrumentation; the
# full test-coverage target remains the required check and enforces the gate.
PKG ?=
PACKAGE_COVERAGE_FILE ?= dist/package-coverage.out
test-package:
	@test -n "$(PKG)" || { echo 'Set PKG to a Go package, e.g. ./internal/cli'; exit 2; }
	@mkdir -p dist
	$(GO) test -race $(TEST_PARALLEL_FLAG) -covermode=atomic -coverprofile=$(PACKAGE_COVERAGE_FILE) $(PKG)

test-coverage:
	@mkdir -p dist
	@echo '$(GO) test -race -covermode=atomic ./...'
	@$(GO) test -race -p $(TEST_PROCS) $(TEST_PARALLEL_FLAG) -covermode=atomic -coverprofile=$(COVERAGE_FILE) ./... >$(TEST_LOG) 2>&1; \
	  status=$$?; cat $(TEST_LOG); exit $$status
	@gated="$$($(GO) list $(COVERED_PACKAGES))" && \
	  awk -v min=$(COVERAGE_MIN) -v gated="$$gated" -f scripts/covergate.awk $(TEST_LOG)

fuzz:
	sh scripts/fuzz.sh $(FUZZTIME)

build:
	@mkdir -p dist
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/packdex

run:
	$(GO) run -ldflags '$(LDFLAGS)' ./cmd/packdex

audit:
	@command -v govulncheck >/dev/null 2>&1 || { \
	  echo 'govulncheck is required: https://go.dev/doc/tutorial/govulncheck'; exit 1; \
	}
	govulncheck ./...

# The history of this branch. Values are redacted.
secrets:
	$(GITLEAKS) git --redact --no-banner --verbose --log-opts=HEAD .

# What `git commit` is about to record.
secrets-staged:
	$(GITLEAKS) git --staged --redact --no-banner --verbose .

secrets-selftest:
	sh scripts/secrets-selftest.sh $(GITLEAKS)

# The agent skill in skills/packdex is generated from the --help text. `build`
# does not update it: `check` would then hide an outdated one. `skill` builds
# packdex itself; `skill-check` reuses the binary that `check` builds anyway.
skill:
	GO='$(GO)' sh scripts/skill.sh

skill-check: build
	GO='$(GO)' sh scripts/skill.sh --check $(BIN)

hooks-install:
	git config --local core.hooksPath .githooks

clean:
	rm -rf dist completions $(COVERAGE_FILE) $(LINTER_BIN)
