# Closing the gaps with packwiz: plan

Exact formats: [SPEC.md](SPEC.md). Status: fixes 1 to 3 are built; the rest is proposed. Based on running both tools on
one NeoForge 1.21.1 pack on 2026-12-30 (packwiz fork `ccaa6e0`) and reading both codebases.

**Base: PR #25** (`feat/check-mod-dependencies`, `e5cb6f4`), the last of the stack #22, #23, #25. Code and
SPEC references are to that commit. Start each fix from `main` once the stack is merged; until then,
stack on #25. The gaps below were run again on that commit and are all still there.

What the stack already gives this plan:

- Each jar's mods, nested mods and requirements are in the lock (`lock_version` 2), and `resolve.CheckMods`
  warns with `mod_missing` and `mod_version`. packwiz has nothing like it.
- `readCached` fills in imported entries from the download cache.
- `add` says what needs a new dependency and lists optional ones.

| # | Fix | Size | Needs |
|---|---|---|---|
| 1 | Import packwiz packs without a CurseForge key (done) | M | |
| 2 | Accept files for other Minecraft versions (done) | M | #25, decision A |
| 3 | Change the Minecraft version with a command (done) | M | #25; better after 2 |
| 4 | Recognise jars given to `add` | S | |
| 5 | Prove pairing and exports in practice | S | CurseForge key, launchers |

One pull request each. 1 and 4 do not depend on the other fixes.

## 1. Import without a CurseForge key

**Done.** The rules are in SPEC 6.5. Before, the import stopped at the first CurseForge file.

**Finding.** packwiz stores a SHA-1 for CurseForge files. In the test pack both of them (JEI and
MezzConfig) were on Modrinth under that same SHA-1, so that import could have been complete.

What differs from the first draft of this plan:

- **CurseForge zips still need a key.** They have no hashes, so nothing in them can be matched, and they do not
  say whether a file is a mod or a resource pack. The result would be a list of guesses that cannot be installed.
  Importing again once there is a key gives the right result.
- **`rm` had to change.** It failed while any other CurseForge entry was not locked. It now leaves them alone.
- **`CheckMods` stays quiet for both sides**, not only for the side of the unlocked entry. That is simpler, and the
  state is temporary.

## 2. Accept files for other Minecraft versions

**Done**, as `accept_minecraft` in the manifest. The rules are in SPEC 2.1 and 5.1. Before, a file had to be tagged
with the pack's exact version, while many mods that run on 1.21.1 are tagged only 1.21.

- It is per pack, not per entry, since dependencies have no entry of their own to set it on.
- The jar's own `minecraft` range is still checked against the pack's version, which packwiz does not do. A nearby
  file that wants another version of a mod in the pack gives `mod_version`.
- It adds no requests for entries that have an exact file.

What differs from the first draft of this plan:

- **Versions before 1.20.1 may be listed**, since 1.20 is what a 1.20.1 pack needs most.
- **The loader tags follow the pack's version.** Otherwise listing 1.20.1 would let Forge mods into a 1.21.1 pack.
- **`audit` does not list these files.** The user asked for them, and `audit --strict` would fail forever. `ls` shows
  them, and choosing one gives the warning `other_minecraft`.

## 3. Change the Minecraft version with a command

**Done**, as `update --minecraft` and `update --loader-version`. The rules are in SPEC 5.1. Before, the user edited two
fields and ran `install`, and had to remove by hand every entry without a file. `migrate` stays reserved for file
formats (SPEC 9).

- An entry that another one needs is not dropped quietly: the one that needs it is named as in the way. If only a
  jar asks for a dropped mod, that is a `mod_missing` warning, as after `rm`.
- Pins are never released by it.

What was added to the first draft of this plan:

- **All blockers appear in one run**, also those that only show once the first ones are out of the way.
- **Every jar that refuses the new version is named.** Resolution used to stop at the first one.

## 4. Recognise jars given to `add`

**Now.** `packdex add sodium.jar` makes a `local` entry even when the jar is on Modrinth. It then gets
no updates and is bundled in every export. Since #25 its jar requirements are checked, but nothing adds them:
the user is told what is missing and has to find it.

**Change.** `local` in `internal/app/add.go` first looks all given jars up together: SHA-512 on
Modrinth, then fingerprint on CurseForge with a key. A match becomes a normal platform entry, locked to
that exact file, and is not copied to `jars/`. Its platform dependencies are then added, and `needed_by` and the
optional suggestions work as for any other entry. No match, or a failed lookup, stays `local`, the latter
with a warning. `--source local` skips the lookup. `packdex add mods/*.jar` then does what packwiz
`detect` does, without deleting the originals.

**Done when** tests cover: match, no match, offline, a mixed list, and `--source local`.

## 5. Prove pairing and exports in practice

Not code gaps, but they decide whether packdex can be recommended over packwiz.

1. With a CurseForge key, run `scripts/paircheck -n 200`. Record the result here and in the README. If
   any size pairing is wrong, tighten SPEC 5.3 before anything else.
2. Import one exported pack in Prism, the Modrinth App and the CurseForge App, for 1.21.1 and 1.20.1.
   This also settles the unverified 1.20.1 loader ID.
3. Update the README limits with what was found.

## Decisions

**A. Format numbers.** Follow SPEC 9: manifest `format` 2 and `lock_version` 3, both in fix 2. Nothing is
released yet, but #25 raised the lock version in the same situation, and an exception now would leave locks
that say 2 with two meanings. The cost is small: the lock step is
empty, and format 1 manifests stay valid. SPEC 9 should then say that `packdex migrate` is needed only for
a format that cannot be read as it is.

If fix 2 is ready before the first release, users see one change of format, not two.

## Not planned

- **Other loaders.** NeoForge only is a deliberate limit.
- **Datapacks.** Minecraft has no pack-wide folder for them; one needs a loader mod with its own path.
  `files/common/` works meanwhile. Reconsider when someone asks.
- **Adding mods that only a jar asks for.** [PLAN-dependencies.md](PLAN-dependencies.md) D7 rules out guessing.
- **`serve`.** `install <git-url>` covers updating players and servers.
- **A built-in CurseForge key.** packwiz asks others not to reuse its key.
