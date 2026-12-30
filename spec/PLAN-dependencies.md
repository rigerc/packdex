# Checking dependencies between mods: plan

Exact formats: [SPEC.md](SPEC.md). Where they differ, SPEC wins. Status: tasks 1 to 7 are done;
section 7 says what changed on the way. Researched 2026-12-30 against
packwiz `170b22d` and three working NeoForge 1.21.1 packs.

## 1. The problem

A pack can resolve, install and export without a complaint and still stop at NeoForge's "missing or
unsupported mods" screen. Dependencies come from what the platforms declare, but NeoForge goes by
what the jars declare, and the two differ:

1. **Ranges between mods are dropped.** `jar.Requirements` reads `create [6.0.7,)`, then
   `lockRequirements` (`internal/resolve/source.go`) keeps only `minecraft`, `neoforge` and `forge`.
2. **GitHub, URL and local jars have no dependencies at all.** `fromGitHub` and `fromFile` return
   `deps: nil`, so nothing says that such a jar needs another mod.
3. **A platform page can simply be incomplete.** Nothing compares it with the jar.
4. **New dependencies are listed without a reason.** `add` prints them, but not which mod asked, and
   optional ones are never mentioned.

packwiz has the first three too, so there is nothing to borrow.

A smaller problem on the same path: `identify` (`internal/resolve/deps.go`) asks ModDex for the other
platform's ID of every required dependency, also of those the pack already has under the ID it was
given. ModDex allows few requests, and a refusal makes the rest of the run fall back to the platforms.

## 2. What real packs show

A throwaway script read every jar in three packs that work, so nearly every warning on them would be
a false alarm:

| | Pack A | Pack B | Pack C |
|---|---|---|---|
| Jars | 371 | 332 | 297 |
| Required dependencies on other mods | 336 | 326 | 280 |
| of these, met only by a nested jar | 44 | 44 | 39 |
| Reported missing | 1 | 1 | 1 |
| Required, below the lower bound | 4 | 1 | 2 |

All ten reports were the script's own mistakes, and each gives a rule:

| Reported | Cause | Rule |
|---|---|---|
| `lambdynlights_runtime` missing | Nested in `META-INF/jars/`, named by `jarjar/metadata.json` | Follow the metadata, as `innerJars` already does |
| `flywheel` 1.0.4, `apollib` 1.1.6 too old | Several jars nest it; a newer copy was there | The highest nested version counts |
| `cbc_at` 0.1.4c below 0.1.4 | Letters in the version were ignored | Compare as Maven does |

With those rules, no required dependency is wrongly reported. **Optional** ones are different: Pack A
has five ranges on `jei` that its stand-in, TooManyRecipeViewers, does not meet, yet the pack works.
So version checks cover required dependencies only.

The script tested presence and lower bounds, not upper bounds. Task 3 repeats this with the real code.

## 3. Decisions

D1. **Warn, do not fail.** Jar metadata is often careless, and an error would block packs that work.
`audit --strict` is the way to fail on it, for example in CI. Reconsider after some use.

D2. **Store each jar's mods with their versions.** The version comes from `[[mods]] version`;
`${file.jarVersion}` is replaced by `Implementation-Version` from `META-INF/MANIFEST.MF`, as NeoForge
does (16 to 19 mods per pack use a placeholder). The platform's version label is not used.
Own and nested mods are kept apart, because `mod_ids` must stay the jar's own for duplicate checks.

D3. **The lock becomes `lock_version` 2.** SPEC section 9 asks for a new number when a field is added.
New optional entry fields, with names to settle in review:

- `mods`: mod ID to version, the jar's own. `""` when the version is unknown. Replaces `mod_ids`.
- `nested_mods`: the same for nested jars.
- `requirements`: any mod ID, each with its ranges and its side.

Version 1 is migrated in memory and written on the next change. Older packdex versions refuse the new
file with "upgrade packdex", so this ships as one release note, not in pieces.

D4. **Unknown is never reported as missing.** Entries from a version 1 lock have no nested mods. While
any entry that starts on the same side is unknown, a mod that is not found gives no warning, since it
could be nested there. `update` fills the fields in, from the download cache when the jar is there.

D5. **Count only what NeoForge would load.** Skip entries that start off, compare sides as
`duplicateModIDs` does, and honour a dependency's own `side`. Skip `minecraft`, `neoforge`, `forge`,
`java`, `javafml` and other built-in IDs. A mod named in the entry's `ignore_dependencies`, by mod ID or
by the key that provides it, is skipped too.

D6. **Only new problems are reported while editing.** `add`, `rm` and `update` warn about problems that
the old lock did not have, so a known one is not repeated each time. `audit` lists all of them.

D7. **No guessing which project provides a mod ID.** There is no reliable mapping, and a wrong guess
adds a stranger's jar to the pack. The warning names the mod ID and suggests `packdex search`.

D8. **`--force` changes nothing here**, since these are only warnings.

D9. **Match before asking ModDex.** A dependency whose own platform ID is already in the pack needs no
lookup; `incompatibilities` works this way already. Everything else is looked up as now, because the ID
is what finds a mod that came from the other platform, and what groups two parents that name one
project differently. `LookupBatch` cannot replace these lookups: ModDex leaves the platform IDs out of
batch answers.

## 4. Tasks

One pull request each, in this order.

| # | Task | Size | Needs | Done when |
|---|---|---|---|---|
| 1 | Jar reader: versions of own and nested mods, dependency side; one pass instead of opening the jar twice | M | | Placeholder, manifest fallback, highest nested copy and hostile archives are tested |
| 2 | Maven version comparison for mods, beside the loader's numeric one, which stays as it is | S | | Table tests for `0.1.4c`, `1.0.6b7`, `+1.21.1`, `-beta6`; fuzz target |
| 3 | The check itself: a pure function in `resolve` from entries to problems | M | 1, 2 | Every rule of section 2 and D4 and D5 has a test; no false alarm on the three packs |
| 4 | Lock version 2: fields, migration, schema, example, SPEC sections 3 and 9 | M | 1 | A version 1 lock loads unchanged; schema and validator agree |
| 5 | Warnings from `add`, `rm`, `update` and `install`; findings in `audit` | M | 3, 4 | Codes `mod_missing` and `mod_version` are in SPEC and docs; `audit --strict` fails on them |
| 6 | `add` says which entry needs each new dependency and lists optional ones not in the pack, in text and `--json` | S | | Works with `--dry-run`; optional ones are never added |
| 7 | Look up on ModDex only the dependencies that no entry has under their own platform ID (D9) | S | | A test counts lookups: none for a dependency already matched, one for a new one; the resolved locks, `ignore_dependencies` and pack version changes included, stay the same |

Tasks 6 and 7 stand alone and can go first. Tasks 1 to 3 change nothing a user sees. Task 5 is where the
value arrives. `install` checks a pack that is installed as locked, from the lock alone, like
`requirementWarnings` does now.

The output would look like this:

```
warning: my-addon needs the mod "create" [6.0.7,), but nothing in the pack provides it
warning: simulated-coasters needs the mod "flywheel" [1.0.6,), but the pack has 1.0.4 (in forgeweave)
```

## 5. Risks

- **False alarms on other packs.** Three packs of one Minecraft version is a small sample.
  Before task 5, run the check on 1.20.1 and 26.x packs as well.
- **Larger locks.** Nested mods add lines and merge conflicts. Task 4 should measure a 370-jar pack.
- **The first `update` after upgrading** may download jars that are no longer cached.

## 6. Left out

- Adding dependencies found only in a jar (D7).
- A confirmation prompt like packwiz's. `--dry-run` already shows the changes, and a prompt would get in
  the way of scripts.
- Quilt and Fabric substitutions: packdex is for NeoForge only.
- `incompatible` ranges in jars, 31 to 38 per pack. Worth doing later with the same data.
- Choosing an older file when the newest one does not fit. That needs a real solver; first see how
  often the warnings appear.

## 7. As built

- **No false alarms.** The real check, upper bounds included, reports nothing on the three packs of section 2.
  On an 89-jar 26.1.2 pack it reported one mod, correctly: its dependency had never been added. No 1.20.1
  pack was at hand, so that version is untested on a real pack.
- **D4 is stricter and cheaper.** With an unread jar, versions are not reported either, since that jar may nest a
  newer copy. Jars are read from the download cache by any command that resolves, and by `audit`;
  `update` downloads nothing extra.
- **Fabric jars.** Two of the three packs load some through Sinytra Connector. Their ID is read from
  `fabric.mod.json` and kept with `nested_mods`, so that they neither count as unread nor clash with the
  NeoForge build of the same mod. Jars nested in them are not read.
- **Loose jars.** Mod jars in `files/*/mods` are not in the lock, so they switch the check off; `audit` says so.
- **Owners.** Dependencies under an owner that is not a mod of the jar are skipped, as the loader does.
- **D9.** Entries with `ignore_dependencies` are still looked up, because an ignored key may be known by the other
  platform only.
- **Lock size.** For the 371-jar pack the lock grows by about half, from 273 to 407 KiB.
