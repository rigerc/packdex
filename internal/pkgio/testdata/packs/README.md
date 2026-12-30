# Real packs from Modrinth

Recorded on 2026-12-30 for `TestImportRealPacks` and `TestImportRealFabricPack`.
All four packs have a permissive license.

| Folder | Version | License | Covers |
| --- | --- | --- | --- |
| [`forgepony`](https://modrinth.com/modpack/forgepony) | `VjLpEoKG` | CC0-1.0 | every kind of `env`, an optional mod |
| [`rapid_optimization`](https://modrinth.com/modpack/rapid_optimization) | `otyn6lua` | MIT | no `env`, a resource pack, jars with Chinese names |
| [`create-infinite-skyblock`](https://modrinth.com/modpack/create-infinite-skyblock) | `baaL5tMt` | MIT | Minecraft 1.20.1, `global_packs/`, a file Modrinth does not know by hash, macOS junk |
| [`optimizationn`](https://modrinth.com/modpack/optimizationn) | `Anqashxk` | MIT | a Fabric pack, which is rejected |

- `modrinth.index.json`: from the `.mrpack`, unchanged except for LF line endings.
- `overrides.txt`: the paths of all other files in the `.mrpack`. Their content
  is not stored; the test makes some up.
- `versions.json`: the versions `POST /version_files` returns for the SHA-512
  hashes in the index, cut down to the fields the client reads.
- `projects.json`: what `GET /projects` returns for those versions, cut down too.
- `packdex.golden.toml`: the imported manifest. Run the tests with
  `UPDATE_GOLDEN=1` after an intended change and review the difference.
