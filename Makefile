# Quality checks from go-agentic-template, adapted to the larger CLI codebase.
GO ?= go
BIN := dist/packdex
LINTER_BIN := ./custom-gcl
COVERAGE_FILE := coverage.out
COVERAGE_MIN ?= 80
TEST_LOG := dist/test.log
# RACE_OPTIONS is passed as GORACE to race-instrumented test runs. The race
# runtime's default atexit_sleep_ms is 1000ms; 100ms retains a short window for
# background goroutines while avoiding most per-process exit overhead. The
# controlled fake-Java subprocesses use 0ms (see loaderTestEnv) because their
# lifecycle is deterministic. race-selftest checks that race reports still fail.
RACE_OPTIONS ?= atexit_sleep_ms=100
# The caller's GORACE is kept; for an option set in both, the last one wins.
# GORACE is not part of Go's test cache key: after changing either, run with
# GOFLAGS=-count=1, as CI does.
RACE_ENV = $(strip $(GORACE) $(RACE_OPTIONS))
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)
# Parallelism. JOBS is the outer `make check` fan-out (default 3). TEST_PROCS is
# `go test -p` inside the race+coverage run (default 4). LINT_PROCS is
# `golangci-lint --concurrency` (default 4). Override per run, e.g.
#   make check JOBS=3 TEST_PROCS=6 LINT_PROCS=3
JOBS ?= 3
TEST_PROCS ?= 4
LINT_PROCS ?= 4
# Group the output of parallel jobs where make supports it (not macOS make 3.81).
SYNC := $(if $(filter output-sync,$(.FEATURES)),--output-sync=target)
# Fuzz duration per target (used by `make fuzz` and CI).
FUZZTIME ?= 10s
# Finds committed credentials; .gitleaks.toml has the rules.
GITLEAKS := $(GO) run github.com/zricethezav/gitleaks/v8@v8.30.1
# `make check` scans the branch history for secrets by default. CI sets this to 0
# for the quality job because a dedicated secrets job already runs the selftest
# and the full-history scan (fetch-depth: 0) — same guarantee, no duplicate work.
CHECK_SECRETS ?= 1
CHECK_SECRET_TARGET := $(if $(filter 1,$(CHECK_SECRETS)),secrets,)
# Each of these packages needs COVERAGE_MIN on its own.
COVERED_PACKAGES := ./internal/app/... ./internal/cli/... ./internal/model/... \
	./internal/platform/... ./internal/catalog/... ./internal/manifest/... ./internal/lock/... \
	./internal/httpx/... ./internal/jar/... ./internal/fetch/... ./internal/license/... \
	./internal/loader/... ./internal/resolve/... ./internal/install/... ./internal/pkgio/... ./internal/userconfig/... \
	./internal/secrets/... ./internal/site/... ./internal/workspace/... \
	./internal/launcher ./internal/launcher/prism ./internal/launcher/pandora \
	./internal/launcher/cmdlauncher ./internal/gameopts ./internal/server/... ./internal/memory ./internal/sysmem
GO_DIRS := cmd internal scripts skills tests

.PHONY: check check-fast fix format format-check vet lint lint-custom test test-coverage fuzz build run audit secrets secrets-staged secrets-selftest race-selftest skill skill-check hooks-install clean

# The parts are independent. Tests run once: test-coverage is the race run.
# Set CHECK_SECRETS=0 when a dedicated secrets job already covers the scan.
check:
	@$(MAKE) --no-print-directory -j$(JOBS) $(SYNC) format-check vet lint-custom test-coverage build $(CHECK_SECRET_TARGET) skill-check race-selftest

# Fast local feedback. NOT a substitute for `make check`: no lint, no race, no
# coverage gate, no build, no secrets scan, no skill check.
check-fast: format-check
	$(GO) vet ./...
	$(GO) test ./...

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
	GORACE='$(RACE_ENV)' $(GO) test -race ./...

test-coverage:
	@mkdir -p dist
	@echo '$(GO) test -race -covermode=atomic ./...'
	@GORACE='$(RACE_ENV)' $(GO) test -race -p $(TEST_PROCS) -covermode=atomic -coverprofile=$(COVERAGE_FILE) ./... >$(TEST_LOG) 2>&1; \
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

# Verifies ordinary concurrent race detection remains enabled under RACE_OPTIONS.
# It does not prove that races first occurring during the exit grace period are caught.
race-selftest:
	sh scripts/race-selftest.sh '$(RACE_ENV)'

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
