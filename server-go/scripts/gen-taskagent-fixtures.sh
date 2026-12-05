#!/bin/sh
# Regenerate server-go/internal/settings/testdata/taskagent_fixtures.json:
# subagentsEnabled / resolveManagedAgentProfile
# (electron/tools/managedAgents.ts, whose database read is replaced by each
# case's stored `agents`) and resolveTaskModel over shared/lib/managedAgents.ts,
# for TestTaskAgentFixtures.
#   sh server-go/scripts/gen-taskagent-fixtures.sh          # write the file
#   sh server-go/scripts/gen-taskagent-fixtures.sh --check  # fail when it is stale
# Needs Node 22.18+ (type stripping); run on a remote runner.
set -eu
[ -f server-go/go.mod ] || { echo "run from the repo root"; exit 2; }
out=server-go/internal/settings/testdata/taskagent_fixtures.json
tmp=$(mktemp)
node --no-warnings --experimental-strip-types --input-type=module -e "
const m = await import('$(pwd)/shared/lib/managedAgents.ts');
const custom = {
	profiles: [
		{ id: 'developer', name: 'Dev Lead', model: '  prov:pinned-model  ', reasoningEffort: 'high' },
		{ id: 'ghost', name: 'Ghost', enabled: false },
		{ name: 'Pin Blank', model: '   ', reasoningEffort: 'bogus' },
		{ id: 'Mixed Case', executionMode: 'Explore' },
	],
};
const cases = [
	{ name: 'defaults', agents: null, ids: ['developer', 'Developer', ' designer ', 'nope', '!!!'] },
	{ name: 'disabled', agents: { enabled: false }, ids: ['developer'] },
	{ name: 'subagents off', agents: { subagents: false }, ids: ['developer'] },
	{ name: 'custom', agents: custom, ids: ['developer', 'ghost', 'pin-blank', 'Pin Blank', 'mixed-case', 'Mixed Case', 'designer'] },
];
const agents = [];
for (const c of cases) {
	// getManagedAgentsSettings: stored.agents || defaults, normalized.
	const settings = m.normalizeManagedAgentsSettings(c.agents || m.createDefaultManagedAgentsSettings());
	for (const agentId of c.ids) {
		let profile = null;
		if (settings.enabled) {
			const p = m.getManagedAgentById(settings, agentId);
			if (p && p.enabled) profile = { id: p.id, name: p.name, executionMode: p.executionMode, model: p.model ?? null, reasoningEffort: p.reasoningEffort ?? null };
		}
		agents.push({ case: c.name, agents: c.agents, agentId, subagents: settings.subagents, profile });
	}
}
const models = [];
for (const [requested, pinned] of [[undefined, undefined], ['a:b', undefined], ['  a:b  ', undefined], ['   ', undefined], ['a:b', 'p:q'], ['a:b', '  p:q '], ['a:b', '  '], [undefined, 'p:q'], [' a:b﻿', undefined], ['\u0085a:b', undefined]]) {
	const r = m.resolveTaskModel(requested, pinned);
	models.push({ requested: requested ?? null, pinned: pinned ?? null, model: r.model ?? null, fromCaller: r.fromCaller });
}
process.stdout.write(JSON.stringify({ agents, models }, null, 1) + '\n');
" >"$tmp"
if [ "${1:-}" = --check ]; then
	if ! cmp -s "$tmp" "$out"; then
		echo "$out is stale: run sh server-go/scripts/gen-taskagent-fixtures.sh"
		rm -f "$tmp"
		exit 1
	fi
	rm -f "$tmp"
	exit 0
fi
mkdir -p "$(dirname "$out")"
mv "$tmp" "$out"
