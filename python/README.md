# kensen (installer)

```
pip install kensen
kensen
```

This package is a small installer for [kensen](https://github.com/ShashankRaoCoding/kensen). It holds no binary. The first time you run `kensen`, it downloads the kensen binary for your system and version from the [GitHub release](https://github.com/ShashankRaoCoding/kensen/releases), checks it against the release's `SHA256SUMS`, keeps it, and runs it with your arguments. Later runs start the kept binary straight away.

- **Where it is kept:** `$KENSEN_HOME/bin`, else `%LOCALAPPDATA%\kensen\bin` (Windows), `~/Library/Application Support/kensen/bin` (macOS) or `$XDG_DATA_HOME/kensen/bin` (`~/.local/share/kensen/bin`, Linux).
- **Download only:** `kensen-install` downloads the binary and prints its path, without starting kensen (useful before going offline).
- **Your own binary:** set `$KENSEN_BINARY` to a kensen binary to run that instead.

Supported: Windows, macOS and Linux on amd64 (Intel/AMD) or arm64 (Apple Silicon, ARM).
- **Started by kensen:** `kensen --interpreter PYTHON ...` is accepted. The flag is handled here, not by the binary: kensen's Python is used to find kenryu.
