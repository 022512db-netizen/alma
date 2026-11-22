#!/bin/sh
# Schema golden (G18b): a fresh database migrated by Node only, by Go only,
# and by Go then Node must dump byte-identical schemas; so must the old-shape
# fixture migrated by Node and by Go (and Go then Node). The dumps are also
# compared with server-go/internal/schema/testdata/*.golden.
#   sh server-go/scripts/schema-golden.sh   (from the repo root; needs the
#   contract build tree for Node: CT_CACHE, default ~/.cache/alma-ct)
# SCHEMA_UPDATE_GOLDEN=1 rewrites the goldens from the Node-only dumps.
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
cache=${CT_CACHE:-$HOME/.cache/alma-ct}
tree=$cache/tree
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
(cd "$root/server-go" && go build -o "$work/alma-schema" ./cmd/alma-schema)
# Node's DatabaseService, bundled like bin/server.mjs, run from the contract
# tree (its node_modules hold better-sqlite3 built for node).
rsync -a --delete "$root/electron/" "$tree/electron/"
mkdir -p "$tree/server-go/scripts"
cp "$root/server-go/scripts/node-schema.mts" "$root/server-go/scripts/build-node-schema.mts" "$tree/server-go/scripts/"
(cd "$tree" && npx --no-install tsx server-go/scripts/build-node-schema.mts "$tree/bin/node-schema.mjs")
node_m() { (cd "$tree" && node bin/node-schema.mjs "$1" >"$1.node.log" 2>&1) || { tail -20 "$1.node.log"; exit 1; }; }
go_m() { "$work/alma-schema" migrate "$1"; }
dump() { "$work/alma-schema" dump "$1" >"$2"; }
fail=0
same() {
	if cmp -s "$1" "$2"; then echo "ok   $3"; else echo "DIFF $3"; diff "$1" "$2" | head -40; fail=1; fi
}
# fresh
node_m "$work/n.db"; dump "$work/n.db" "$work/n.txt"
go_m "$work/g.db"; dump "$work/g.db" "$work/g.txt"
go_m "$work/gn.db"; node_m "$work/gn.db"; dump "$work/gn.db" "$work/gn.txt"
go_m "$work/gg.db"; go_m "$work/gg.db"; dump "$work/gg.db" "$work/gg.txt"
same "$work/n.txt" "$work/g.txt" "fresh: node vs go"
same "$work/n.txt" "$work/gn.txt" "fresh: node vs go-then-node"
same "$work/n.txt" "$work/gg.txt" "fresh: node vs go twice"
# old shape: one fixture, copied for each migrator
go_m "$work/o.db"; "$work/alma-schema" oldfixture "$work/o.db"
for x in on og ogn; do cp "$work/o.db" "$work/$x.db"; done
node_m "$work/on.db"; dump "$work/on.db" "$work/on.txt"
go_m "$work/og.db"; dump "$work/og.db" "$work/og.txt"
go_m "$work/ogn.db"; node_m "$work/ogn.db"; dump "$work/ogn.db" "$work/ogn.txt"
same "$work/on.txt" "$work/og.txt" "old: node vs go"
same "$work/on.txt" "$work/ogn.txt" "old: node vs go-then-node"
gold=$root/server-go/internal/schema/testdata
if [ "${SCHEMA_UPDATE_GOLDEN:-}" = 1 ]; then
	mkdir -p "$gold"; cp "$work/n.txt" "$gold/schema.golden"; cp "$work/on.txt" "$gold/schema-old.golden"
	echo "goldens written"
else
	same "$gold/schema.golden" "$work/n.txt" "golden: fresh"
	same "$gold/schema-old.golden" "$work/on.txt" "golden: old"
fi
exit $fail
