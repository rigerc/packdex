# Patterns

Starting points in MyGo native UI. Imports: `ui` and `s "github.com/egoist/mygo/style"`. Check signatures against the project's MyGo version.

## Contents
Tokens, Header and empty state, Library with list and detail, Loading and errors, Settings, Destructive and reversible actions

## Tokens

Keep them in one package so screens agree.

```go
const (
	Tight  = 4
	Near   = 8
	Group  = 16
	Region = 24
)

// Size is a font size relative to the theme's, following the user's text size.
func Size(rem float32) s.Attr {
	c := ui.Current()
	return s.FontSize(func() float32 { return c.Theme().Rem(rem) })
}

func Title(text string) ui.Element {
	return ui.Text(text).Style(Size(1.5), s.FontWeight(s.Semibold)).Role(ui.RoleHeading)
}

var Muted = s.TextColor(s.Palette.TextMuted)
```

Call `Size` and `Title` only while making a view. Reading `c.Theme()` directly in a view body reads it once, which is why the size is a function.

## Header and empty state

```go
func Header(title string, actions func()) {
	ui.Row().Style(s.Padding(Group), s.Gap(Near), s.Align(s.Center)).Children(func() {
		Title(title)
		ui.Spacer()
		actions()
	})
}

func EmptyState(title, explain, action string, do func()) {
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
		s.Gap(Near), s.Padding(Region)).Children(func() {
		Title(title)
		ui.Text(explain).Style(Muted, s.MaxWidth(360), s.TextAlign(s.Center))
		ui.PrimaryButton(action).OnClick(do)
	})
}
```

Don't give the header a primary button while the empty state shows the same action.

## Library with list and detail

```go
ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
	ui.Sidebar(a.section, func() {
		ui.SidebarSection("Library", nil, func() {
			ui.SidebarItem("all", nil, "All notes")
		})
	}).Label("Library").Style(s.Width(220))
	ui.Split(a.listWidth, a.list, a.detail).Style(s.Grow(1), s.Height(s.Fill))
})
```

`a.listWidth` is a `*ui.Signal[float32]` in the app model, so it survives the view being remade. `a.detail` shows a quiet "Select a note" when nothing is selected.

## Loading and errors

```go
ui.Errored(func(err error, retry func()) {
	ui.Column().Style(s.Padding(Group), s.Gap(Near)).Children(func() {
		ui.Text("Couldn't load your notes.").Style(s.TextColor(s.Palette.Danger))
		ui.Text(err.Error()).Style(Muted, Size(0.9))
		ui.Button("Try again").OnClick(retry)
	})
}, func() {
	ui.Loading(func() {
		ui.Spinner().Label("Loading notes")
	}, func() {
		notes := ui.NewAsync[struct{}, []Note](nil,
			func(ctx context.Context, _ struct{}) ([]Note, error) {
				return loadNotes(ctx)
			})
		ui.For(notes.Get, func(n Note) string { return n.ID }, noteRow)
	})
})
```

An empty result is not an error: wrap the list in `ui.Show` with an `EmptyState` as the other branch. For long lists use `ui.List` or `ui.Table`.

## Settings

```go
ui.Form(func() {
	ui.Field("Name", func() { ui.TextInput(name) })
	ui.Field("Export folder", func() { ui.TextInput(dir) }).
		Description("New exports are saved here.").
		Error(dirError)
}).Style(s.MaxWidth(520), s.Padding(Group))
```

Apply simple preferences as they change. Use Save and Cancel only when fields must be valid together. Show field errors on the field.

## Destructive and reversible actions

```go
// Reversible: act, then offer Undo.
c := ui.Current()
ui.Button("Archive").OnClick(func() {
	archive(id)
	c.ToastAction("Note archived", "Undo", func() { unarchive(id) })
})

// Irreversible: ask, naming the thing.
ui.AlertDialog(asking, "Delete this note?", "You can't undo this.",
	ui.AlertButton{Label: "Cancel"},
	ui.AlertButton{Label: "Delete note", Destructive: true, OnClick: deleteNote},
)
```
