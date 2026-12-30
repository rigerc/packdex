# Installation

modbox has no published packages or releases yet. Build it from source with Go
1.27.5 or newer.

## From a clone

```sh
git clone https://github.com/rigerc/modbox
cd modbox
make build        # writes dist/modbox, with the version from Git
```

Copy `dist/modbox` to a folder on your `PATH`. With
[Just](https://just.systems/), `just build` writes `bin/modbox` and
`sudo just install` copies it to `/usr/local/bin`.

On Windows, without Make:

```sh
go build -o modbox.exe ./cmd/modbox
```

## Shell completion

```sh
modbox completion bash|zsh|fish|powershell
```

Run `modbox completion <shell> --help` to see how to load it.

## Git

`install` from a Git URL and `diff` need `git` on your `PATH`.
