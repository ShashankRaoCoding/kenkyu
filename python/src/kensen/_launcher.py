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
    # KENSEN_HOME, not KENSEN_HOME: the kenkyu launcher sets KENSEN_HOME to its
    # own install folder, which may not be writable.
    home = os.environ.get("KENSEN_HOME")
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
    chunks = []
    downloaded = 0
    for attempt in range(_DOWNLOAD_ATTEMPTS):
        request_headers = {"User-Agent": "kenkyu-installer/" + TAG}
        if downloaded:
            request_headers["Range"] = "bytes=%d-" % downloaded
        req = urllib.request.Request(url, headers=request_headers)
        try:
            with urllib.request.urlopen(req, timeout=60) as resp:
                status = getattr(resp, "status", None)
                if status is None:
                    getcode = getattr(resp, "getcode", None)
                    status = getcode() if getcode is not None else None

                # A server that ignores Range is a full response, not a suffix.
                if downloaded and status == 200:
                    chunks = []
                    downloaded = 0

                response_start = downloaded
                headers = getattr(resp, "headers", None)
                content_length = headers.get("Content-Length") if headers is not None else None
                try:
                    remaining = int(content_length) if isinstance(content_length, (str, bytes)) else None
                except (TypeError, ValueError):
                    remaining = None

                content_range = headers.get("Content-Range") if headers is not None else None
                total = None
                if isinstance(content_range, str) and "/" in content_range:
                    try:
                        total = int(content_range.rsplit("/", 1)[1])
                    except (TypeError, ValueError):
                        total = None
                if total is None and remaining is not None:
                    total = downloaded + remaining if downloaded else remaining

                with tqdm(
                    total=total,
                    initial=downloaded,
                    desc="Downloading",
                    unit="B",
                    unit_scale=True,
                    unit_divisor=1024,
                ) as progress:
                    while True:
                        try:
                            chunk = resp.read(_DOWNLOAD_CHUNK_SIZE)
                        except http.client.IncompleteRead as e:
                            partial = getattr(e, "partial", b"")
                            if partial:
                                chunks.append(partial)
                                downloaded += len(partial)
                                progress.update(len(partial))
                            raise
                        if not chunk:
                            break
                        chunks.append(chunk)
                        downloaded += len(chunk)
                        progress.update(len(chunk))
                if remaining is not None and downloaded - response_start != remaining:
                    raise http.client.IncompleteRead(b"")
                return b"".join(chunks)
        except http.client.IncompleteRead:
            if attempt + 1 == _DOWNLOAD_ATTEMPTS:
                raise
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


def split_interpreter(args):
    """Take a leading-style ``--interpreter PYTHON`` out of args.

    The kenkyu launcher starts every plugin as ``kenkyu --interpreter PYTHON
    ...``. The kenkyu binary has no such flag, so it is handled here instead.
    Returns (python or None, remaining args). Anything after ``--`` is left alone.
    """
    python, rest = None, []
    it = iter(range(len(args)))
    for i in it:
        a = args[i]
        if a == "--":
            rest.extend(args[i:])
            break
        if a == "--interpreter" and i + 1 < len(args):
            python = args[i + 1]
            next(it)
        elif a.startswith("--interpreter="):
            python = a.split("=", 1)[1]
        else:
            rest.append(a)
    return python, rest


def child_env(python, env=None):
    """The environment for the binary when kenkyu named an interpreter.

    The binary looks for kenryu on PATH, so the interpreter's own folder (the
    venv's bin/ or Scripts\\) goes first: kenryu then runs in the same Python.
    """
    env = dict(os.environ if env is None else env)
    if python:
        env["KENSEN_PYTHON"] = python
        folder = os.path.dirname(os.path.abspath(python))
        env["PATH"] = folder + os.pathsep + env.get("PATH", "")
    return env


def main():
    """Entry point for the `kenkyu` command: run the binary with our arguments."""
    python, args = split_interpreter(sys.argv[1:])
    env = child_env(python)
    exe = os.environ.get("KENSEN_BINARY") or str(install())
    argv = [exe] + args
    if os.name == "nt":
        try:
            sys.exit(subprocess.call(argv, env=env))
        except KeyboardInterrupt:
            sys.exit(130)
    os.execve(exe, argv, env)


def install_main():
    """Entry point for `kenkyu-install`: download only, print the path."""
    print(install())
