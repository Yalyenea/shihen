#!/bin/bash
set -euo pipefail

version=$(jq -er .version mygo.json)
repo=$(jq -er .updates.github mygo.json)
build=.tmp/release
out=$(mktemp -d ".tmp/shihen-v$version.XXXXXX")
shopt -s nullglob

# MyGo lists the installers, archives, scripts and deltas. Exclude loose
# executables and any files left by an earlier build in the same directory.
while read -r _ name; do
    files=("$build"/*-*/"$name")
    if [[ ${#files[@]} -eq 0 || "$name" == */* ]]; then
        echo "Missing or invalid release file: $name" >&2
        exit 1
    fi
    cp "${files[0]}" "$out/"
done < "$build/SHA256SUMS"
(cd "$out" && shasum -a 256 -c ../release/SHA256SUMS)

for os in darwin windows linux; do
    for arch in arm64 amd64; do
        target=$os-$arch
        manifest="$build/$target/update-$target.json"
        archive="shihen-$version-$target.tar.gz"
        jq -e --arg v "$version" --arg url "https://github.com/$repo/releases/download/v$version/$archive" \
            --argjson size "$(wc -c < "$out/$archive")" \
            '.version == $v and .url == $url and .size == $size and
             (.signature2 | length > 0) and (.notes | length > 0)' "$manifest" >/dev/null
        cp "$manifest" "$out/"
    done
done
cp "$build/android/shihen-$version.apk" "$out/"
(cd "$out" && LC_ALL=C shasum -a 256 -- * > SHA256SUMS)
echo "$out"
