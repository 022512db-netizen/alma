#!/bin/sh
# Regenerate server-go/internal/compaction/compaction_prompts.json from
# electron/context-compactor.ts: COMPACTION_SYSTEM_PROMPT,
# COMPACTION_UPDATE_SYSTEM_PROMPT, the two summary-request prompts
# buildSummarizationRequest builds (with \u0000FORMATTED\u0000 and
# \u0000PREVIOUS\u0000 where its arguments go) and generateSummaryText's
# output-limit retry, which the Go port of a compaction's summary request
# embeds. The pieces are cut out of the source and evaluated (the module
# itself imports Electron). TestPromptsMatchTS checks the file against the
# TS source without Node.
#   sh server-go/scripts/gen-compaction-prompts.sh          # write the file
#   sh server-go/scripts/gen-compaction-prompts.sh --check  # fail when it is stale
# Needs Node; run on a remote runner: mac-run -C <repo> sh ...
set -eu
[ -f server-go/go.mod ] || { echo "run from the repo root"; exit 2; }
out=server-go/internal/compaction/compaction_prompts.json
tmp=$(mktemp)
node --input-type=module -e "
import fs from 'node:fs';
const src = fs.readFileSync('electron/context-compactor.ts', 'utf8');
function cut(head, end) {
	const i = src.indexOf(head);
	if (i < 0) throw new Error('missing ' + head);
	const j = src.indexOf(end, i + head.length);
	if (j < 0) throw new Error('unterminated ' + head);
	return src.slice(i + head.length, j + end.length);
}
const evalExpr = (code, names = [], args = []) => Function(...names, 'return (' + code + ')')(...args);
const system = evalExpr(cut('const COMPACTION_SYSTEM_PROMPT = ', '\`;').slice(0, -1));
const update = evalExpr(cut('const COMPACTION_UPDATE_SYSTEM_PROMPT = ', '\`;').slice(0, -1));
// buildSummarizationRequest with its TS types stripped, clipping a no-op.
const body = cut('function buildSummarizationRequest(formattedMessages: string, previousSummary: string | null): { instructions: string; prompt: string } {', '\n}\n');
const build = Function('formattedMessages', 'previousSummary', 'COMPACTION_SYSTEM_PROMPT', 'COMPACTION_UPDATE_SYSTEM_PROMPT', 'clipForSummary', 'MAX_SUMMARY_INPUT_TEXT_LENGTH', body.slice(0, -2));
const F = '\u0000FORMATTED\u0000', P = '\u0000PREVIOUS\u0000';
const first = build(F, null, system, update, v => v, 0);
const merge = build(F, P, system, update, v => v, 0);
if (first.instructions !== system || merge.instructions !== update) throw new Error('buildSummarizationRequest picks other instructions');
// generateSummaryText's retry: the instructions suffix and the prompt rewrite.
const retryInstructions = evalExpr(cut('model,\n        \`\${request.instructions}', '\`,').slice(0, -1).replace(/^/, '\`'), [], []);
const rw = /request\.prompt\.replace\(\/(.+?)\/, '([^']*)'\)/.exec(cut('const retry = await streamSummary(', ');'));
if (!rw) throw new Error('missing the retry prompt rewrite');
process.stdout.write(JSON.stringify({ system, update, firstPrompt: first.prompt, mergePrompt: merge.prompt, retryInstructionsSuffix: retryInstructions, retryPromptFrom: rw[1], retryPromptTo: rw[2] }, null, 1) + '\n');
" >"$tmp"
if [ "${1:-}" = --check ]; then
	if ! cmp -s "$tmp" "$out"; then
		echo "$out is stale: run sh server-go/scripts/gen-compaction-prompts.sh"
		rm -f "$tmp"
		exit 1
	fi
	rm -f "$tmp"
	exit 0
fi
mkdir -p "$(dirname "$out")"
mv "$tmp" "$out"
