#!/bin/sh
# Regenerate server-go/internal/modelcaps/testdata/caps_golden.json: the
# answers of electron/model-capabilities.ts (and aihubmix-model-catalog.ts)
# to testdata/caps_cases.json, which modelcaps' golden test checks the Go
# port against. The database and the network are stubbed: models.dev and
# the AIHubMix catalog answer with the cases' feeds ("feed"), or reject
# ("offline").
#   sh server-go/scripts/gen-modelcaps-golden.sh >server-go/internal/modelcaps/testdata/caps_golden.json
# Needs esbuild on NODE_PATH; run on mac1 or mac2:
#   mac-run -C <repo> sh -c 'NODE_PATH=$HOME/alma-srv-f2/node_modules sh server-go/scripts/gen-modelcaps-golden.sh'
set -eu
[ -f server-go/go.mod ] || { echo "run from the repo root" >&2; exit 2; }
node --input-type=module -e "
import { createRequire } from 'node:module';
import fs from 'node:fs';
const require = createRequire(process.env.NODE_PATH.split(':')[0] + '/');
const esbuild = require('esbuild');
const stubs = {
	'./database-sqlite': 'export const databaseService = globalThis.__capsDB;',
	'./network': 'export const networkFetch = (url, init) => globalThis.__capsFetch(url, init);',
	'./auth-endpoint': 'export const authEndpoint = url => url; export const authTesting = () => false;',
	'../src/lib/aihubmix': \"export const AIHUBMIX_REQUEST_ROOT_URL = 'https://api.inferera.com';\",
};
const built = await esbuild.build({
	entryPoints: ['$(pwd)/electron/model-capabilities.ts'],
	bundle: true, format: 'esm', platform: 'node', write: false, logLevel: 'silent',
	plugins: [{ name: 'stubs', setup(b) {
		b.onResolve({ filter: /.*/ }, a => (a.path in stubs ? { path: a.path, namespace: 'stub' } : undefined));
		b.onLoad({ filter: /.*/, namespace: 'stub' }, a => ({ contents: stubs[a.path], loader: 'js' }));
	} }],
});
const code = built.outputFiles[0].text;
const cases = JSON.parse(fs.readFileSync('server-go/internal/modelcaps/testdata/caps_cases.json', 'utf8'));
console.log = console.warn = console.error = () => {};
const out = {};
let n = 0;
for (const scenario of ['feed', 'offline']) {
	const rows = new Map();
	globalThis.__capsDB = {
		getAllModelCapabilitiesCache: () => [...rows.values()].map(r => ({ id: r.id, capabilities: JSON.parse(r.capabilities), fetchedAt: r.fetchedAt })),
		getModelCapabilitiesFromCache: id => (rows.has(id) ? { id, capabilities: JSON.parse(rows.get(id).capabilities) } : undefined),
		bulkSetModelCapabilitiesCache: (entries, fetchedAt) => {
			for (const e of entries) rows.set(e.modelId, { id: e.modelId, capabilities: JSON.stringify(e.capabilities), fetchedAt });
		},
	};
	globalThis.__capsFetch = async url => {
		if (scenario === 'offline') throw new TypeError('fetch failed');
		if (url === 'https://models.dev/api.json') return new Response(JSON.stringify(cases.modelsDev));
		if (url === 'https://api.inferera.com/api/v1/models') return new Response(JSON.stringify(cases.aihubmix));
		throw new Error('unexpected fetch ' + url);
	};
	const caps = await import('data:text/javascript;base64,' + Buffer.from(code + '\n//' + n++).toString('base64'));
	await caps.initializeCapabilitiesCache();
	// The AIHubMix catalog is read through the module the bundle holds: a
	// first async aihubmix lookup prewarms it, as the startup does.
	await caps.getModelCapabilities('prewarm', 'aihubmix');
	const persisted = [...rows.values()].map(r => [r.id, r.capabilities]);
	for (const [id, c] of cases.dbRows) rows.set(id, { id, capabilities: JSON.stringify(c), fetchedAt: '2020-01-01T00:00:00.000Z' });
	const results = [];
	for (const op of cases.ops) {
		let v;
		try {
			switch (op.fn) {
				case 'forApi': v = await caps.getModelCapabilitiesForApi(op.modelId, op.providerType || undefined); break;
				case 'forApiSync': v = caps.getModelCapabilitiesForApiSync(op.modelId, op.providerType || undefined); break;
				case 'withOverrides': v = await caps.getModelCapabilitiesWithOverrides(op.modelId, op.providerType || undefined, op.options); break;
				case 'withOverridesSync': v = caps.getModelCapabilitiesWithOverridesSync(op.modelId, op.providerType || undefined, op.options); break;
				case 'pricing': v = await caps.getModelPricing(op.modelId, op.providerType || undefined); break;
			}
			results.push(v === undefined ? null : JSON.parse(JSON.stringify(v)));
		} catch (e) {
			results.push({ __error: String(e) });
		}
	}
	out[scenario] = { persisted, results };
}
process.stdout.write(JSON.stringify(out) + '\n');
"
