---
title: greet
description: Demonstrate validated runtime settings and structured logging
---

> This page is about `go-cli-template`, the template demo in this repository. It is not part of packdex.

Emit a greeting through the agentic starter's testable application boundary.

## Usage

```bash
go-cli-template greet
go-cli-template greet Ada
APP_ENV=production go-cli-template greet Ada
```

This command accepts zero or one positional argument (defaults to `world`).
It respects `APP_ENV=development|test|production` and
`LOG_LEVEL=debug|info|warn|error`, as documented in `sample.env`.
Development logs are text, and test/production logs are JSON. Its output is a
structured log event rather than a bare greeting; at `LOG_LEVEL=warn` or
`error`, the informational greeting is intentionally suppressed.

The original TOML configuration used by the interactive CLI is independent
of these runtime environment variables.

## Source

See `cmd/go-cli-template/greet.go`, `internal/runtimeconfig/`,
`internal/logging/`, and `internal/greeting/`.
