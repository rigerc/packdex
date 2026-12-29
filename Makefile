# Quality checks from go-agentic-template, adapted to the larger CLI codebase.
GO ?= go
BIN := dist/go-cli-template
LINTER_BIN := ./custom-gcl
COVERAGE_FILE := coverage.out
COVERAGE_MIN ?= 80
# The newly imported runtime packages have a strict coverage gate. The existing
# CLI/TUI packages retain their own tests without a retrospective coverage bar.
RUNTIME_PACKAGES := ./internal/runtimeconfig/... ./internal/logging/... ./internal/greeting/...

.PHONY: check fix format format-check lint test test-coverage build run audit hooks-install clean

check: format-check lint test-coverage build

fix: format

format:
	@find cmd internal -type f -name '*.go' -exec gofmt -w {} +

format-check:
	@unformatted="$$(find cmd internal -type f -name '*.go' -exec gofmt -l {} +)"; \
	if [ -n "$$unformatted" ]; then \
	  printf 'Files need gofmt:\n%s\n' "$$unformatted"; exit 1; \
	fi

# Lint every package with the plugin-based anti-slop custom linter; go vet
# covers the whole project as well, and all tests run with -race.
$(LINTER_BIN): .custom-gcl.yml
	@command -v golangci-lint >/dev/null 2>&1 || { \
	  echo 'golangci-lint v2.15.0 is required for the custom linter'; exit 1; \
	}
	golangci-lint custom

lint: $(LINTER_BIN)
	$(GO) vet ./...
	$(LINTER_BIN) run ./...

test:
	$(GO) test -race ./...

test-coverage:
	$(GO) test -race ./...
	$(GO) test -race -covermode=atomic -coverprofile=$(COVERAGE_FILE) $(RUNTIME_PACKAGES)
	@$(GO) tool cover -func=$(COVERAGE_FILE) | awk -v min=$(COVERAGE_MIN) \
	  '/^total:/ { gsub(/%/, "", $$3); printf "Runtime coverage: %.1f%% (minimum: %s%%)\n", $$3, min; found = 1; if ($$3 + 0 < min) exit 1 } \
	   END { if (!found) { print "No coverage total found" > "/dev/stderr"; exit 1 } }'

build:
	@mkdir -p dist
	$(GO) build -trimpath -o $(BIN) ./cmd/go-cli-template

run:
	$(GO) run ./cmd/go-cli-template

audit:
	@command -v govulncheck >/dev/null 2>&1 || { \
	  echo 'govulncheck is required: https://go.dev/doc/tutorial/govulncheck'; exit 1; \
	}
	govulncheck ./...

hooks-install:
	git config --local core.hooksPath .githooks

clean:
	rm -rf dist $(COVERAGE_FILE) $(LINTER_BIN)
