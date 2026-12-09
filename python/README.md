# kenkyu (installer)

```
pip install kenkyu
kenkyu
```

This package is a small installer for [kenkyu](https://github.com/ShashankRaoCoding/kenkyu). It holds no binary. The first time you run `kenkyu`, it downloads the kenkyu binary for your system and version from the [GitHub release](https://github.com/ShashankRaoCoding/kenkyu/releases), checks it against the release's `SHA256SUMS`, keeps it, and runs it with your arguments. Later runs start the kept binary straight away.

- **Where it is kept:** `$KENSEN_HOME/bin`, else `%LOCALAPPDATA%\kenkyu\bin` (Windows), `~/Library/Application Support/kenkyu/bin` (macOS) or `$XDG_DATA_HOME/kenkyu/bin` (`~/.local/share/kenkyu/bin`, Linux).
- **Download only:** `kenkyu-install` downloads the binary and prints its path, without starting kenkyu (useful before going offline).
- **Your own binary:** set `$KENSEN_BINARY` to a kenkyu binary to run that instead.

Supported: Windows, macOS and Linux on amd64 (Intel/AMD) or arm64 (Apple Silicon, ARM).
- **Started by kenkyu:** `kenkyu --interpreter PYTHON ...` is accepted. The flag is handled here, not by the binary: kenkyu's Python is used to find kenryu.
