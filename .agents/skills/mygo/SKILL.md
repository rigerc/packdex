---
name: mygo
description: Develop desktop and mobile apps with MyGo (github.com/egoist/mygo), the Go app framework with native GPU-drawn UI or a webview frontend with typed Go-TypeScript calls. Use this whenever the user wants to create, extend, debug, test, package or release a MyGo app, or when a project's go.mod requires github.com/egoist/mygo, its code imports mygo or mygo/ui, or it has a mygo.config.ts or mygo.json, even if the user only says "add a settings window" or "ship it". Also use it when someone wants a desktop app in Go and is considering MyGo.
---

# Developing apps with MyGo

A MyGo app is one Go binary. Each window shows either **native UI** (Go only, drawn by MyGo) or a **web page** (system webview) that calls Go through a generated TypeScript client. One app can mix both.

Written against MyGo v1.0.0-beta.20 (commit ab6b7bea). The API moves, so treat the version the app pins as the truth.

## Start every task here

1. Check for an existing app: `go.mod`, `mygo.config.ts` or `mygo.json`, and how its windows are made (`Content: ui.View(...)` is native, `URL:` is a web page). Follow what is there.
2. Locate the pinned source and docs: `go list -m -f '{{.Dir}}' github.com/egoist/mygo`. Read `docs/README.md` there for the index, and use `go doc github.com/egoist/mygo WindowOptions` (or `.../ui`) to confirm an API before using it.
3. Load the CLI's own guide when the task matches it. These match the app's version and go deeper than this skill:
   - changing or fixing an existing app, or upgrading MyGo: `go tool mygo skills get maintenance`
   - Swift, Kotlin, Rust or Zig code: `go tool mygo skills get native-modules`
   - driving the running app: `go tool mygo skills get automation`

If `go tool mygo` is unavailable (web projects), use `./node_modules/.bin/mygo` or `go run github.com/egoist/mygo/cmd/mygo`.

## Create a new app

| Choose | When | Needs |
|---|---|---|
| native UI | tools, settings, utilities, instant start, low memory, Go-only team | Go |
| web frontend | rich documents, existing web code, browser-only features | Go, Bun, system webview |

```sh
# Native UI
go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.20 init -template native my-app
cd my-app && go tool mygo dev

# Web frontend (TypeScript + Vite)
bunx mygo-cli init my-app        # or: npx mygo-cli init my-app
cd my-app && bun run dev
```

Use `bunx mygo-cli`, never `bunx mygo` outside a project: the npm package `mygo` is unrelated. Name the version explicitly (this one or a newer release): `@latest` can skip betas and pick an older 0.x API. MyGo needs Go 1.27.3 or later at this version. `mygo doctor` reports what a machine lacks.

## Rules that apply to every app

- **Lifecycle.** Set up before `mygo.App.Run()` (bind, listeners, menus). Make windows in `mygo.App.WhenReady`. Dialogs, clipboard, notifications, trays and the like panic if called before the app runs.
- **Threads.** MyGo functions are safe from any goroutine. Event listeners, menu clicks, shortcuts and native UI handlers run on the main thread, so put slow work (including blocking dialogs) in a goroutine. Bound methods already run on their own goroutines, concurrently, so guard shared state.
- **No cgo on desktop.** Don't add dependencies that need it. Build and test with `CGO_ENABLED=0`.
- **Data** belongs under `mygo.App.Path(mygo.PathUserData)`; small credentials in `mygo.Secrets`.
- **Platforms differ.** Check the platform notes in the docs for any desktop API, and say which platforms you could not verify.

## Read the reference for the task

| Task | Read |
|---|---|
| Views, signals, layout, styling, widgets, UI tests | `references/native-ui.md` |
| Bound services, events, channels, frontend loading, security | `references/web-frontend.md` |
| Windows, menus, dialogs, notifications, plugins, app tests | `references/desktop.md` |
| Configuration, builds, signing, updates, iOS and Android | `references/shipping.md` |

## Verify before reporting done

```sh
go tool mygo vet .                 # go vet plus native UI mistakes
CGO_ENABLED=0 go test ./...
bun run generate && bun run typecheck   # web frontends
go tool mygo build                 # or: bun run build
```

Tests run native views without a window, so write one for new UI behavior. They don't show how it looks or how the OS behaves: for that, run the app, or say that it was not checked.
