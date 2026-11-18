#!/bin/sh
# Regenerate server-go/internal/subagentprompt/subagent_prompts.json from
# electron/tools/agentExecutor.ts (SUBAGENT_SYSTEM_PROMPTS and
# SUBAGENT_TOOL_SETS), which the Go port of a Task subagent's system prompt
# embeds. The object literals are cut out of the source and evaluated (the
# module itself imports Electron). TestPromptsMatchTS checks the file
# against the TS source without Node.
#   sh server-go/scripts/gen-subagent-prompts.sh          # write the file
#   sh server-go/scripts/gen-subagent-prompts.sh --check  # fail when it is stale
# Needs Node; run on a remote runner: mac-run -C <repo> sh ...
set -eu
[ -f server-go/go.mod ] || { echo "run from the repo root"; exit 2; }
out=server-go/internal/subagentprompt/subagent_prompts.json
tmp=$(mktemp)
node --input-type=module -e "
import fs from 'node:fs';
const src = fs.readFileSync('electron/tools/agentExecutor.ts', 'utf8');
function literal(head) {
	const i = src.indexOf(head);
	if (i < 0) throw new Error('missing ' + head);
	const start = i + head.length;
	const end = src.indexOf('\n};\n', start);
	if (end < 0) throw new Error('unterminated ' + head);
	return Function('return (' + src.slice(start, end + 2) + ')')();
}
const prompts = literal('const SUBAGENT_SYSTEM_PROMPTS: Record<SubagentType, string> = ');
const toolSets = literal('const SUBAGENT_TOOL_SETS: Record<SubagentType, (keyof typeof builtInTools)[]> = ');
process.stdout.write(JSON.stringify({ prompts, toolSets }, null, 1) + '\n');
" >"$tmp"
if [ "${1:-}" = --check ]; then
	if ! cmp -s "$tmp" "$out"; then
		echo "$out is stale: run sh server-go/scripts/gen-subagent-prompts.sh"
		rm -f "$tmp"
		exit 1
	fi
	rm -f "$tmp"
	exit 0
fi
mkdir -p "$(dirname "$out")"
mv "$tmp" "$out"
