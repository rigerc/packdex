# Desktop APIs

All of these work for both kinds of window. Signatures and platform limits: `docs/windows.md`, `docs/app.md`, `docs/menus.md`, `docs/native.md`.

## Windows

`mygo.NewWindow(mygo.WindowOptions{...})`: `Title`, `Width`, `Height`, `MinWidth`, `MinHeight`, `Parent`, `Modal`, `Frameless`, `AlwaysOnTop`, `Vibrancy`. Set `StateKey` to restore size and position. `win.OnClose` can refuse a close.

## Lifecycle

An app quits when its last window closes, unless `OnWindowAllClosed` has a listener. The macOS convention:

```go
mygo.App.OnWindowAllClosed(func() {
	if runtime.GOOS != "darwin" {
		mygo.App.Quit()
	}
})
mygo.App.OnActivate(func(hasVisibleWindows bool) {
	if !hasVisibleWindows {
		openMainWindow()
	}
})
```

For one instance, start `main` with `if !mygo.App.RequestSingleInstanceLock() { return }` and handle `OnSecondInstance`. Deep links: list `urlSchemes` in the config and register `mygo.App.OnOpenURL` before `Run`; on Windows and Linux this needs the single instance lock.

## Menus

```go
mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
	{Role: mygo.RoleAppMenu},
	{Label: "File", Submenu: []*mygo.MenuItem{
		{Label: "New", Accelerator: "CmdOrCtrl+N",
			Click: func(*mygo.MenuItem, *mygo.Window) { newDocument() }},
		mygo.Separator(),
		{Role: mygo.RoleClose},
	}},
	{Role: mygo.RoleEditMenu},
	{Role: mygo.RoleWindowMenu},
}))
```

Keep the Edit menu role so copy and paste shortcuts behave. Trays and context menus use the same items.

## System

| Need | API |
|---|---|
| file and message dialogs | `mygo.Dialog.Open` / `Save` / `Message` / `Error` (blocking; cancel returns empty) |
| notifications | `mygo.NewNotification(...).Show()` (packaged apps only on macOS; returns an error when denied) |
| clipboard | `mygo.Clipboard` |
| open URLs and files, trash | `mygo.Shell` (validate URLs that come from content) |
| secrets | `mygo.Secrets.Set` / `Get` / `Delete` (2560 bytes at most) |

Also covered in `docs/native.md`: displays, dark mode, power, network status, global shortcuts, file watching, media keys. Document-based apps (autosave, recovery, File menu) have `docs/documents.md`; use that instead of building it.

## Plugins

Official plugins live in `plugins/` (SQLite, fetch, WebSocket, watch, updater, terminal, glass, and others; index in `docs/plugins.md`). Web pages need both halves: `mygo.Use(sqlite.Plugin)` in Go and `@mygo-plugins/sqlite` from npm. Go and native UI code calls the Go package directly (`sqlite.Open`), without `Use`.

## Testing app code

Package `apptest` runs code against a fake desktop:

```go
func TestMain(m *testing.M) { os.Exit(apptest.Run(m)) }

func TestImport(t *testing.T) {
	apptest.Reset()
	apptest.AnswerOpen([]string{"a.txt"})
	importFiles() // your function that calls mygo.Dialog.Open
	if len(apptest.Dialogs()) != 1 {
		t.Fatal("no dialog shown")
	}
}
```

Unanswered dialogs are canceled.
