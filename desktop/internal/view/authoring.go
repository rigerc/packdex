package view

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/rigerc/packdex/internal/app"
	"github.com/rigerc/packdex/internal/model"

	"github.com/rigerc/packdex/desktop/internal/tasks"
	"github.com/rigerc/packdex/desktop/internal/view/kit"
)

// authoring is what the content screen of one pack needs to change it: the
// dialogs, and the tasks they start. Every change shows its effect first where
// internal/app can tell it (a dry run of add, a check of update and of new
// versions), and is then made by a task of the pack, so that two changes of one
// pack never run together.
type authoring struct {
	a   *App
	dir string

	// entry finds an entry of the pack that the screen lists.
	entry       func(key string) (app.ListEntry, bool)
	entries     func() []app.ListEntry
	afterRemove func([]string)

	addOpen      *ui.Signal[bool]
	updateOpen   *ui.Signal[bool]
	updateKeys   *ui.Signal[string] // NUL-joined keys; empty updates the whole pack
	versionsOpen *ui.Signal[bool]
	settingsOpen *ui.Signal[bool]
	removeOpen   *ui.Signal[bool]
	removeKeys   *ui.Signal[string] // NUL-joined keys of entries to confirm removing
	editKey      *ui.Signal[string] // the entry whose settings are edited; "" when none
	dismissed    *ui.Signal[int64]  // the task whose line was dismissed
}

func (a *App) newAuthoring(dir string, entry func(string) (app.ListEntry, bool)) *authoring {
	return &authoring{
		a: a, dir: dir, entry: entry,
		addOpen: ui.NewSignal(false), updateOpen: ui.NewSignal(false), updateKeys: ui.NewSignal(""),
		versionsOpen: ui.NewSignal(false), settingsOpen: ui.NewSignal(false),
		removeOpen: ui.NewSignal(false), removeKeys: ui.NewSignal(""), editKey: ui.NewSignal(""), dismissed: ui.NewSignal(int64(0)),
	}
}

func (au *authoring) name() string {
	if p, ok := au.a.packByDir(au.dir); ok {
		return p.DisplayName()
	}
	return filepath.Base(au.dir)
}

// dialogs makes the dialogs. They only open when a button asks.
func (au *authoring) dialogs() {
	au.addDialog()
	au.updateDialog()
	au.versionsDialog()
	au.settingsDialog()
	au.removeDialog()
	au.editDialog()
}

// ready reports whether the engine and the tasks that a change needs are there.
func (au *authoring) ready() bool { return au.a.Engine != nil && au.a.Tasks != nil }

// overview is what the library knows of the pack.
func (au *authoring) overview() app.OverviewResult {
	p, _ := au.a.packByDir(au.dir)
	return p.Overview
}

// run starts a task of the pack that changes it, and has the library read the
// pack again once the task may have changed it. A change that saved its files
// and failed after them still needs a refresh, so a partial two-phase task does
// not leave the screen stale.
func (au *authoring) run(kind tasks.Kind, work func(ctx context.Context, task *tasks.Task) (tasks.Result, error)) {
	if !au.ready() {
		return
	}
	a, dir := au.a, au.dir
	a.problem.Set(kit.Problem{})
	a.Tasks.Submit(kind, dir, au.name(), func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		res, err := work(ctx, task)
		for _, c := range res.Changes {
			task.Log(kit.ChangeLine(c))
		}
		mutated := kind.ChangesPack()
		if mutated {
			a.refreshPack(dir)
		}
		if err != nil {
			return res, err
		}
		if mutated && res.Install {
			task.Log("Installing changes to the game folder")
			ires, warnings, ierr := a.Engine.Install(ctx, dir, app.InstallRequest{Side: model.SideClient, Progress: task.Progress()})
			logWarnings(task, warnings)
			a.refreshPack(dir)
			if ierr != nil {
				task.SetMessage(res.Summary)
				return res, fmt.Errorf("pack files changed, but install failed: %w", ierr)
			}
			if len(ires.Actions) > 0 {
				task.Log(fmt.Sprintf("Installed %d file changes", len(ires.Actions)))
			} else {
				task.Log("Game folder already up to date")
			}
			res.Summary = strings.TrimSpace(res.Summary + "; installed")
		}
		task.SetMessage(res.Summary)
		return res, nil
	})
}

func logWarnings(task *tasks.Task, warnings []model.Warning) {
	for _, w := range warnings {
		task.Log("warning: " + w.Message)
	}
}

func (au *authoring) submitAdd(refs []string, typ model.Type) {
	au.run(tasks.KindAdd, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		task.Log("Adding " + strings.Join(refs, ", "))
		res, warnings, err := au.a.Engine.Add(ctx, au.dir, app.AddOptions{Refs: refs, Type: typ, Force: true})
		logWarnings(task, warnings)
		if err != nil {
			return tasks.Result{}, err
		}
		return tasks.Result{Changes: res.Changes, Summary: kit.Summary(res.Changes), Install: len(res.Changes) > 0}, nil
	})
}

func (au *authoring) submitRemove(keys []string) {
	au.run(tasks.KindRemove, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		task.Log("Removing " + strings.Join(keys, ", "))
		res, warnings, err := au.a.Engine.Remove(ctx, au.dir, keys)
		logWarnings(task, warnings)
		if err != nil {
			return tasks.Result{}, err
		}
		for _, k := range res.Kept {
			task.Log(fmt.Sprintf("%s stays: %s needs it", k.Key, strings.Join(k.NeededBy, ", ")))
		}
		return tasks.Result{Changes: res.Changes, Summary: kit.Summary(res.Changes), Install: len(res.Changes) > 0}, nil
	})
}

func (au *authoring) submitUpdate(keys []string) {
	au.run(tasks.KindUpdate, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		task.Log("Updating " + orAll(keys))
		res, warnings, err := au.a.Engine.Update(ctx, au.dir, keys, false, false)
		logWarnings(task, warnings)
		for _, sk := range res.Skipped {
			task.Log(sk.Key + " stays: " + sk.Reason)
		}
		if err != nil {
			return tasks.Result{}, err
		}
		return tasks.Result{Changes: res.Changes, Summary: kit.Summary(res.Changes), Install: len(res.Changes) > 0}, nil
	})
}

func (au *authoring) submitVersions(q app.VersionsRequest) {
	q.WorkDir, q.Check = au.dir, false
	au.run(tasks.KindVersions, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		task.Log("Moving the pack to the new versions")
		res, warnings, err := au.a.Engine.UpdateVersions(ctx, q)
		logWarnings(task, warnings)
		if err != nil {
			return tasks.Result{}, err
		}
		summary := kit.Summary(res.Changes)
		if len(res.Dropped) > 0 {
			summary += "; dropped " + strings.Join(res.Dropped, ", ")
		}
		return tasks.Result{Changes: res.Changes, Summary: summary, Install: len(res.Changes) > 0 || len(res.Dropped) > 0}, nil
	})
}

func (au *authoring) submitPin(key string, unpin bool) {
	au.run(tasks.KindPin, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		res, warnings, err := au.a.Engine.Pin(ctx, au.dir, key, "", unpin)
		logWarnings(task, warnings)
		if err != nil {
			return tasks.Result{}, err
		}
		summary := key + " is held at " + res.Version
		if unpin {
			summary = key + " can be updated again"
		}
		return tasks.Result{Changes: res.Changes, Summary: summary, Install: true}, nil
	})
}

func (au *authoring) submitPair(key string) {
	au.run(tasks.KindPair, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		task.Log("Looking for " + key + " on the other platform")
		res, warnings, err := au.a.Engine.Pair(ctx, au.dir, key, "")
		logWarnings(task, warnings)
		if err != nil {
			return tasks.Result{}, err
		}
		summary := "pairing of " + key + " unchanged"
		changed := false
		for _, p := range res.Entries {
			summary = fmt.Sprintf("%s: pairing %s", p.Key, p.To)
			changed = changed || p.From != p.To
		}
		return tasks.Result{Summary: summary, Install: changed}, nil
	})
}

func (au *authoring) submitEditEntry(q app.EditEntryRequest) {
	q.WorkDir = au.dir
	au.run(tasks.KindEdit, func(ctx context.Context, task *tasks.Task) (tasks.Result, error) {
		res, warnings, err := au.a.Engine.EditEntry(ctx, q)
		logWarnings(task, warnings)
		if err != nil {
			return tasks.Result{}, err
		}
		summary := "settings of " + q.Key + " saved"
		if !res.Changed {
			summary = "settings of " + q.Key + " were as they are"
		}
		return tasks.Result{Changes: res.Changes, Summary: summary, Install: res.Changed}, nil
	})
}

func (au *authoring) submitEditPack(q app.EditPackRequest) {
	q.WorkDir = au.dir
	au.run(tasks.KindEdit, func(_ context.Context, _ *tasks.Task) (tasks.Result, error) {
		res, err := au.a.Engine.EditPack(q)
		if err != nil {
			return tasks.Result{}, err
		}
		summary := "pack settings saved"
		if !res.Changed {
			summary = "pack settings were as they are"
		}
		return tasks.Result{Summary: summary}, nil
	})
}

func orAll(keys []string) string {
	if len(keys) == 0 {
		return "all entries"
	}
	return strings.Join(keys, ", ")
}

// latestChange is the newest task of the pack that changes it.
func (au *authoring) latestChange() (tasks.View, bool) {
	if au.a.Tasks == nil {
		return tasks.View{}, false
	}
	dir := filepath.Clean(au.dir)
	for _, v := range au.a.Tasks.Snapshots() {
		if v.PackDir == dir && v.Kind.ChangesPack() {
			return v, true
		}
	}
	return tasks.View{}, false
}

// taskStrip says what the last change of the pack is doing or did.
func (au *authoring) taskStrip() {
	rev := au.a.TaskRev
	ui.Dynamic(func() {
		if rev != nil {
			_ = rev.Get()
		}
		v, ok := au.latestChange()
		if !ok || v.ID == au.dismissed.Get() {
			return
		}
		dismiss := func() { au.dismissed.Set(v.ID) }
		ui.Row().Style(s.Width(s.Fill), s.Padding(10, 16, 0, 16), s.Gap(8), s.Align(s.Center), s.Shrink(0)).Children(func() {
			switch v.Status {
			case tasks.StatusWaiting, tasks.StatusRunning:
				ui.Text(v.Kind.Label()+": "+v.Message).Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
				ui.Button("Cancel").OnClick(func() { au.a.Tasks.Cancel(v.ID) })
			case tasks.StatusFailed:
				p := kit.Problem{Message: v.Kind.Label() + " failed: " + v.Err, Hint: v.Hint, Entries: strings.Join(v.Entries, "\n")}
				kit.ErrorBlock(func() kit.Problem { return p }, func() { ui.Button("Dismiss").OnClick(dismiss) })
			case tasks.StatusCancelled:
				ui.Text(v.Kind.Label()+" cancelled").Style(s.Width(s.Fill), s.TextColor(s.Palette.TextMuted))
				ui.Button("Dismiss").OnClick(dismiss)
			default:
				ui.Text(v.Kind.Label()+": "+valueOr(v.Result.Summary, "done")).Style(s.Width(s.Fill), s.TextColor(s.Palette.Success))
				ui.Button("Dismiss").OnClick(dismiss)
			}
		})
	})
}

func valueOr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

// pinnable reports whether the entry can be held at a version: single files
// are always exact, and an entry the lock lacks has no version yet.
func pinnable(e app.ListEntry) bool {
	return e.Locked && e.Source != model.URL && e.Source != model.Local
}

func splitKeys(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\x00")
}

func joinKeys(keys []string) string { return strings.Join(keys, "\x00") }

// updateEntry asks about updating one entry, or the whole pack for "".
func (au *authoring) updateEntry(key string) {
	if key == "" {
		au.updateKeys.Set("")
	} else {
		au.updateKeys.Set(key)
	}
	au.updateOpen.Set(true)
}

// updateEntries asks about updating selected entries.
func (au *authoring) updateEntries(keys []string) {
	if len(keys) == 0 {
		return
	}
	au.updateKeys.Set(joinKeys(keys))
	au.updateOpen.Set(true)
}

// editable reports whether the entry has settings of its own, and can be taken
// out. What is only a dependency has none in packdex.toml.
func editable(e app.ListEntry) bool { return !e.Dependency }

// entryActions are the buttons of the details of one entry. What is done less
// often is in the menu, which the row of the entry has too.
func (au *authoring) entryActions(e app.ListEntry) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true)).Children(func() {
		if e.Locked {
			ui.Button("Update…").OnClick(func() { au.updateEntry(e.Key) })
		}
		if editable(e) {
			ui.Button("Edit…").OnClick(func() { au.editKey.Set(e.Key) })
		}
		ui.Button("").Label("More for this entry").Tooltip("More").Children(func() { ui.Icon(kit.IconMore) }).
			Menu(func(m *ui.Menu) { au.entryItems(m, e) })
	})
	if e.Dependency {
		ui.Text("Only a dependency: remove what needs it, or pin it to keep it.").Style(kit.Size(kit.Caption), kit.Muted)
	}
}

// entryItems are all that can be done with an entry.
func (au *authoring) entryItems(m *ui.Menu, e app.ListEntry) {
	if e.Locked {
		m.Item("Update…").OnClick(func() { au.updateEntry(e.Key) })
	}
	if editable(e) {
		m.Item("Edit…").OnClick(func() { au.editKey.Set(e.Key) })
	}
	if pinnable(e) {
		if e.Pin != "" {
			m.Item("Unpin").OnClick(func() { au.submitPin(e.Key, true) })
		} else {
			m.Item("Pin to this version").OnClick(func() { au.submitPin(e.Key, false) })
		}
	}
	if e.Locked && (e.Source == model.Modrinth || e.Source == model.CurseForge) {
		m.Item("Pair with the other platform").OnClick(func() { au.submitPair(e.Key) })
	}
	if editable(e) {
		m.Separator()
		m.Item("Remove…").Danger().OnClick(func() { au.askRemove([]string{e.Key}) })
	}
}

// nameOf is the name of an entry as the list has it, or its key when it is not
// there.
func (au *authoring) nameOf(key string) string {
	if e, ok := au.entry(key); ok {
		return entryName(e)
	}
	return key
}

func (au *authoring) askRemove(keys []string) {
	if len(keys) == 0 {
		return
	}
	au.removeKeys.Set(strings.Join(keys, "\x00"))
	au.removeOpen.Set(true)
}

// removeDialog asks before it takes entries out.
func (au *authoring) removeDialog() {
	ui.Dialog(au.removeOpen, func(panel ui.Element) {
		panel.Style(s.Width(440))
		keys := splitKeys(au.removeKeys.Peek())
		ui.Column().Style(s.Gap(12)).Children(func() {
			kit.DialogTitle(removeTitle(au.nameOf, keys))
			ui.Text(removeBody(keys)).Style(s.TextColor(s.Palette.TextMuted))
			if len(keys) > 1 {
				ui.Text(strings.Join(mapNames(au.nameOf, keys), ", ")).Style(kit.Size(kit.Caption), s.TextColor(s.Palette.TextMuted))
			}
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() { au.removeOpen.Set(false) })
				kit.DangerButton(removeButton(keys)).OnClick(func() {
					toRemove := splitKeys(au.removeKeys.Peek())
					au.removeOpen.Set(false)
					if au.afterRemove != nil {
						au.afterRemove(toRemove)
					}
					au.submitRemove(toRemove)
				})
			})
		})
	})
}

func removeTitle(nameOf func(string) string, keys []string) string {
	if len(keys) == 1 {
		return "Remove " + nameOf(keys[0]) + "?"
	}
	return fmt.Sprintf("Remove %d entries?", len(keys))
}

func removeBody(keys []string) string {
	if len(keys) == 1 {
		return "It leaves packdex.toml and removes it from the game folder after confirmation, with the dependencies that nothing else needs."
	}
	return "They leave packdex.toml and are removed from the game folder after confirmation, with the dependencies that nothing else needs."
}

func removeButton(keys []string) string {
	if len(keys) == 1 {
		return "Remove"
	}
	return fmt.Sprintf("Remove %d", len(keys))
}

func mapNames(nameOf func(string) string, keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, nameOf(k))
	}
	return out
}

// The choices of the settings of an entry, and the settings they stand for.
var (
	sideChoices    = []string{"as detected", "both", "client", "server"}
	channelChoices = []string{"as the pack says", "release", "beta", "alpha"}
)

func sideChoice(side model.Side) string {
	if side == "" {
		return sideChoices[0]
	}
	return string(side)
}

// sideChoiceLabel is a choice of a side as the user reads it.
func sideChoiceLabel(choice string) string {
	if side := sideOfChoice(choice); side != "" {
		return sideLabel(side)
	}
	return sentence(choice)
}

// sentence is text with a capital first letter.
func sentence(text string) string {
	r, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(r)) + text[size:]
}

func channelChoice(c model.Channel) string {
	if c == "" {
		return channelChoices[0]
	}
	return string(c)
}

func sideOfChoice(choice string) model.Side {
	if choice == sideChoices[0] {
		return ""
	}
	return model.Side(choice)
}

func channelOfChoice(choice string) model.Channel {
	if choice == channelChoices[0] {
		return ""
	}
	return model.Channel(choice)
}

// editRequest is what changes an entry from how it is to how the dialog has it.
// It names a field only when it differs, so that a field that is left alone
// stays as the file has it.
func editRequest(e app.ListEntry, side, channel string, optional bool) (app.EditEntryRequest, bool) {
	q := app.EditEntryRequest{Key: e.Key}
	if want := sideOfChoice(side); want != e.Side {
		q.Side = &want
	}
	if optional != e.Optional {
		q.Optional = &optional
	}
	if want := channelOfChoice(channel); want != e.Channel {
		q.Channel = &want
	}
	return q, q.Side != nil || q.Optional != nil || q.Channel != nil
}

// editDialog edits the side, optional and channel of an entry.
func (au *authoring) editDialog() {
	ui.DialogFor(au.editKey, func(key string, panel ui.Element) {
		panel.Style(s.Width(440))
		e, _ := au.entry(key)
		side := ui.NewSignal(sideChoice(e.Side))
		channel := ui.NewSignal(channelChoice(e.Channel))
		optional := ui.NewSignal(e.Optional)
		ui.Column().Style(s.Gap(12)).Children(func() {
			kit.DialogTitle("Settings of " + au.nameOf(key))
			kit.Field("Side", "Where it is installed. Detected from the file unless it is set here.", nil, func() {
				ui.SelectNamed(side, sideChoices, sideChoiceLabel)
			})
			kit.Field("Release channel", "Beta and alpha files are chosen only when it says so. A new channel looks for a file again.", nil, func() {
				ui.SelectNamed(channel, channelChoices, sentence)
			})
			ui.Checkbox(optional, "Optional: players can switch it off")
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() { au.editKey.Set("") })
				ui.PrimaryButton("Save").OnClick(func() {
					q, changed := editRequest(e, side.Get(), channel.Get(), optional.Get())
					au.editKey.Set("")
					if changed {
						au.submitEditEntry(q)
					}
				})
			})
		})
	})
}

// settingsDialog edits the name, version and summary of the pack.
func (au *authoring) settingsDialog() {
	ui.Dialog(au.settingsOpen, func(panel ui.Element) {
		panel.Style(s.Width(480))
		ov := au.overview()
		name, version, summary := ui.NewSignal(ov.Name), ui.NewSignal(ov.Version), ui.NewSignal(ov.Summary)
		problem := ui.NewSignal("")
		save := func() {
			q, msg := packRequest(ov, name.Get(), version.Get(), summary.Get())
			if msg != "" {
				problem.Set(msg)
				return
			}
			au.settingsOpen.Set(false)
			if q.Name != nil || q.Version != nil || q.Summary != nil {
				au.submitEditPack(q)
			}
		}
		ui.Column().Style(s.Gap(12)).Children(func() {
			kit.DialogTitle("Pack settings")
			ui.Field("Name", func() { ui.TextInput(name).OnSubmit(save).AutoFocus() })
			ui.Field("Version", func() { ui.TextInput(version).OnSubmit(save) })
			ui.Field("Summary", func() { ui.TextInput(summary).OnSubmit(save).Placeholder("A line about the pack") })
			ui.Show(func() bool { return problem.Get() != "" }, func() {
				ui.Text(problem.Get).Style(s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").OnClick(func() { au.settingsOpen.Set(false) })
				ui.PrimaryButton("Save").OnClick(save)
			})
		})
	})
}

// packRequest is what changes the pack from how it is to how the dialog has it,
// or what is wrong with the dialog's values.
func packRequest(ov app.OverviewResult, name, version, summary string) (app.EditPackRequest, string) {
	name, version, summary = strings.TrimSpace(name), strings.TrimSpace(version), strings.TrimSpace(summary)
	var q app.EditPackRequest
	switch {
	case name == "" || len([]rune(name)) > 100:
		return q, "The name takes 1 to 100 characters."
	case version == "" || len([]rune(version)) > 64:
		return q, "The version takes 1 to 64 characters."
	case len([]rune(summary)) > 256:
		return q, "The summary takes up to 256 characters."
	}
	if name != ov.Name {
		q.Name = &name
	}
	if version != ov.Version {
		q.Version = &version
	}
	if summary != ov.Summary {
		q.Summary = &summary
	}
	return q, ""
}

// typeOfChoice maps what the type selector shows to the entry type.
func typeOfChoice(choice string) model.Type {
	switch choice {
	case "resourcepacks":
		return model.TypeResourcePack
	case "shaders":
		return model.TypeShader
	default:
		return model.TypeMod
	}
}

var addTypes = []string{"mods", "resourcepacks", "shaders"}

// sortedKeys is the keys of a set in a fixed order.
func sortedKeys(set *ui.Set[string]) []string {
	keys := set.Keys()
	slices.Sort(keys)
	return keys
}

// room is a height that follows the window: what is left of it once the part of
// a dialog that does not scale has its share, kept between least and most. Made
// while a view is made.
func room(taken, least, most float32) func() float32 {
	size := ui.Current().Size()
	return func() float32 { return min(most, max(least, size.Get().Height-taken)) }
}
