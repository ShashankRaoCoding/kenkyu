# kenkyu

Launcher for **kensen** (literature review and writing) and **kenryu**
(node-based workflows). It ships a Python interpreter, so machines without
Python can use both, and it installs the two plugins for you.

The first time you run it, a page opens in your browser:

> **Thanks for choosing kenkyu**
> Downloading plugins: kensen and kenryu

Behind the page, kenkyu runs `pip install kensen` and `pip install kenryu`
with its own Python, inside a private per-user environment. When it says
"All set", run `kenkyu` again to start.

```
kenkyu [args...]          run kensen (default); the first run opens setup
kenkyu setup [--no-open]  install or update kensen and kenryu
kenkyu kensen [args...]   run kensen
kenkyu kenryu [args...]   run kenryu
kenkyu python [args...]   run the bundled Python (in the user venv)
kenkyu pip [args...]      python -m pip [args...]
kenkyu doctor             show where everything was found
kenkyu version
```

`kenkyu setup` serves the page on `127.0.0.1` only, on a random port, and
refuses requests whose `Host` is anything else. It exits once the page has
shown the result. If a plugin fails to install, the others are still tried,
the error is on the page and in the terminal, and the exit code is non-zero.
Running `kenkyu setup` again updates both plugins.

## Downloads

Each release has, per OS and architecture:

| File | What it is |
| --- | --- |
| `kenkyu-bundle_<tag>_<os>_<arch>.tar.gz` / `.zip` | Launcher plus a bundled Python. Use this on a machine with no Python. |
| `kenkyu_<tag>_<os>_<arch>[.exe]` | The bare launcher. It uses `python3` / `python` from `PATH` if there is one. |

## Bundle layout

```
kenkyu/
  kenkyu(.exe)        this launcher
  python/             relocatable CPython (python-build-standalone)
```

The launcher finds `python/` relative to its own executable (symlinks are
resolved). The plugins are not in the bundle: they live in the per-user venv,
so upgrading kenkyu never touches them. If you move the folder, kenkyu notices
that the venv was built from a Python at a different path, keeps the old one
as `venv.old`, and the next run goes through setup again.

## Interpreter resolution

1. `--interpreter` given on the command line: passed through untouched.
2. `$KENKYU_PYTHON`: used as is. kenkyu then looks for kensen and kenryu next
   to that interpreter.
3. Bundled `python/`: run through a per-user venv at
   `<user data dir>/kenkyu/venv`, created on first use.
4. `python3` / `python` on `PATH`: also run through that venv, so pip never
   installs into your system Python.

kensen and kenryu are started as `kensen --interpreter <py> ...`, so they must
accept `--interpreter` as a global flag before their own subcommands.
`KENKYU_HOME`, `KENKYU_DATA` and `KENKYU_PYTHON` are also set for the child.

## Environment

| Variable | Meaning |
| --- | --- |
| `KENKYU_HOME` | install root (default: folder of the executable) |
| `KENKYU_DATA` | per-user data dir (default: `~/.local/share`, `~/Library/Application Support`, or `%LocalAppData%`) |
| `KENKYU_PYTHON` | use this interpreter instead of the bundled one |

## Build

```
go build -ldflags "-X main.version=v0.1.0" -o kenkyu .
go test ./...
```

CI builds six targets (linux, macOS, Windows × amd64, arm64). For each it
downloads a CPython from [python-build-standalone](https://github.com/astral-sh/python-build-standalone)
with `scripts/fetch-python.sh`, checks it against that release's `SHA256SUMS`,
and packs it next to the launcher. `PBS_TAG` pins the python-build-standalone
release and `PY_SERIES` the CPython minor version (default 3.12).

## Icon

`assets/icon.svg` is the page logo and favicon. `assets/icon.png` (256 px) and
`assets/icon.ico` (16 to 256 px) are rendered from it for packaging. The
current mark is a placeholder; replace those three files with the real ken
icon and rebuild.

## Licensing notes

The launcher starts kensen and kenryu as separate processes and does not link
against them. Keep it that way if either tool is copyleft. When shipping a
bundle, include the Python licence text and the notices for anything else
inside `python/`.
