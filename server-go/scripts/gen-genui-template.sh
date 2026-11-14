#!/bin/sh
# Regenerate server-go/internal/genui/template.json from
# src/components/generative-ui/assemble-document.ts: the document
# assembleDocument(html, isDark) builds around html, as a prefix and a
# suffix per theme, which the Go port of POST /api/generative-ui/document
# embeds.
#   sh server-go/scripts/gen-genui-template.sh          # write the file
#   sh server-go/scripts/gen-genui-template.sh --check  # fail when it is stale
# Needs Node 22.18+ (type stripping); run on mac1: mac-run -C <repo> sh ...
set -eu
[ -f server-go/go.mod ] || { echo "run from the repo root"; exit 2; }
out=server-go/internal/genui/template.json
tmp=$(mktemp)
node --no-warnings --experimental-strip-types --input-type=module -e "
const m = await import('$(pwd)/src/components/generative-ui/assemble-document.ts');
const marker = '\u0000ALMA-GENUI-MARKER\u0000';
const out = {};
for (const [name, dark] of [['light', false], ['dark', true]]) {
	const doc = m.assembleDocument(marker, dark);
	const parts = doc.split(marker);
	if (parts.length !== 2) throw new Error(name + ': the html appears ' + (parts.length - 1) + ' times');
	out[name] = { prefix: parts[0], suffix: parts[1] };
}
process.stdout.write(JSON.stringify(out, null, 1) + '\n');
" >"$tmp"
if [ "${1:-}" = --check ]; then
	if ! cmp -s "$tmp" "$out"; then
		echo "$out is stale: run sh server-go/scripts/gen-genui-template.sh"
		rm -f "$tmp"
		exit 1
	fi
	rm -f "$tmp"
	exit 0
fi
mkdir -p "$(dirname "$out")"
mv "$tmp" "$out"
