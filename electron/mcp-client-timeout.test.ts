/* eslint-disable @typescript-eslint/no-explicit-any */
import { afterEach, beforeAll, beforeEach, describe, expect, test, vi } from 'vitest';

// A hub with hundreds of tools can take most of a minute to answer tools/list
// (X: @yulynnlynn: 535 tools, ~45s). Alma gave up after 15s.

vi.mock('./headless/electron-shim', () => ({
    app: {
        getPath: vi.fn(() => '/tmp/test-home'),
    },
}));

type Page = { tools: { name: string; inputSchema: { type: 'object' } }[]; nextCursor?: string };

// The fake server: tools/list answers after `delayMs`, one page per cursor.
const fake = vi.hoisted(() => ({
    delayMs: 0,
    pages: {} as Record<string, Page>,
    listCalls: [] as { params: any; options: any }[],
    connectOptions: undefined as any,
    cached: undefined as any[] | undefined,
}));

function answerLater<T>(value: () => T, delayMs: number, signal?: AbortSignal): Promise<T> {
    return new Promise((resolve, reject) => {
        const timer = setTimeout(() => resolve(value()), delayMs);
        signal?.addEventListener('abort', () => {
            clearTimeout(timer);
            reject(signal.reason);
        });
    });
}

vi.mock('@modelcontextprotocol/sdk/client/index.js', () => ({
    Client: class {
        async connect(_transport: unknown, options?: unknown) {
            fake.connectOptions = options;
        }
        getServerCapabilities() {
            return { tools: {} };
        }
        listTools(params: any, options: any) {
            fake.listCalls.push({ params, options });
            return answerLater(() => fake.pages[params?.cursor ?? ''], fake.delayMs, options?.signal);
        }
        cacheToolMetadata(tools: any[]) {
            fake.cached = tools;
        }
        async close() {}
    },
}));

vi.mock('@modelcontextprotocol/sdk/client/stdio.js', () => ({
    StdioClientTransport: class {
        stderr = null;
    },
}));

vi.mock('@modelcontextprotocol/sdk/client/sse.js', () => ({ SSEClientTransport: vi.fn() }));
vi.mock('@modelcontextprotocol/sdk/client/streamableHttp.js', () => ({ StreamableHTTPClientTransport: vi.fn() }));

import { collectMCPPages, DEFAULT_MCP_LIST_TIMEOUT_SEC, listMCPTools, mcpClientManager, mcpStartupTimeoutSec } from './mcp-client';
import { loadMcpSdk } from './mcp-sdk';
import { Client } from '@modelcontextprotocol/sdk/client/index.js';

const tool = (name: string) => ({ name, inputSchema: { type: 'object' as const } });

function hubTools(n: number) {
    return Array.from({ length: n }, (_, i) => tool(`tool_${i}`));
}

async function startServer(name: string, config: Record<string, unknown>, runForMs: number) {
    const started = (mcpClientManager as any).startServer(name, config) as Promise<void>;
    await vi.advanceTimersByTimeAsync(runForMs);
    await started;
    return mcpClientManager.getStatus().find(s => s.name === name)!;
}

// The SDK's first load is real module I/O, which fake time would run past.
beforeAll(async () => {
    await loadMcpSdk();
});

beforeEach(() => {
    vi.useFakeTimers();
    vi.spyOn(console, 'log').mockImplementation(() => {});
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    vi.spyOn(console, 'error').mockImplementation(() => {});
    fake.delayMs = 0;
    fake.pages = {};
    fake.listCalls = [];
    fake.connectOptions = undefined;
    fake.cached = undefined;
});

afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
});

describe('MCP startup timeout', () => {
    test('a tools/list that takes 45s succeeds with the default timeout', async () => {
        fake.delayMs = 45_000;
        fake.pages[''] = { tools: hubTools(535) };

        const status = await startServer('slow-hub', { command: 'hub' }, 45_000);

        expect(status).toMatchObject({ initialized: true, toolCount: 535 });
        expect(status.lastError).toBeUndefined();
        // The SDK's own per-request timeout (60s by default) is raised too.
        expect(fake.listCalls[0].options.timeout).toBeGreaterThan(DEFAULT_MCP_LIST_TIMEOUT_SEC * 1000);
    });

    test('a tools/list past the SDK default of 60s still succeeds', async () => {
        fake.delayMs = 90_000;
        fake.pages[''] = { tools: hubTools(3) };

        const status = await startServer('slower-hub', { command: 'hub' }, 90_000);

        expect(status).toMatchObject({ initialized: true, toolCount: 3 });
    });

    test('a dead server still fails, naming the real number of seconds', async () => {
        fake.delayMs = 10 * 60_000;
        fake.pages[''] = { tools: hubTools(3) };

        const status = await startServer('dead', { command: 'hub' }, DEFAULT_MCP_LIST_TIMEOUT_SEC * 1000);

        expect(status.initialized).toBe(false);
        expect(status.lastError).toBe(`listTools timeout after ${DEFAULT_MCP_LIST_TIMEOUT_SEC}s`);
        // The request is cancelled, not left running.
        expect(fake.listCalls[0].options.signal.aborted).toBe(true);
    });

    test('startupTimeoutSec in mcp.json is honoured', async () => {
        fake.delayMs = 20_000;
        fake.pages[''] = { tools: hubTools(3) };

        const short = await startServer('short', { command: 'hub', startupTimeoutSec: 5 }, 5_000);
        expect(short.initialized).toBe(false);
        expect(short.lastError).toBe('listTools timeout after 5s');

        const long = await startServer('long', { command: 'hub', startupTimeoutSec: 30 }, 20_000);
        expect(long).toMatchObject({ initialized: true, toolCount: 3 });
    });

    test('the configured timeout covers connect too', async () => {
        fake.pages[''] = { tools: hubTools(1) };

        await startServer('connect', { command: 'hub', startupTimeoutSec: 200 }, 0);

        expect(fake.connectOptions.timeout).toBeGreaterThanOrEqual(200_000);
    });

    test("Codex's startup_timeout_sec works too", async () => {
        fake.delayMs = 20_000;
        fake.pages[''] = { tools: hubTools(3) };

        const status = await startServer('codex-style', { command: 'hub', startup_timeout_sec: 10 }, 10_000);

        expect(status.lastError).toBe('listTools timeout after 10s');
    });
});

describe('mcpStartupTimeoutSec', () => {
    test('reads a positive number of seconds', () => {
        expect(mcpStartupTimeoutSec({ command: 'x' })).toBeUndefined();
        expect(mcpStartupTimeoutSec({ command: 'x', startupTimeoutSec: 90 })).toBe(90);
        expect(mcpStartupTimeoutSec({ command: 'x', startupTimeoutSec: 1.5 })).toBe(1.5);
        expect(mcpStartupTimeoutSec({ command: 'x', startup_timeout_sec: 45 })).toBe(45);
        expect(mcpStartupTimeoutSec({ command: 'x', startupTimeoutSec: 30, startup_timeout_sec: 45 })).toBe(30);
    });

    test('ignores what is not a positive number', () => {
        for (const v of [0, -5, '90', null, Number.NaN, Number.POSITIVE_INFINITY, true]) {
            expect(mcpStartupTimeoutSec({ command: 'x', startupTimeoutSec: v })).toBeUndefined();
        }
        expect(mcpStartupTimeoutSec({ command: 'x', startupTimeoutSec: 'soon', startup_timeout_sec: 45 })).toBe(45);
    });

    test('caps it at a day (setTimeout fires at once past 2^31-1 ms)', () => {
        expect(mcpStartupTimeoutSec({ command: 'x', startupTimeoutSec: 1e9 })).toBe(86_400);
    });
});

describe('tools/list pagination', () => {
    test('every page is fetched and the SDK caches every tool', async () => {
        fake.pages[''] = { tools: [tool('a'), tool('b')], nextCursor: 'p2' };
        fake.pages.p2 = { tools: [tool('c')], nextCursor: 'p3' };
        fake.pages.p3 = { tools: [tool('d')] };
        const client = new (Client as any)();

        const listing = listMCPTools(client, 30);
        await vi.advanceTimersByTimeAsync(10);
        const tools = await listing;

        expect(tools.map(t => t.name)).toEqual(['a', 'b', 'c', 'd']);
        expect(fake.listCalls.map(c => c.params?.cursor)).toEqual([undefined, 'p2', 'p3']);
        expect(fake.cached?.map(t => t.name)).toEqual(['a', 'b', 'c', 'd']);
    });

    test('the timeout covers all pages together', async () => {
        fake.delayMs = 20_000;
        fake.pages[''] = { tools: [tool('a')], nextCursor: 'p2' };
        fake.pages.p2 = { tools: [tool('b')] };

        const status = await startServer('paged', { command: 'hub', startupTimeoutSec: 30 }, 30_000);

        expect(status.lastError).toBe('listTools timeout after 30s');
    });

    test('a cursor seen before ends the listing', async () => {
        const pages = [{ items: [1], nextCursor: 'x' }, { items: [2], nextCursor: 'x' }, { items: [3] }];
        const got = await collectMCPPages(
            async cursor => pages[cursor === undefined ? 0 : 1],
            p => p.items
        );
        expect(got).toEqual([1, 2]);
    });
});
