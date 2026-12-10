// Generates server-go/internal/turns/testdata/clean_profiles_fixture.json:
// cleanToolResult (electron/tools/toolResultCleaner.ts) for the compact
// tools whose profile Go took over in G254 (the page reads, the DOM reads,
// the evals on the default profile, a Read an override made compact, a
// plugin tool an override made compact). Go's TestCleanProfilesMatchNode
// replays each case. No spill (ALMA_TOOL_OVERFLOW=0). To regenerate, from
// the repo root:
// `ALMA_TOOL_OVERFLOW=0 npx -y tsx@4 server-go/internal/turns/testdata/clean_profiles_fixture.gen.ts > server-go/internal/turns/testdata/clean_profiles_fixture.json`
import { createHash } from 'node:crypto';
import { cleanToolResult, setToolResultSafetyModeOverride } from '../../../../electron/tools/toolResultCleaner';

setToolResultSafetyModeOverride('Read', 'compact');
setToolResultSafetyModeOverride('plugin_lookup', 'compact');

const lines = (n: number, w: number, tag: string) => Array.from({ length: n }, (_, i) => `${tag} ${i} ` + 'x'.repeat(w)).join('\n');
const results: Record<string, unknown>[] = [
    { title: 'Short page', url: 'https://example.invalid/a', markdown: '# Hello\n\nshort body' },
    { title: 'Long page', url: 'https://example.invalid/b', markdown: lines(2000, 20, 'line'), summary: 's'.repeat(600) },
    { title: 'Wide page', url: 'https://example.invalid/c', markdown: 'w'.repeat(30000) },
    { elements: lines(1800, 30, '[button]'), url: 'https://example.invalid/d' },
    { elements: 'e'.repeat(26000) },
    { result: 'r'.repeat(9000), logs: lines(300, 10, 'log') },
    { result: { rows: Array.from({ length: 200 }, (_, i) => ({ i, name: 'n'.repeat(40) })) } },
    { content: lines(1200, 40, 'src'), totalLines: 1200 },
    { items: Array.from({ length: 50 }, (_, i) => ({ text: 't'.repeat(500 + i) })) },
];
const tools = ['BrowserRead', 'ChromeRelayRead', 'BrowserReadDom', 'ChromeRelayReadDom', 'BrowserEval', 'ChromeRelayEval', 'Read', 'plugin_lookup'];
// The inputs are big, so the fixture keeps their hashes (Go builds the same
// ones) and the cleaned results' hashes and lengths.
const sha = (v: unknown) => createHash('sha256').update(JSON.stringify(v)).digest('hex');
const inputs = results.map(sha);
const cases: { tool: string; input: number; length: number; sha: string }[] = [];
for (const tool of tools) {
    results.forEach((result, input) => {
        const cleaned = cleanToolResult(tool, structuredClone(result));
        cases.push({ tool, input, length: JSON.stringify(cleaned).length, sha: sha(cleaned) });
    });
}
process.stdout.write(JSON.stringify({ inputs, cases }, null, 1) + '\n');
