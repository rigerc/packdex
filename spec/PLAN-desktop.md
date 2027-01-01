# Desktop app: plan

Status: agreed on 2026-12-31, steps 1–6 and 8 are built. packdex becomes a launcher itself, plays offline without
sign-in, and Linux and NeoForge come first. Researched against packdex `bd307bc`, mcl `c277694` and
MyGo 1.0.0-beta.20. Once built, [SPEC.md](SPEC.md) wins where it differs.

A desktop app to work on several packs side by side and to play them, with no other launcher installed. It has two parts:

- **The launcher**, in `internal/`: it gets Minecraft, the loader and Java, and starts the game. `packdex play` gets it
  too.
- **The app**, in `desktop/`: a second front end on `internal/app`, next to the command line. Both read and write the same
  pack folders, and either can be used without the other.

## 1. Decisions

D1. **Native UI with MyGo 1.0.** Go only, no web view and no JavaScript. It builds without cgo for Linux, macOS and
Windows.

D2. **It calls `internal/app` directly.** It does not run the `packdex` program or parse `--json`. A rule about packs that
the app needs goes into `internal/app`, where the command line gets it too.

D3. **Its own Go module, in `desktop/`.** The path `github.com/rigerc/packdex/desktop` lets it import `internal/`, with a
`replace` to `../`. The `go.mod` of the command line stays as it is, so `go install …/cmd/packdex@<ref>`, which workspace
CI uses, never sees MyGo.

D4. **packdex is a launcher.** It downloads and starts the game itself. This replaces "no launcher or sign-in of our
own" in [PLAN.md](PLAN.md) section 6 for the launcher; there is still no sign-in. Section 4 has the design. Prism,
Pandora and cmd-launcher stay as they are for packs linked to one.

D5. **The files stay the truth.** The app has no database of packs. It remembers which folders to show and how the window
looked, and reads everything else from the pack. Edits by hand, by Git, by a coding agent or by `packdex` show up on their
own.

D6. **Every change shows its effect first**, where `internal/app` can tell it: `DryRun` of add and install, `Check` of
update and of new versions. Changing several packs is one task per pack, each with its own result.

D7. **Offline means two things, and both hold.** No account: the player only chooses a name. No network: a pack that was
played or prepared once starts without a connection.

D8. **Linux first**, on x86-64. The code keeps the other systems building, but only Linux is tested and packaged.

D9. **MyGo is pinned to an exact version** and raised in a change of its own. 1.0 is still in beta: five of the seven
releases from beta.14 to beta.20 list breaking changes, most of them small.

## 2. What mcl teaches

[mcl](https://github.com/Lingwcy/mcl) is a Minecraft launcher in Go and MyGo, MIT licensed, about 82,000 lines with
17,500 of tests. It is a full launcher: it signs in, installs the game and loaders, and starts Java.

| mcl does | For packdex |
|---|---|
| Layers: `core` without UI, `app` services, `storage`, `ui` | Same idea. packdex already has the first three |
| UI gets a struct of functions for each area (`ConnectLibrary`, `ConnectAssets`) and never sees a service | Take: it makes views testable with fakes |
| `runTask` and `background`: work on a goroutine, result back on the window's thread, cancelled with the app | Take the shape; MyGo 1.0's `ui.NewAsync` covers reads |
| Progress is limited to one update in 100 ms; bursts of log lines and tasks are merged | Take |
| Tasks page with durable tasks: pause, resume after a restart, a list of files | Take the page. Leave out durability: installs are transactions and downloads are cached, so running one again only fetches the files still missing |
| Instance list at the left, content of one instance at the right, one play button | Take. A pack is where mcl has an instance |
| Market page with filters, first choosing an instance | Take as "Add mods", with several packs as the target |
| Turns mods on and off by file | Leave out. In packdex a mod is an entry of the manifest |
| Offline account: a name of 3 to 16 characters, with the UUID the game derives from it | Take. It is the only kind here |
| Microsoft sign-in | Leave out |
| Starts Java itself and follows the process, its output and its crash reports | Take, but simpler: without a sign-in there is no token to hide |
| Code for old versions: Java 8, unpacked native libraries, old assets, old Forge | Not needed. packdex starts at Minecraft 1.20.1 and has no Forge |
| Runs NeoForge's install steps in its own code | Leave out. NeoForge's own installer does them (section 4) |
| Home page with wallpapers, server browser | Leave out |
| `main.go` wires everything in one function of over 400 lines | Avoid: one file for each area from the start |

mcl uses MyGo 0.7.4, which rebuilds the view for each frame. MyGo 1.0 runs a view once and follows signals. So mcl's
views cannot be copied, only its structure and its decisions. Its releases cover macOS and Windows, not Linux.

## 3. What a user can do

```
┌ All packs          ┌ Skyblock Plus            Lock is current  [Update…] [Play ▾]
│ Mods across packs  │ Minecraft 1.21.1 · NeoForge 21.1.219 · 96 mods
│ MY-WORKSPACE     + │ Content  Configs  Checks  Test server  Export  Pack settings
│  Skyblock Plus   2 │ ┌ filter ┐ Mods│Resource packs│Shaders      [Add mods…] │ Create
│  Cozy Farms        │ Name            Version   Side    From        Notes      │ 6.0.10
│  Performance Base  │ AppleSkin       3.0.9     both    Modrinth               │ [Update] [Pin]
│ OTHER FOLDERS      │ Create          6.0.10    both    Modrinth    update     │ Side, channel
│  Vanilla Tweaks    │ …                                                        │ Other packs
│ Activity         1 ├───────────────────────────────────────────────────────────
└ Settings           └ Cozy Farms  Downloading 41 of 96 files ▓▓▓░░░        [Stop]
```

| Screen | What it does | Functions of `internal/app` |
|---|---|---|
| All packs | Every known pack with versions, state and when it was last played. Play, New, Import, Check for updates | `Overview` (new), `Update` with check, `Play` |
| Mods across packs | One row per project, one column per pack. Marks versions that differ between packs with the same Minecraft version and loader. Add, update or remove in the chosen packs | locks of all packs; then `Add`, `Update`, `Remove` for each |
| Content | Entries, with details beside them: why it is there, pin, pair, update, remove | `List`, `Info`, `Why`, `Pin`, `Pair`, `Remove` |
| Add mods | Search, several choices, one or more packs, preview of what changes | `Search`, `Add` with `DryRun`, `AddMissing` |
| Update | List of changes to accept, or new Minecraft and loader versions with what is in the way | `Update`, `UpdateVersions` |
| Configs | Files that differ in the game folder; copy them into the pack | `Capture` |
| Checks | Audit findings, missing mods, memory estimate, changes since a Git ref | `Audit`, `Memory`, `Diff` |
| Test server | Start, console, stop, crash reasons. Asks for the EULA with its link, "no" as the default | `RunServer` |
| Export | A target, a check first, then the file; also the web page | `Export`, `Site` |
| Pack settings | Name, version, summary, Java and memory | `EditPack` (new), `JavaSet` |
| Game | Opens while a pack is prepared or runs: steps, log, Stop, and the reasons after a crash | `Play`, `GameStatus` (new) |
| Activity | Running and finished tasks with their messages and errors | the app's own |
| Settings | Player name, Java, disk use of the game files, credentials, catalog, folders | `ConfigList`, `ConfigSet` |

Play is one click for every pack; there is nothing to link or create. The first time ever it asks for a player name.
While the game runs the button says Stop. The menu beside it has: play in a world, prepare for offline, open the game
folder, and the linked launcher if the pack has one.

Rules for all screens:

- An error shows its message, its hint and its entries. Hints name `packdex` commands today, so the app maps the codes
  it can act on to a button: `lock_stale` to Install, `key_missing` to Settings, `mod_missing` to Add missing. Other
  hints are shown as they are.
- Ratings show "Reviews from ModDex" with the link, as on the command line.
- Credentials are only ever shown as set or not set.
- Smallest window 860 × 560. Below about 1040 wide the details open over the table instead of beside it.
- Everything works from the keyboard; Ctrl+K (Cmd+K) opens a palette with packs and commands.

## 4. The launcher

A new package `internal/game`, used by `app.Play`. Nothing in it knows the desktop app.

### 4.1 Where things are

| What | Where | Why |
|---|---|---|
| Game folder of a pack: mods, configs, worlds, logs | `run/client` in the pack, or the folder in `local.toml` | It is where `install` puts the client today, `init` keeps it out of Git, and `capture` reads it |
| Minecraft, libraries, assets, loaders, Java | `$XDG_DATA_HOME/packdex/game`, else `~/.local/share/packdex/game` | Shared by all packs. Not the cache folder: clearing a cache must not break offline play |
| Player name | `player_name` in `config.toml` | The command line uses it too |

Minecraft 1.21.1 takes about 950 MB there, nearly all of it assets. Versions share what they have in common.

### 4.2 What Play does

1. Update the lock if it is stale, and install the client side, as `play` does now.
2. Read Mojang's data for the version, checked against its SHA-1 and then kept.
3. Get the client, libraries and assets that are missing, checked against Mojang's SHA-1. They go straight into the shared
   folder: through `internal/fetch` they would be on the disk twice, and Mojang gives no SHA-512.
4. Get the loader:
   - **Fabric, Quilt:** the profile from their servers, then its libraries. Quilt's profile has no hashes, so they are read
     from the `.sha1` files beside the libraries.
   - **NeoForge:** run its official installer with `--install-client` (`--installClient` for 1.20.1), as `run server` does
     for the server. It needs a `launcher_profiles.json` to exist. The client jar also has to exist under the name of the
     profile: NeoForge fails to start with the plain one.
5. Find Java with `FindJava`. Without the exact version, download Eclipse Adoptium's Temurin JRE of that major:
   one archive with a published SHA-256, unpacked into `java/` in the shared game folder and reused without a
   network. For the game a newer Java is not accepted silently, since mods break on it. A download that cannot
   reach Adoptium names the Java version, the connection it needs and `java_paths`.
6. Check for missing mods, as `play` does now. In the code this sits directly after the install, before the
   game is prepared, so that a pack with a missing mod does not download anything of the game.
7. Build the command from the version's and the loader's arguments, with the memory and flags of SPEC 2.4 and 2.5.
8. Start Java directly, without a shell and without packdex's credentials in its environment.

A finished step leaves a mark, so a second start only compares hashes of what changed. The mark also
skips `installer.Fetch`, which asks the network for a checksum even when it has the file. Steps 2 to 5 take a lock on the
shared folder, so one pack prepares at a time; the others wait and say so. NeoForge's installer runs in a folder of its
own and its files are moved in afterwards, since it rewrites files that other builds share.

### 4.3 Playing offline

- **Without an account:** the game gets the name, the UUID it derives itself for offline players
  (`OfflinePlayer:<name>`), and `0` as the token. No request to Microsoft is made by packdex.
- **Without a network:** if all marks are there, Play makes no request. With a stale lock or missing files it stops before
  changing anything and names what needs a connection. "Prepare for offline" runs steps 1 to 6 without starting.
- **What does not work:** servers that check accounts, which most public ones do, Realms, and the player's own skin.
  Single player and servers with `online-mode=false` are for offline players. Worlds opened to the LAN have to be tried.
  The app says this where the name is entered.
- **Changing the name** changes the UUID, so servers see a new player. The app warns when a name is replaced.
- **Licence:** Minecraft has to be bought, and this is not a way around that. packdex cannot check it without a sign-in.
  The first start shows Minecraft's EULA with its link and asks for a yes, as `run server` does, and the README says it.

### 4.4 The running game

- Its output goes to a file, not through a pipe, so the game goes on when packdex is closed. The app follows the file.
- The process ID and start time are written to `run/client/.packdex/`, and how the game ended when packdex still runs
  then. `GameStatus` reads them, and the crash report of that game with its reasons, so the app and the command line
  both know what runs, also after a restart; it works before the game was first played. `StopGame` stops a running game
  with the same 10 s grace as `play`. While it runs, installing into that folder is refused.
- `packdex play` waits for the game to end, as with cmd-launcher.
- After a crash the reasons come from the crash report, with the reader that `run server` has.

### 4.5 Which launcher `play` uses

`--launcher <name>` if given, with `packdex` for this one; else the linked instance, as today; else packdex's own. So
nothing changes for packs that are linked. A name that is not the link is a usage error, and the flags of packdex's own
launcher (`--player`, `--accept-eula`, `--prepare`, `--detach`) are refused with another launcher. For a pack without a
link that packdex cannot start yet, `play` still asks for an instance to link, or fails without prompts.
`launcher link` and `launcher create` stay for people who want an account or their own launcher.

### 4.6 Test server for offline players

A test server checks accounts unless the pack's `server.properties` says otherwise, so an offline player cannot join it.
`run server --offline` sets `online-mode=false` together with `server-ip=127.0.0.1`, and never one without the other.
The app uses it for "Play on the test server", which starts both and joins with the game's own `--quickPlayMultiplayer`.

## 5. Other changes to packdex

`internal/app` was made for one command in one process. These changes are needed, in this order. Each is a small change
that keeps the command line's behaviour.

| # | Change | Why |
|---|---|---|
| E1 | Split `NewDeps`: a `Session` with the HTTP clients, and `Session.Deps(cfg)` for each operation | See below |
| E2 | `Progress` gives an event (stage, text, done, total, bytes) instead of text; `fetch` reports each file | There is only "fetching 96 files" now. The numbers are for one batch of downloads; a command can have several, so the bar starts again |
| E3 | `Overview(dir)`: name, versions, counts, lock state, linked instance. Local reads only | Nothing returns the name of a pack; `List` has entries alone |
| E4 | `EditEntry` (side, optional, channel) and `EditPack` (name, version, summary), with the comment-safe editor | `add` says "edit packdex.toml" for these today. A command for it can follow. Built in `internal/app/editentry.go` and `manifest.SetPack`; only the app uses them so far. A side or optional leaves the lock alone, a channel resolves the entry again |
| E5 | Move finding Java, running installers and reading crash reports out of `internal/server` | `internal/game` needs the same code |
| E6 | Icon, downloads and an offset in `Search` | The platforms give icons and downloads; the result drops them. Built: `SearchHit` has `icon_url` and `downloads`, and `SearchOptions.Offset` asks for the next results by fetching offset plus limit and dropping the first ones, so it reaches as far as one request does (50 to 100) |

**E1 in detail.** One `Deps` for the life of the app is wrong, and one per task is wrong too:

- It is not safe to share. Its `found` map is written without a lock. Eight parallel `List` calls from a workspace folder
  make the race detector fail; from a pack folder they pass.
- Its Modrinth and CurseForge clients remember every answer until the process ends, so an app left open would never see a
  new version. A CurseForge block and a ModDex outage also last until the end.
- The request limits (280 a minute for Modrinth, 120 for CurseForge) are counted in the HTTP client. A new `Deps` for each
  task starts a new count, and several packs updating together could pass the limit.

So the counters are shared and the memory is not. The app always gives the pack's own folder, never the workspace.

## 6. Structure

```
desktop/
  main.go            start, single instance, window, quit
  mygo.json          name, identifier, icon
  internal/engine/   what views may ask for: small interfaces, and their real version on internal/app
  internal/library/  known folders, found packs, watching them; library.json
  internal/tasks/    queue, one writer per pack, progress, cancel, log
  internal/view/     one file per screen; no I/O
  internal/view/kit/ the few shared parts: state dot, error panel, change list
```

- **Folders.** The user adds a workspace or a single pack. Packs of a workspace are found with `workspace.Packs`, as in
  SPEC 8.2. The list is in `library.json` in the app's own data folder, with
  the choice of cards or a table. It cannot go in `config.toml`, where the command
  line refuses unknown fields. This does not conflict with 8.2, which rules out such a list inside a workspace.
- **Watching.** `mygo.WatchFiles` on each `packs/` and pack folder is a signal to read `Overview` again.
- **Tasks.** One task at a time may change a pack; others wait and say so. Different packs run in parallel, three at most.
  Between processes the existing guards hold: `Save` refuses when a file changed on disk, and a game folder has its lock.
- **Quitting** with tasks running asks first, then cancels them and waits up to 25 seconds for them to end. A test
  server gets `stop` and up to 30 seconds. A game keeps running.
- **Desktop services:** native dialogs for folders and files, a notification when a long task ends in the background, one
  running instance, light and dark from the system. Credentials stay in packdex's keyring entries, not `mygo.Secrets`, so
  that the command line shares them.
- **Widgets.** `Sidebar`, `Table`, `Split`, `Tabs`, `Form`, `Dialog`, `ui/command` and `markdown` cover every screen.
  The server console and the game log are a `List` that follows its end, for the server with an input line. The terminal
  plugin is not needed.

## 7. Steps

Each step ends in something usable. Size as in [IMPLEMENTATION.md](IMPLEMENTATION.md).

| # | Step | Needs | Size | Done when |
|---|---|---|---|---|
| 1 | E1, E2, E5 | | M | Command line tests are unchanged; parallel use passes with `-race` |
| 2 | Launcher for NeoForge, in `packdex play` | 1 | L | A pack on 1.20.1 and on 1.21.1 starts on Linux with a new data folder, and again with the network off |
| 3 | Download of Java, `GameStatus`, crash reasons | 2 | M | The same on the newest version, on a computer without Java; a crash names its mod |
| 4 | Module `desktop/`, window, `make check-desktop`, CI job | | S | It opens on Linux and is built for all three systems |
| 5 | Library, E3: folders, All packs, Content and details, reading only | 1, 4 | M | A workspace of 10 packs with 200 mods each opens without a visible wait, and an edit by hand shows up |
| 6 | Activity and Play in the app: tasks, player name, Game screen | 3, 5 | M | Two packs prepare at once, one is stopped, the other is played, and a closed app finds it still running |
| 7 | Launcher for Fabric and Quilt | 3 | S | Both start as in step 2 |
| 8 | Authoring: add, remove, update, pin, pair, new versions, E4, E6 | 6 | L | A full update cycle without the command line |
| 9 | Several packs: Mods across packs, add and update in many | 8 | M | One mod is added to three packs, one of which fails, and the result says which |
| 10 | New pack, import, export, configs, checks, test server with 4.6 | 6 | L | The screens of section 3 are all there |
| 11 | Linux packages, docs, screenshots | 10 | M | An archive, `.deb` and `.rpm` are built and installed once each; nothing is published |

Steps 1 to 3 are useful by themselves: `packdex play` then works for NeoForge packs without another launcher. They come
first because they are the largest unknown, and can be tested without a window. After step 6 the app is a launcher for
several packs, after step 9 it does what this plan is for. Stop and look at it after 3, 6 and 9.

NeoForge comes first because it is packdex's default loader. Until step 7, `play` for a Fabric or Quilt pack without a linked
launcher says that packdex cannot start it yet and names `launcher link`. `internal/game` gets the loader's part through a
small interface from the start, so step 7 adds to it and changes nothing.

**Step 8, as built.** The content screen of a pack has "Add mods…", "Update all…", "New versions…" and "Pack settings…", and
its details have Update, Pin or Unpin, Pair, Edit and Remove. Each change shows its effect first (a dry run of add, a
check of update and of new versions) and is then one task of the pack, so it follows the rules of section 6. The dialogs
call the engine, never `internal/app`. What it leaves for later:

- Search results show no icons. They would need their own fetch, limited to the platforms' hosts and in size, and decoded
  off the main thread (section 8); `icon_url` is there for it.
- The buttons for `lock_stale` (Install), `key_missing` (Settings) and `mod_missing` (Add missing) are not there: the app
  has no Settings screen yet, and Add missing asks which provider to take.
- "Pack settings" has the name, version and summary. Java and memory (`JavaSet`) come with the Checks screens of step 10.
- Changing one pack at a time: several packs at once is step 9.

**Checks.** The Makefile's `./...` stops at the module border, so `make check-desktop` runs format, vet, lint, race
tests, `mygo vet` and a build in `desktop/`, and becomes part of `make check`. Views are tested without a window with
`ui.NewTester` and a fake engine, at the default and the smallest size. The engine is tested against the same fake
servers as `internal/app`. The launcher is tested with fake servers and a fake Java, and by hand or in the live tests
with the real game on a virtual display, as in section 10. Native dialogs, notifications and the real window have to be
tried by hand on each system.

**Rules to change.** `AGENTS.md`: the purpose, the structure and the environment (GTK 4.6 on Linux). SPEC: 4.4 for the
new launcher and what `play` picks, 4.5 for `--offline`, 7.2 for `player_name` and the data folder, and a short section
on `library.json`. The rule in 4.4 against offline-name options is about other launchers and stays. `README.md` says
that packdex does not download Minecraft; that changes in step 2.

## 8. Risks

| Risk | Answer |
|---|---|
| MyGo 1.0 changes or stalls | Pinned version; only `view` and `main.go` import it, apart from watching. Everything of value is in `internal/app` |
| The MyGo skills in this repository describe beta.4 | Read the docs in the module copy that `go.mod` names |
| Two ways to change a pack drift apart | D2, and E4 adds to `internal/app` first |
| Mojang or a loader changes its files or arguments | Unknown placeholders and rules are an error that names them, never a guess. The live tests read the newest versions |
| NeoForge's installer changes | It is pinned by the loader version and checked by hash, so existing packs keep working. The error shows its last lines |
| Graphics on Linux: Wayland, X11, drivers | The session's own settings are passed on unchanged. A choice per pack only if someone needs it |
| Offline play is taken for piracy | No sign-in is faked, no server check is avoided, the licence note of 4.3, and no wording that suggests otherwise |
| Mod icons and descriptions come from strangers | Icons only from the platforms' hosts, with a size limit, decoded off the main thread; no remote images in descriptions |
| Unsigned packages are blocked on macOS and warned about on Windows | Not now: Linux first (D8) |
| The open license question (IMPLEMENTATION 0.2) | Unchanged: it blocks a public release of both |

## 9. Still open

Nothing. Settled on 2026-12-31: MyGo 1.0 beta, pinned; the launcher first, in the command line, and then the app; NeoForge
before Fabric and Quilt.

## 10. What was tried

A throwaway copy of the repository, not kept in Git:

- A module at `desktop/` with a `replace` imports `internal/app` and `internal/workspace`, builds with `CGO_ENABLED=0` for
  Linux, macOS (arm64) and Windows (amd64), and leaves the root `go.mod` unchanged.
- The Linux program is 14.3 MB stripped. The command line is 18.3 MB built the same way.
- Four mock-ups with invented data were drawn by `ui.NewTester`. In the first one the details covered the table at
  860 × 560, hence the rule in section 3.
- The race of section 5 was reproduced with a test.

The launcher, with a script of about 60 lines and the steps of 4.2, on Linux x86-64. Each was started as an offline
player in a network namespace without any connection, on a virtual display with software graphics, without mods:

| Minecraft | Java | Loader | Reached the first screen |
|---|---|---|---|
| 1.20.1 | 17 | NeoForge 47.1.106 | Yes |
| 1.21.1 | 21 | Fabric 0.17.3, Quilt 0.29.2, NeoForge 21.1.219 | Yes, all three |
| 26.4.1 | 25 | Fabric 0.20.1, NeoForge 26.4.1.9-beta | Yes, both |

- NeoForge's installer took 15 seconds for 1.21.1. It does not need Mojang's launcher, only the file named in 4.2.
- No native library has to be unpacked in any of them.
- Minecraft 26.4.1 uses SDL and follows `SDL_VIDEODRIVER` and the Wayland session. It failed on the X11 test display until
  both were set for X11.
- Mojang publishes no native libraries for Linux on ARM, hence x86-64 only in D8.
- Java 25 came from Adoptium and matched its published SHA-256.
- `packdex play` downloaded Temurin 25 (62 MB) itself into a fresh shared folder, then started Minecraft 26.4.1 with
  NeoForge 26.4.1.9-beta to the first screen offline, in a network namespace with every system Java hidden.
- A real NeoForge 1.21.1 loading-failure report named the suspected mod `jei`.
- The `desktop/` MyGo 1.0 app opened its 1100 × 720 window under Xvfb on Linux, took a second launch
  without opening another window, and `go tool mygo vet` was clean. It builds for all three systems
  without cgo.

Not tried: native dialogs, notifications, `mygo build` packages, a real desktop session (the window ran
under Xvfb), the game with real graphics, in a world, or joining a server with a pack's mods.
