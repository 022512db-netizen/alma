#!/usr/bin/env bash
# Regenerates ../vec: sqlite-vec translated to Go with wasm2go, as a side
# module for github.com/ncruces/go-sqlite3 (sqlite3.ExtensionInit).
#
# The sources come from the Go module proxy (checksummed by sum.golang.org):
#   - WASM_MOD: ncruces' SQLite translation, whose build tree, wasi-sdk and
#     binaryen pins and libc-gen/wasm2go tools build extensions the way its
#     own vec1/rtree are built. Keep it the version go.mod resolves for
#     github.com/ncruces/go-sqlite3 (`go list -m github.com/ncruces/go-sqlite3-wasm/v6`).
#   - VEC_MOD: asg017's bindings, whose cgo/ directory carries the
#     sqlite-vec amalgamation. Keep it the version of Node's npm
#     "sqlite-vec" (package.json), so both processes run the same vec0.
#
# Needs bash, curl, perl, tar and Go; downloads ~200 MB of toolchain into a
# temporary directory. Run it on mac1: `mac-run -C <wt> sh -c 'cd
# server-go && internal/sqlitevec/build/gen.sh'` then copy ../vec back.
set -euo pipefail
cd -P -- "$(dirname -- "$0")"

WASM_MOD=github.com/ncruces/go-sqlite3-wasm/v6@v6.5.35401
VEC_MOD=github.com/asg017/sqlite-vec-go-bindings@v0.1.7-alpha.2

moddir() { go mod download -json "$1" | sed -n 's/^[[:space:]]*"Dir": "\(.*\)",$/\1/p'; }
wasm=$(moddir "$WASM_MOD")
vec=$(moddir "$VEC_MOD")

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R "$wasm" "$work/wasm"
chmod -R u+w "$work/wasm"
mkdir -p "$work/wasm/vec/build"
cp "$vec/cgo/sqlite-vec.c" "$vec/cgo/sqlite-vec.h" build.sh "$work/wasm/vec/build/"

(
	cd "$work/wasm"
	bash tools.sh
	bash build/download.sh
	bash vec/build/build.sh
)
cp "$work/wasm/vec/vec.go" "$work/wasm/vec/libc.go" "$work/wasm/vec/vec.dat" ../vec/
