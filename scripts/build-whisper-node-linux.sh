#!/usr/bin/env bash
# Builds @fugood/whisper.node's Linux x64 binding from its source, at the
# commit npm published the installed version from, for the native app's speech input (almapack bundles it
# with ALMA_WHISPER_BINARY=<out>).
#
# The prebuilt node-whisper-linux-x64 runs whisper.cpp on one thread: a 7 s
# clip on the base model takes ~29 s whatever maxThreads is, against ~5 s
# for the Windows build on the same machine (Discord: tangcuyu — the mic
# spun for minutes). Built with GCC, ggml's own thread pool (no libgomp to
# depend on) and AVX2/FMA/F16C, it takes 8.6 s on 4 threads and 4.2 s on
# 16. CPUs without AVX2 keep the prebuilt build (almapack's select.js).
#
#   scripts/build-whisper-node-linux.sh <out.node> [whisper.node dir]
set -euo pipefail
out=$(realpath -m "${1:?usage: $0 <out.node> [whisper.node dir]}")
src=$(realpath "${2:-node_modules/@fugood/whisper.node}")
ver=$(node -p "require('$src/package.json').version")
sha=$(npm view "@fugood/whisper.node@$ver" gitHead)
[ -n "$sha" ] || { echo "no gitHead for @fugood/whisper.node@$ver" >&2; exit 1; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
git init -q .
git remote add origin https://github.com/mybigday/whisper.node.git
git fetch -q --depth 1 origin "$sha"
git checkout -q FETCH_HEAD
git submodule update -q --init --depth 1 whisper.cpp
# whisper.node <= 1.1.3 sets CMAKE_SYSTEM_PROCESSOR to Node's "x64", which ggml
# does not recognize as x86 (fixed upstream in 1.2.0-rc.2 / PR #16), causing
# ggml-cpu to fall back to generic scalar kernels and ignore AVX2/FMA/F16C.
if ! grep -q 'CMAKE_SYSTEM_PROCESSOR STREQUAL "x64"' CMakeLists.txt; then
	node -e '
const fs = require("fs");
const s = fs.readFileSync("CMakeLists.txt", "utf8");
const target = "set(CMAKE_SYSTEM_PROCESSOR ${NODE_ARCH})";
if (!s.includes(target)) { console.error("unexpected CMakeLists.txt"); process.exit(1); }
fs.writeFileSync("CMakeLists.txt", s.replace(target, target + "\nif (CMAKE_SYSTEM_PROCESSOR STREQUAL \"x64\")\n  set(CMAKE_SYSTEM_PROCESSOR x86_64)\nendif()"));
'
fi
# CMakeLists.txt applies scripts/whisper.cpp.patch to the submodule itself.
npm install --no-save --no-package-lock --no-audit --no-fund --ignore-scripts --loglevel=error cmake-js@7 node-addon-api@8
npx --no-install cmake-js rebuild \
	--CDGGML_NATIVE=OFF --CDGGML_OPENMP=OFF \
	--CDGGML_AVX=ON --CDGGML_AVX2=ON --CDGGML_FMA=ON --CDGGML_F16C=ON \
	-p "$(nproc)"
mkdir -p "$(dirname "$out")"
cp build/Release/index.node "$out"
echo "built $out from @fugood/whisper.node@$ver ($sha)"
