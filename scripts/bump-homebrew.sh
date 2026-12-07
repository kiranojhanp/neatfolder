#!/usr/bin/env bash
# Point the Homebrew formula at a released tag and refresh its checksum.
#
#   scripts/bump-homebrew.sh v0.1.0 [path-to-tap-checkout]
#
# The tap is updated in place; commit and push it afterwards.
set -euo pipefail

version="${1:?usage: bump-homebrew.sh vX.Y.Z [tap-dir]}"
tag="v${version#v}"

tap_dir="${2:-$(brew --repository)/Library/Taps/kiranojhanp/homebrew-tap}"
formula="$tap_dir/Formula/neatfolder.rb"

url="https://github.com/kiranojhanp/neatfolder/archive/refs/tags/${tag}.tar.gz"
sha="$(curl -fsSL "$url" | shasum -a 256 | awk '{print $1}')"

[ -f "$formula" ] || { echo "formula not found: $formula" >&2; exit 1; }

python3 - "$formula" "$url" "$sha" "$tag" <<'PY'
import re, sys
path, url, sha, tag = sys.argv[1:5]
text = open(path).read()
text = re.sub(r'^\s*url ".*"$', f'  url "{url}"', text, count=1, flags=re.M)
text = re.sub(r'^\s*sha256 ".*"$', f'  sha256 "{sha}"', text, count=1, flags=re.M)
text = re.sub(r'^\s*version ".*"$', f'  version "{tag.lstrip("v")}"', text, count=1, flags=re.M)
open(path, "w").write(text)
PY

echo "updated $formula -> $tag ($sha)"
echo "next: cd $tap_dir && git commit -am 'neatfolder ${tag#v}' && git push"
