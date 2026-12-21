# kenrei (installer)

```
pip install kenrei
kenrei
```

This package is a small installer for [kenrei](https://github.com/ShashankRaoCoding/kenrei). It holds no binary. The first time you run `kenrei`, it downloads the kenrei binary for your system and version from the [GitHub release](https://github.com/ShashankRaoCoding/kenrei/releases), checks it against the release's `SHA256SUMS`, keeps it, and runs it with your arguments. Later runs start the kept binary straight away.

- **Where it is kept:** `$KENREI_HOME/bin`, else `%LOCALAPPDATA%\kenrei\bin` (Windows), `~/Library/Application Support/kenrei/bin` (macOS) or `$XDG_DATA_HOME/kenrei/bin` (`~/.local/share/kenrei/bin`, Linux).
- **Download only:** `kenrei-install` downloads the binary and prints its path, without starting kenrei (useful before going offline).
- **Your own binary:** set `$KENREI_BINARY` to a kenrei binary to run that instead.

Supported: Windows, macOS and Linux on amd64 (Intel/AMD) or arm64 (Apple Silicon, ARM).
- **Started by kenrei:** `kenrei --interpreter PYTHON ...` is accepted. The flag is handled here, not by the binary: kenrei's Python is used to find kenryu.
