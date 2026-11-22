#!/bin/sh
# Regenerate server-go/internal/turntools/builtin_tool_tokens.json (G7 step 2):
# each built-in tool's [units, cjk] as compactOverheadForWire prices it, with
# the catalog digest it was recorded against. Run after a built-in tool's
# description or schema changes (turn-tool-tokens.golden.test.ts and
# turntools.TestBuiltinTokensMatchCatalog fail until then); regenerate
# builtin_tools.json first (TURN_TOOLS_GOLDEN_UPDATE=1 on
# electron/turn-tools.golden.test.ts) when the catalog moved too.
#   sh server-go/scripts/gen-tool-tokens.sh
# Runs vitest: on mac1, mac2 or WSL (mac-run -C <repo> sh server-go/scripts/gen-tool-tokens.sh),
# then copy the file back to the local tree.
set -eu
[ -f server-go/go.mod ] || { echo "run from the repo root" >&2; exit 2; }
TOOL_TOKENS_GOLDEN_UPDATE=1 npx vitest run electron/turn-tool-tokens.golden.test.ts
npx vitest run electron/turn-tool-tokens.golden.test.ts electron/turn-tools.golden.test.ts
