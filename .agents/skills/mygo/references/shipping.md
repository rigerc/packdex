# Shipping

Read `docs/configuration.md`, `docs/distribution.md`, `docs/updates.md`, `docs/github-actions.md` and `docs/mobile/` before changing release setup.

## Configuration

`mygo.config.ts` or `mygo.json`, never both. Core fields: `name`, `identifier` (reverse DNS), `version`, `icon` (default `resources/icon.png`, 1024x1024), `out`, `urlSchemes`, and per-platform `macos`, `windows`, `linux`, `ios`, `android`. Frontends add `devUrl`, `devCommand`, `buildCommand`, `frontendDist`, `bindings`.

Choose `identifier` once: changing it stops installed copies from updating.

## Build

```sh
go tool mygo build                      # native UI (web: bun run build)
go tool mygo build -platform darwin/universal,windows/amd64,linux/amd64
```

Output goes to `out` (the templates set `build`). macOS gives `.app` and `.dmg`, Windows an `.exe` and installer, Linux an archive with `install.sh`, `.deb` and `.rpm`. Any machine can compile for every desktop, but macOS signing and disk images need a Mac (or a custom `macos.signCommand`).

## Signing

Ad-hoc signed macOS apps are blocked by Gatekeeper on other Macs. For release set `macos.signingIdentity` (a Developer ID) and `macos.notarize`, after storing credentials with `xcrun notarytool store-credentials`. In CI, `codesign` can hang waiting for a keychain dialog. Windows signing: "Code signing" in `docs/distribution.md`.

## Auto-updates

1. `mygo keygen` once. The private key stays out of the repository: losing it strands users, leaking it lets others ship to them.
2. Add `updates: { publicKey, github: "owner/repo" }` (or `url`) to the config.
3. Build with `MYGO_UPDATER_PRIVATE_KEY` set; `mygo build -upload` makes a draft GitHub release to publish.
4. The app checks with `mygo.Updater` (ready-made window: the updater plugin).

Keys, signing identities, publishing and uploads are the user's to decide: prepare the setup, and confirm before releasing anything.

## iOS and Android

```sh
mygo devices
mygo dev -platform ios          # or android
mygo build -platform ios        # .ipa; android gives .apk and .aab
```

iOS needs a Mac with Xcode; Android needs the SDK, NDK and a JDK. These builds use the platform toolchains (cgo), unlike desktop. `go test` does not run on devices. Call `mygo.KeepState(model)` to keep signal values across development restarts and background termination.
