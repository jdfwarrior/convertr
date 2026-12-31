#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
version=${1:-}
./scripts/check-version.sh "$version"
[[ $(uname -s) == Darwin && $(uname -m) == arm64 ]] || { echo "Build on Apple Silicon macOS" >&2; exit 1; }
[[ $(dist/convertr --version) == "$version" ]] || { echo "Binary version mismatch" >&2; exit 1; }

minos=$(otool -l dist/convertr | awk '/minos/ {print $2}')
if [[ -z "$minos" ]] || ! awk -v target="$minos" 'BEGIN {exit !(target+0 <= 15.0)}'; then
    echo "Unexpected macOS deployment target ($minos)" >&2
    exit 1
fi
codesign --verify dist/convertr
lipo -verify_arch arm64 dist/convertr

archive="convertr-$version-darwin-arm64.tar.gz"
mkdir -p dist/Formula
(
    cd dist
    COPYFILE_DISABLE=1 tar -cf - convertr | gzip -1 > "$archive"
    shasum -a 256 "$archive" > SHA256SUMS
)
hash=$(awk '{print $1}' dist/SHA256SUMS)
sed -e "s/@VERSION@/$version/g" -e "s/@SHA256@/$hash/g" \
    packaging/convertr.rb.in > dist/Formula/convertr.rb
ruby -c dist/Formula/convertr.rb
echo "Packaged dist/$archive"
