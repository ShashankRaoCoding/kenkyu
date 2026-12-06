# kenkyu

Launcher for the kenkyu suite. It bundles a Python interpreter next to the
**kensen** and **kenryu** tools and starts them with `--interpreter <path>`,
so each tool stays a separate program with its own licence.

```
kenkyu [args...]          run kensen (default)
kenkyu kensho [args...]   run kensen
kenkyu kenryu [args...]   run kenryu
kenkyu python [args...]   run the bundled Python (in the user venv)
kenkyu pip [args...]      python -m pip [args...]
kenkyu doctor             show where everything was found
kenkyu version
```

## Bundle layout

```
<root>/
  kenkyu(.exe)        this launcher
  bin/kensen(.exe)
  bin/kenryu(.exe)
  python/             relocatable CPython (python-build-standalone)
```

The launcher finds everything relative to its own executable (symlinks are
resolved), so the folder can be moved freely.

## Interpreter resolution

1. `--interpreter` given on the command line: passed through untouched.
2. `$KENKYU_PYTHON`: used as is.
3. Bundled `python/`: run through a per-user venv at
   `<user data dir>/kenkyu/venv`, created on first use. Packages installed
   with `kenkyu pip install ...` live there and survive upgrades. If the bundled
   Python version changes, the old venv is moved to `venv.old`, not deleted.
4. `python3` / `python` on `PATH` as a last resort.

The flag is prepended (`kenryu --interpreter <py> run ...`), so the tools
must accept `--interpreter` as a global flag before their subcommands.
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

## Licensing notes

The launcher starts kensho and kenryu as separate processes and does not link
against them. Keep it that way if either tool is copyleft. When shipping a
bundle, include the Python licence text and the notices for anything else
inside `python/`.
