#!/usr/bin/env bash
# Download a relocatable CPython (python-build-standalone) for one target and
# unpack it to <out>/python, so the layout matches what the launcher expects:
#   <out>/python/bin/python3        (Linux, macOS)
#   <out>/python/python.exe         (Windows)
#
# usage: scripts/fetch-python.sh <goos> <goarch> <out-dir>
# env:   PBS_TAG      python-build-standalone release tag (default: latest)
#        PY_SERIES    CPython minor series to use (default: 3.12)
#        GH_TOKEN     optional, avoids API rate limits
set -euo pipefail

goos=${1:?goos}; goarch=${2:?goarch}; out=${3:?out dir}
series=${PY_SERIES:-3.12}
repo=astral-sh/python-build-standalone

case "$goos/$goarch" in
  linux/amd64)   triple=x86_64-unknown-linux-gnu ;;
  linux/arm64)   triple=aarch64-unknown-linux-gnu ;;
  darwin/amd64)  triple=x86_64-apple-darwin ;;
  darwin/arm64)  triple=aarch64-apple-darwin ;;
  windows/amd64) triple=x86_64-pc-windows-msvc ;;
  windows/arm64) triple=aarch64-pc-windows-msvc ;;
  *) echo "unsupported target $goos/$goarch" >&2; exit 1 ;;
esac

api=https://api.github.com/repos/$repo/releases
if [ -n "${PBS_TAG:-}" ]; then api=$api/tags/$PBS_TAG; else api=$api/latest; fi
auth=(); [ -n "${GH_TOKEN:-}" ] && auth=(-H "Authorization: Bearer $GH_TOKEN")

release=$(curl -fsSL "${auth[@]}" "$api")
tag=$(jq -r .tag_name <<<"$release")

# e.g. cpython-3.12.8+20241219-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz
name=$(jq -r --arg s "$series" --arg t "$triple" '
  [.assets[].name
   | select(test("^cpython-" + ($s | gsub("\\."; "\\.")) + "\\.[0-9]+\\+[0-9]+-" + $t + "-install_only_stripped\\.tar\\.gz$"))]
  | sort_by(capture("cpython-[0-9]+\\.[0-9]+\\.(?<p>[0-9]+)").p | tonumber) | last // empty' <<<"$release")
[ -n "$name" ] || { echo "no CPython $series asset for $triple in $repo $tag" >&2; exit 1; }

base=https://github.com/$repo/releases/download/$tag
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
echo "python-build-standalone $tag: $name" >&2
curl -fsSL -o "$work/$name" "$base/$(jq -rn --arg n "$name" '$n|@uri')"

# Verify against the release's own checksum list.
curl -fsSL -o "$work/SHA256SUMS" "$base/SHA256SUMS"
want=$(awk -v n="$name" '$2 == n || $2 == "*" n {print $1}' "$work/SHA256SUMS")
[ -n "$want" ] || { echo "$name not listed in SHA256SUMS" >&2; exit 1; }
have=$(sha256sum "$work/$name" | awk '{print $1}')
[ "$want" = "$have" ] || { echo "checksum mismatch for $name" >&2; exit 1; }

mkdir -p "$out"
rm -rf "$out/python"
tar -xzf "$work/$name" -C "$out"   # the archive's top-level folder is python/
[ -d "$out/python" ] || { echo "archive did not contain python/" >&2; exit 1; }
printf '%s\n%s\n' "$tag" "$name" > "$out/python/PYTHON-SOURCE.txt"
