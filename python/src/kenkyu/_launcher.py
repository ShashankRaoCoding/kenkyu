"""Download the kenkyu binary for this system from GitHub Releases, then run it.

The binary is checked against the release's SHA256SUMS and kept, so only the
first run of each version downloads anything.
"""

import hashlib
import http.client
import os
import platform
import stat
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path
from tqdm import tqdm

from ._version import TAG

REPO = "ShashankRaoCoding/kenkyu"
BASE = "https://github.com/%s/releases/download/%s" % (REPO, TAG)
_DOWNLOAD_ATTEMPTS = 10
_DOWNLOAD_CHUNK_SIZE = 1024 * 1024

_OS = {"windows": "windows", "darwin": "darwin", "linux": "linux"}
_ARCH = {
    "x86_64": "amd64",
    "amd64": "amd64",
    "x64": "amd64",
    "arm64": "arm64",
    "aarch64": "arm64",
    "armv8l": "arm64",
}


def _target():
    system = platform.system().lower()
    machine = platform.machine().lower()
    goos, goarch = _OS.get(system), _ARCH.get(machine)
    if goos is None or goarch is None:
        sys.exit(
            "kenkyu: no release binary for %s/%s. Build from source: "
            "https://github.com/%s#build" % (system, machine, REPO)
        )
    return goos, goarch


def asset_name():
    goos, goarch = _target()
    ext = ".exe" if goos == "windows" else ""
    return "kenkyu_%s_%s_%s%s" % (TAG, goos, goarch, ext)


def bin_dir():
    home = os.environ.get("KENKYU_HOME")
    if home:
        return Path(home) / "bin"
    system = platform.system()
    if system == "Windows":
        root = Path(os.environ.get("LOCALAPPDATA") or Path.home() / "AppData" / "Local")
    elif system == "Darwin":
        root = Path.home() / "Library" / "Application Support"
    else:
        root = Path(os.environ.get("XDG_DATA_HOME") or Path.home() / ".local" / "share")
    return root / "kenkyu" / "bin"


def _fetch(url):
    req = urllib.request.Request(url, headers={"User-Agent": "kenkyu-installer/" + TAG})
    for attempt in range(_DOWNLOAD_ATTEMPTS):
        try:
            with urllib.request.urlopen(req, timeout=60) as resp:
                headers = getattr(resp, "headers", None)
                content_length = headers.get("Content-Length") if headers is not None else None
                try:
                    total = int(content_length) if isinstance(content_length, (str, bytes)) else None
                except (TypeError, ValueError):
                    total = None

                chunks = []
                with tqdm(
                    total=total,
                    desc="Downloading",
                    unit="B",
                    unit_scale=True,
                    unit_divisor=1024,
                ) as progress:
                    while True:
                        try:
                            chunk = resp.read(_DOWNLOAD_CHUNK_SIZE)
                        except StopIteration:
                            break
                        if not chunk:
                            break
                        chunks.append(chunk)
                        progress.update(len(chunk))
                return b"".join(chunks)
        except urllib.error.HTTPError as e:
            if (
                e.code not in (429, 500, 502, 503, 504)
                or attempt + 1 == _DOWNLOAD_ATTEMPTS
            ):
                e.close()
                raise
            e.close()
        except (
            urllib.error.URLError,
            TimeoutError,
            ConnectionError,
            OSError,
            http.client.HTTPException,
        ):
            if attempt + 1 == _DOWNLOAD_ATTEMPTS:
                raise
        time.sleep(2**attempt)


def _expected_sha256(name):
    sums = _fetch(BASE + "/SHA256SUMS").decode("utf-8")
    for line in sums.splitlines():
        parts = line.split()
        if len(parts) == 2 and parts[1].lstrip("*") == name:
            return parts[0].lower()
    sys.exit("kenkyu: %s is not listed in the %s SHA256SUMS" % (name, TAG))


def install():
    """Return the path of this version's binary, downloading it if needed."""
    name = asset_name()
    dest = bin_dir() / name
    if dest.is_file():
        return dest

    dest.parent.mkdir(parents=True, exist_ok=True)
    sys.stderr.write("kenkyu: downloading %s ...\n" % name)
    try:
        want = _expected_sha256(name)
        data = _fetch(BASE + "/" + name)
    except Exception as e:  # urllib raises several error types
        sys.exit("kenkyu: could not download %s/%s: %s" % (BASE, name, e))

    fd, tmp = tempfile.mkstemp(dir=str(dest.parent), prefix=".download-")
    try:
        with os.fdopen(fd, "wb") as f:
            f.write(data)

        got = hashlib.sha256(data).hexdigest()
        if got != want:
            sys.exit(
                "kenkyu: checksum mismatch for %s (got %s, want %s)" % (name, got, want)
            )

        os.chmod(
            tmp, os.stat(tmp).st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH
        )
        os.replace(tmp, str(dest))
    finally:
        if os.path.exists(tmp):
            os.remove(tmp)

    sys.stderr.write("kenkyu: installed %s\n" % dest)
    return dest


def main():
    """Entry point for the `kenkyu` command: run the binary with our arguments."""
    exe = os.environ.get("KENKYU_BINARY") or str(install())
    argv = [exe] + sys.argv[1:]
    if os.name == "nt":
        try:
            sys.exit(subprocess.call(argv))
        except KeyboardInterrupt:
            sys.exit(130)
    os.execv(exe, argv)


def install_main():
    """Entry point for `kenkyu-install`: download only, print the path."""
    print(install())
