#!/bin/sh
# Regenerate server-go/internal/settings/agent_defaults.json from
# src/lib/managedAgents.ts (DEFAULT_MANAGED_AGENT_PROFILES), which the Go
# settings port embeds to normalize `agents` exactly as Node does.
#   sh server-go/scripts/gen-agent-defaults.sh          # write the file
#   sh server-go/scripts/gen-agent-defaults.sh --check  # fail when it is stale
# Needs Node 22.18+ (type stripping); run on mac1: mac-run -C <repo> sh ...
set -eu
[ -f server-go/go.mod ] || { echo "run from the repo root"; exit 2; }
out=server-go/internal/settings/agent_defaults.json
tmp=$(mktemp)
node --no-warnings --experimental-strip-types --input-type=module -e "
const m = await import('$(pwd)/src/lib/managedAgents.ts');
process.stdout.write(JSON.stringify(m.DEFAULT_MANAGED_AGENT_PROFILES, null, 1) + '\n');
" >"$tmp"
if [ "${1:-}" = --check ]; then
	if ! cmp -s "$tmp" "$out"; then
		echo "$out is stale: run sh server-go/scripts/gen-agent-defaults.sh"
		rm -f "$tmp"
		exit 1
	fi
	rm -f "$tmp"
	exit 0
fi
mkdir -p "$(dirname "$out")"
mv "$tmp" "$out"
