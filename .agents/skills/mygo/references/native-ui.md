# Native UI

Packages: `github.com/egoist/mygo/ui` and `github.com/egoist/mygo/style` (imported as `s`).

## The model

A view **runs once**, when its window opens, and its elements last as long as the window. It is not redrawn every frame. Code from before 1.0 (a `*ui.Context` parameter, `if button.Clicked()`) is wrong now; `mygo migrate-ui` converts it.

```go
type app struct{ count *ui.Signal[int] }

func (a *app) view() {
	ui.Column().Style(s.Padding(16), s.Gap(8)).Children(func() {
		ui.Textf("%d", a.count)
		ui.PrimaryButton("Add").OnClick(func() {
			a.count.Update(func(n int) int { return n + 1 })
		})
	})
}

a := &app{count: ui.NewSignal(0)}
mygo.NewWindow(mygo.WindowOptions{Title: "Counter", Content: ui.View(a.view)})
```

A component is a plain function that makes elements into the current parent.

## State

| Need | Use |
|---|---|
| comparable value | `ui.NewSignal(v)`: `Get`, `Set`, `Update`, `Peek` |
| slice, map | `ui.NewSignalFunc(v, equal)`; set a copy when `equal` compares contents |
| derived value | `ui.NewMemo(fn)` |
| struct or records replaced wholesale | `ui.NewStore(v)` with `ui.ForStore` |
| value fetched off the main thread | `ui.NewAsync(source, fetch)` inside `ui.Loading` / `ui.Errored` |

State shared by windows or outliving a component goes in the app's model, made outside the view.

## Binding, the usual source of bugs

A read in the view body happens once. Hand the property a signal or a function.

```go
ui.Text(fmt.Sprintf("%d items", count.Get())) // wrong: never changes
ui.Textf("%d items", count)                   // follows count
```

The same goes for structure: a plain `if` or `for` decides once. Use `ui.Show(cond, then, otherwise)`, `ui.For(items, key, row)` with stable keys such as IDs, or a small `ui.Dynamic`. For long collections use `ui.List`, `ui.Table`, `ui.Tree` or `ui.GridView`.

Never create elements in a handler or goroutine (it panics): change a signal and let `Show` or `For` make them.

## Goroutines

Signals belong to the main thread. Never read or write one from a goroutine.

```go
c := ui.Current()      // take before starting the goroutine
q := query.Get()       // read before too
go func() {
	got := search(q)
	c.Post(func() { results.Set(got) })
}()
```

## Layout and style

Flexbox in device-independent pixels. `ui.Row`, `ui.Column`, `ui.Box`, `ui.Spacer`, `ui.ScrollView`.

```go
var card = s.Of(s.Padding(16), s.Gap(8), s.Radius(10),
	s.BorderWidth(1), s.BorderColor(s.Palette.Border))
```

`s.Fill` takes the parent's size, `s.Grow(1)` the remaining space. Later attributes win, and `0` means zero. Prefer `s.Palette` colors so dark mode works. States are attributes (`s.Hover`, `s.Focused`, `s.Disabled`); `s.When(cond, attrs...)` toggles a bundle.

## Widgets

Widgets that edit take the signal: `ui.TextInput(name)`, `ui.Checkbox(done, "Done")`, `ui.Slider(volume, 0, 1)`. Also available: select, combobox, dialog, popover, toast, tabs, sidebar, split view, code editor, Markdown, charts and more. **Check `docs/ui/<widget>.md` in the pinned module before writing your own** or guessing a signature. Keep built-in widgets where possible for keyboard and screen reader support, and give unlabeled controls `.Label(...)`.

## Tests

```go
func TestView(t *testing.T) {
	a := &app{count: ui.NewSignal(0)}
	tt := ui.NewTester(a.view, 480, 360)
	if err := tt.Click("Add"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("1") {
		t.Errorf("texts %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once: %v", u)
	}
}
```

Elements are found by text or `Label`. Also: `tt.Type`, `tt.Key`, `tt.Focus`, `tt.ScrollIntoView`, `tt.SetDark`, and `tt.Advance` for time (don't sleep). `Click` fails on covered or off-screen elements; scroll to them first.
