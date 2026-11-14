#!/usr/bin/env bash
# Builds sqlite-vec (asg017, the amalgamation shipped in
# github.com/asg017/sqlite-vec-go-bindings, same version as Node's npm
# sqlite-vec) as a wasm2go side module for github.com/ncruces/go-sqlite3,
# the way go-sqlite3-wasm's vec1/build/build.sh builds SQLite's vec1.
# gen.sh runs it from <go-sqlite3-wasm>/vec/build; don't run it here.
set -euo pipefail
cd -P -- "$(dirname -- "$0")"
ROOT=../../
BINARYEN="$ROOT/tools/binaryen/bin/"
WASI_SDK="$ROOT/tools/wasi-sdk/bin/"
trap 'rm -f vec vec.wasm vec.c' EXIT

# Each ncruces connection is its own single-threaded wasm instance, and
# the main module exports no sqlite3_mutex_* API: drop vec0's db-mutex use.
perl -pe '
	s/if \(sqlite3_mutex_(enter|leave)( && entered)?\) \{/if (0) {/;
	s/sqlite3_mutex_(enter|leave)\(sqlite3_db_mutex\(p->db\)\);/;/;
	# wasm32 has <stdint.h>; the BSD u_intN_t aliases do not exist here.
	$_ = "" if /^typedef u_int\d+_t uint\d+_t;$/;
	# libc-gen has no errno storage for a side module, and its strtod /
	# strtol never set it: keep the range checks compiling, inert.
	s/\berrno\b/vec_errno/g;
	s/^#include <vec_errno\.h>$/static int vec_errno;\n#define ERANGE 34/;
	# sqlite3_free used as a destructor value would be a GOT.func import
	# (its address in the main module), which ExtensionInit does not
	# provide: route it through a local function.
	s/\bsqlite3_free\b(?!\s*\()/vec_sqlite3_free/g;
	s/^(#include "sqlite3\.h")$/$1\nstatic void vec_sqlite3_free(void *p) { sqlite3_free(p); }/;
' sqlite-vec.c > vec.c
if grep -n 'sqlite3_mutex\|sqlite3_db_mutex' vec.c; then echo "mutex use left" >&2; exit 1; fi

go tool libc-gen -c-out "$ROOT/libc"

"$WASI_SDK/clang" --target=wasm32 -ffreestanding -nostdlib -std=c17 -g0 -O2 \
	-o vec vec.c "$ROOT/libc/stdlib.c" -I. -I"$ROOT/libc" -I"$ROOT/build" \
	-DSQLITE_CORE -DSQLITE_VEC_OMIT_FS -DNDEBUG \
	-Dsqlite3_vec_init=sqlite3_extension_init \
	-mexec-model=reactor -shared -fPIC \
	-mmutable-globals -mmultivalue \
	-mnontrapping-fptoint -msign-ext \
	-mreference-types -mbulk-memory \
	-mextended-const -mtail-call \
	-mwide-arithmetic \
	-Wl,--no-entry \
	-Wl,--stack-first \
	-Wl,--import-undefined \
	-Wl,--export=sqlite3_extension_init

"$BINARYEN/wasm-opt" -g vec -o vec.wasm \
	--gufa-optimizing --generate-global-effects \
	--low-memory-unused --converge -O3 \
	--enable-mutable-globals --enable-multivalue \
	--enable-nontrapping-float-to-int --enable-sign-ext \
	--enable-reference-types --enable-bulk-memory \
	--enable-extended-const --enable-tail-call \
	--enable-wide-arithmetic \
	--strip --strip-producers

go tool libc-gen -pkg vec -wasm vec.wasm -o ../libc.go
go tool wasm2go -embed -unsafe -pkg vec -provided ../libc.go -o ../vec.go vec.wasm
