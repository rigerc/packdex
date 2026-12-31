# Web frontend

## Bound services

```go
type Note struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type Notes struct {
	mu    sync.Mutex
	items []Note
}

// Add creates a note.
func (n *Notes) Add(title string) (Note, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	note := Note{ID: int64(len(n.items) + 1), Title: title}
	n.items = append(n.items, note)
	return note, nil
}

// before App.Run
mygo.Bind(&Notes{})
```

```ts
import { Notes } from "./mygo"; // generated: never edit

const note = await Notes.add("Groceries");
```

- Every exported method is callable by the page, so keep the surface small and validate arguments.
- Methods may return nothing, a value, an error, or both. An error rejects the promise (`isCallError` from `mygo-runtime`).
- A first `context.Context` parameter is canceled when the page navigates or closes. `mygo.CallerWindow(ctx)` gives the calling window, for example as a dialog's `Parent`.
- Give struct fields `json` tags. `int64` above 2^53 needs `json:",string"`. `time.Time` arrives as a string, `[]byte` as base64.
- `mygo generate` (`bun run generate`) rewrites the client; `dev` and `build` do it for you. It runs `main` up to `App.Run`, so do migrations and other side effects in `WhenReady`.

## Pushing to the page

| Need | Use |
|---|---|
| notify any listener | package-level `var Progress = mygo.NewEvent[T]("progress")`; `Progress.Emit(win, v)` or `Broadcast(v)` |
| stream the answer of one call | a `*mygo.Channel[T]` parameter; `Send` fails once the page stops |
| stream from page to Go | a `*mygo.Source[T]` parameter |

In TypeScript: `events.progress.on(...)` (returns the unsubscribe function), and `new Channel<T>()` from `mygo-runtime`, passed to the call and iterated with `for await`.

`mygo.Intercept` adds middleware around every bound call (auth, logging).

## Loading the frontend

`URL: "/"` loads `devUrl` under `mygo dev`, and the embedded `frontendDist` in builds. The config's `devCommand` and `buildCommand` run the frontend tools, so any framework works.

- The origin differs between dev and build, so `localStorage` and IndexedDB don't carry over. Keep important data in Go.
- To avoid a white flash set `BackgroundColor: "light-dark(#fff, #111)"`, or create the window `Hidden` and `win.OnReadyToShow(win.Show)`.
- Custom schemes: package `github.com/egoist/mygo/protocol` (`protocol.Handle`), registered before the windows that use them.

## Security

Only the app's own pages (frontend, custom protocols, `file:`, `about:`, and localhost in development) can call Go. `PageOptions.TrustedOrigins` opens that to other origins: list exact origins, and avoid `"*"`. Render untrusted content without HTML injection, since script in a trusted page can call every bound method.

Full detail: `docs/bindings.md` and `docs/frontend.md` in the pinned module.
