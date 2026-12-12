import { describe, expect, test, vi } from 'vitest';

// Mock Electron's app module before importing mcp-client
vi.mock('./headless/electron-shim', () => ({
    app: {
        getPath: vi.fn(() => '/tmp/test-home'),
    },
}));

// Mock @modelcontextprotocol/sdk to prevent actual MCP client creation
vi.mock('@modelcontextprotocol/sdk/client/index.js', () => ({
    Client: vi.fn(),
}));

vi.mock('@modelcontextprotocol/sdk/client/stdio.js', () => ({
    StdioClientTransport: vi.fn(),
}));

vi.mock('@modelcontextprotocol/sdk/client/sse.js', () => ({
    SSEClientTransport: vi.fn(),
}));

vi.mock('@modelcontextprotocol/sdk/client/streamableHttp.js', () => ({
    StreamableHTTPClientTransport: vi.fn(),
}));

import { toDnsFormat, sanitizeMCPToolName, buildMCPToolId, normalizeMCPToolArgs, mcpSessionFetch } from './mcp-client';
import { runInLlmSession } from './llm-session';

describe('toDnsFormat', () => {
    test('lowercases and replaces non-alphanumeric chars', () => {
        expect(toDnsFormat('MyServer')).toBe('myserver');
        expect(toDnsFormat('My Server')).toBe('my-server');
        expect(toDnsFormat('hello_world')).toBe('hello-world');
    });

    test('collapses multiple hyphens', () => {
        expect(toDnsFormat('a---b')).toBe('a-b');
        expect(toDnsFormat('a   b')).toBe('a-b');
    });

    test('removes leading/trailing hyphens', () => {
        expect(toDnsFormat('-hello-')).toBe('hello');
        expect(toDnsFormat('  hello  ')).toBe('hello');
    });

    test('handles special characters', () => {
        expect(toDnsFormat('server@v2.0')).toBe('server-v2-0');
        expect(toDnsFormat('my.server.name')).toBe('my-server-name');
    });
});

describe('sanitizeMCPToolName', () => {
    test('keeps valid characters unchanged', () => {
        expect(sanitizeMCPToolName('my_tool')).toBe('my_tool');
        expect(sanitizeMCPToolName('myTool-v2')).toBe('myTool-v2');
        expect(sanitizeMCPToolName('tool123')).toBe('tool123');
    });

    test('replaces invalid characters with underscores', () => {
        expect(sanitizeMCPToolName('my tool')).toBe('my_tool');
        expect(sanitizeMCPToolName('my.tool')).toBe('my_tool');
        expect(sanitizeMCPToolName('tool@v2')).toBe('tool_v2');
    });

    test('collapses multiple underscores', () => {
        expect(sanitizeMCPToolName('a___b')).toBe('a_b');
        expect(sanitizeMCPToolName('a...b')).toBe('a_b');
    });

    test('removes leading/trailing underscores', () => {
        expect(sanitizeMCPToolName('_tool_')).toBe('tool');
        expect(sanitizeMCPToolName('.tool.')).toBe('tool');
    });

    test('handles OpenAI OAuth plugin tool names with slashes', () => {
        // This was the original bug: OAuth plugin tool names contain slashes
        expect(sanitizeMCPToolName('oauth/authorize')).toBe('oauth_authorize');
        expect(sanitizeMCPToolName('/api/v1/search')).toBe('api_v1_search');
    });

    test('handles Unicode characters', () => {
        expect(sanitizeMCPToolName('工具名')).toBe('unnamed_tool'); // all chars replaced → falls back to the placeholder name
        expect(sanitizeMCPToolName('tool_名前')).toBe('tool');
    });

    test('output always matches OpenAI tool name regex', () => {
        const testCases = ['simple', 'with spaces', 'with/slashes', 'with.dots', 'MixedCase_tool-v2', 'oauth/callback?code=123', 'a!!!b'];
        const validPattern = /^[a-zA-Z0-9_-]*$/;
        for (const input of testCases) {
            const result = sanitizeMCPToolName(input);
            expect(result).toMatch(validPattern);
        }
    });
});

describe('buildMCPToolId', () => {
    test('combines DNS server name and sanitized tool name', () => {
        expect(buildMCPToolId('MyServer', 'myTool')).toBe('myserver__myTool');
    });

    test('sanitizes both parts', () => {
        expect(buildMCPToolId('My Server', 'my/tool')).toBe('my-server__my_tool');
    });

    test('handles Telegram OAuth plugin scenario', () => {
        // Typical problematic tool name from OAuth-based MCP plugins
        expect(buildMCPToolId('telegram-bot', 'sendMessage')).toBe('telegram-bot__sendMessage');
        expect(buildMCPToolId('Telegram Bot', 'send/message')).toBe('telegram-bot__send_message');
    });

    test('output tool ID is always API-safe', () => {
        const cases = [
            { server: 'OAuth Server', tool: 'oauth/authorize' },
            { server: 'my.server.v2', tool: '/api/search' },
            { server: 'Server (test)', tool: 'tool [beta]' },
        ];
        const validPattern = /^[a-zA-Z0-9_-]+$/;
        for (const { server, tool } of cases) {
            const id = buildMCPToolId(server, tool);
            // The full ID includes __ separator which contains valid chars
            expect(id).toMatch(validPattern);
        }
    });
});

describe('normalizeMCPToolArgs', () => {
    const schema = {
        type: 'object' as const,
        properties: {
            wait_secs: { type: 'integer', format: 'uint64', minimum: 0, default: null },
            channel: { type: 'string' },
        },
    };

    test('turns a stringified integer back into a number for the server', () => {
        expect(normalizeMCPToolArgs(schema, { wait_secs: '60', channel: 'inbox' })).toEqual({ wait_secs: 60, channel: 'inbox' });
    });

    test('leaves well-typed arguments untouched', () => {
        const args = { wait_secs: 60, channel: 'inbox' };
        expect(normalizeMCPToolArgs(schema, args)).toBe(args);
    });

    test('keeps the arguments when the server has no schema', () => {
        const args = { wait_secs: '60' };
        expect(normalizeMCPToolArgs(undefined, args)).toBe(args);
    });
});

describe('mcpSessionFetch (Discord: xinmm)', () => {
    test('names the chat and Alma; a configured header wins', async () => {
        const seen: Headers[] = [];
        const orig = globalThis.fetch;
        globalThis.fetch = (async (_u: unknown, init?: RequestInit) => {
            seen.push(new Headers(init?.headers));
            return new Response('{}');
        }) as typeof fetch;
        try {
            await mcpSessionFetch('http://x/mcp', { headers: { 'X-Magpie-Session': 'fixed' } });
            await runInLlmSession('th-1', () => mcpSessionFetch('http://x/mcp', { headers: { a: 'b' } }));
        } finally {
            globalThis.fetch = orig;
        }
        expect(seen[0].get('user-agent')).toBe('alma');
        expect(seen[0].get('x-session-id')).toBeNull();
        expect(seen[0].get('x-magpie-session')).toBe('fixed');
        expect(seen[1].get('x-session-id')).toBe('th-1');
        expect(seen[1].get('x-magpie-session')).toBe('th-1');
        expect(seen[1].get('a')).toBe('b');
    });
});
