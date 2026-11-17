import { readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';

// The contract Go's headless WebFetch/WebSearch (server-go/internal/turns
// native_webfetch.go, native_websearch.go) is held to: each case's network
// is a table of canned responses, and the expected output is what these
// Node tools return for it. UPDATE_WEB_CONTRACT=1 rewrites the expectations;
// web_contract_test.go replays the same cases against Go.
const fetchMock = vi.hoisted(() => vi.fn());
vi.mock('../network', async importOriginal => ({
    ...(await importOriginal<typeof import('../network')>()),
    networkFetch: fetchMock,
}));

import { webFetchTool } from './webFetch';
import { webSearchTool } from './webSearch';

type Route = { status: number; statusText: string; contentType: string | null; body: string; finalUrl?: string };
type Case = {
    name: string;
    tool: 'WebSearch' | 'WebFetch';
    input: Record<string, unknown>;
    messages?: unknown[];
    routes: Record<string, Route>;
    expected?: { output?: string; error?: string };
};

const FIXTURE = path.join(__dirname, '../../server-go/internal/turns/testdata/web_contract.json');
const cases: Case[] = JSON.parse(readFileSync(FIXTURE, 'utf8'));
const update = process.env.UPDATE_WEB_CONTRACT === '1';

/** Timestamps are the only nondeterminism. */
const normalizeContractOutput = (s: string) => s.replace(/"(fetchedAt|retrievedAt)":"[^"]*"/g, '"$1":"<t>"');

describe('web tools contract (headless)', () => {
    const prevHeadless = process.env.ALMA_HEADLESS;
    beforeAll(() => {
        process.env.ALMA_HEADLESS = '1';
        vi.useFakeTimers({ toFake: ['Date'] });
        vi.setSystemTime(new Date('2026-06-15T12:00:00Z'));
    });
    afterAll(() => {
        vi.useRealTimers();
        if (prevHeadless === undefined) delete process.env.ALMA_HEADLESS;
        else process.env.ALMA_HEADLESS = prevHeadless;
        if (update) writeFileSync(FIXTURE, JSON.stringify(cases, null, 1) + '\n');
    });

    for (const c of cases) {
        it(c.name, async () => {
            const missing: string[] = [];
            fetchMock.mockReset();
            fetchMock.mockImplementation(async (url: string) => {
                const r = c.routes[url];
                if (!r) {
                    missing.push(url);
                    throw new TypeError('fetch failed');
                }
                const headers: Record<string, string> = {};
                if (r.contentType !== null) headers['content-type'] = r.contentType;
                // Bytes, so no content-type is made up for a route that sends none.
                const res = new Response(new TextEncoder().encode(r.body), { status: r.status, statusText: r.statusText, headers });
                Object.defineProperty(res, 'url', { value: r.finalUrl ?? url });
                return res;
            });
            const tool = (c.tool === 'WebSearch' ? webSearchTool : webFetchTool) as any;
            let got: { output?: string; error?: string };
            try {
                const out = await tool.execute(c.input, { toolCallId: 'call', messages: c.messages ?? [] });
                got = { output: normalizeContractOutput(JSON.stringify(out)) };
            } catch (error) {
                got = { error: (error as Error).message };
            }
            expect(missing).toEqual([]);
            if (update) c.expected = got;
            else expect(got).toEqual(c.expected);
        });
    }
});
