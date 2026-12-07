/**
 * go-bridge(turns) G35: what a turn's MCP tools are in Node, for Go's copy
 * (server-go/internal/server/g35_mcpdefs.go, turnprep priceMCP,
 * turns/mcp_validate.go): toolSchemas' wire entries with mcpDirect,
 * compactOverheadForWire's price of each, and the AI SDK's parse of tool
 * inputs against getMCPToolSet's zod. Recorded in
 * server-go/internal/server/testdata/g35_mcp.json, which the Go tests read;
 * `G35_GOLDEN_UPDATE=1` rewrites it, otherwise Node's live answers must equal
 * it byte for byte.
 */
import fs from 'fs';
import os from 'os';
import path from 'path';
import { safeParseJSON } from '@ai-sdk/provider-utils';
import { describe, expect, it, vi } from 'vitest';

vi.mock('./headless/electron-shim', () => ({
    app: { getPath: () => os.tmpdir(), getAppPath: () => process.cwd(), isPackaged: false, getVersion: () => '0.0.0', on: () => {} },
    safeStorage: { isEncryptionAvailable: () => false },
    shell: {},
    BrowserWindow: class {},
    ...Object.fromEntries(
        ['keychainSafeStorage', 'ipcMain', 'nativeImage', 'Notification', 'net', 'session', 'dialog', 'clipboard', 'screen', 'systemPreferences', 'desktopCapturer', 'webContents', 'Menu', 'Tray', 'globalShortcut', 'powerMonitor', 'nativeTheme', 'protocol', 'utilityProcess', 'crashReporter', 'contextBridge', 'ipcRenderer'].map(k => [k, undefined])
    ),
}));
vi.mock('@modelcontextprotocol/sdk/client/index.js', () => ({ Client: vi.fn() }));
vi.mock('@modelcontextprotocol/sdk/client/stdio.js', () => ({ StdioClientTransport: vi.fn() }));
vi.mock('@modelcontextprotocol/sdk/client/sse.js', () => ({ SSEClientTransport: vi.fn() }));
vi.mock('@modelcontextprotocol/sdk/client/streamableHttp.js', () => ({ StreamableHTTPClientTransport: vi.fn() }));

import { compactOverheadForWire, toolSchemas } from './go-turn-bridge';
import { buildMCPToolId, mcpClientManager } from './mcp-client';
import { getToolResultSafetyMode } from './tools/toolResultCleaner';
import { normalizeToolSchemas } from './turn-tools-schema';

const GOLDEN = path.join(__dirname, '..', 'server-go', 'internal', 'server', 'testdata', 'g35_mcp.json');

const SERVERS = [
    {
        name: 'Files Hub',
        tools: [
            {
                name: 'search',
                description: 'Search the 文档 "index".\n\tFast 🔍',
                inputSchema: {
                    type: 'object',
                    properties: {
                        query: { type: 'string', description: '查询 "q" 🔍\n' },
                        limit: { type: 'integer', description: 'max hits' },
                        mode: { type: 'string', enum: ['fast', 'deep'], description: 'dropped' },
                        tags: { type: 'array', items: { type: 'string' } },
                        filters: { type: 'object', properties: { since: { type: 'number' }, flag: { type: 'boolean' } }, required: ['since'] },
                        meta: { type: 'object' },
                        anything: { description: 'untyped' },
                        nil: { type: 'null' },
                        rows: { type: 'array' },
                    },
                    required: ['query', 'anything', 'missing'],
                },
            },
            { name: 'ping', inputSchema: { type: 'object' } },
            { name: 'num keys', description: 'keys', inputSchema: { type: 'object', properties: { a: { type: 'number' }, '2': { type: 'string' } }, required: ['2'] } },
        ],
        resources: [],
    },
    {
        name: 'web',
        tools: [{ name: 'fetch', description: 'Fetch 🌐 a page', inputSchema: { type: 'object', properties: { url: { type: 'string', description: 'URL' } }, required: ['url'] } }],
        resources: [{ uri: 'x://a', name: 'a' }],
    },
];

// [tool (server/name, or a resource tool), input JSON]
const CASES: Array<[string, string]> = [
    ['Files Hub/search', '{"query":"q","anything":1}'],
    ['Files Hub/search', '{"query":"q"}'],
    ['Files Hub/search', '{"query":1,"anything":1}'],
    ['Files Hub/search', '{"anything":1}'],
    [
        'Files Hub/search',
        '{"extra":2,"query":"q","anything":null,"limit":3,"mode":"fast","tags":["a"],"filters":{"x":1,"since":1.5,"flag":true},"meta":{"k":[1],"j":{"x":null}},"nil":null,"rows":[1,"a",{}]}',
    ],
    ['Files Hub/search', '{"query":"q","anything":1,"limit":1.5}'],
    ['Files Hub/search', '{"query":"q","anything":1,"limit":9007199254740991}'],
    ['Files Hub/search', '{"query":"q","anything":1,"limit":9007199254740992}'],
    ['Files Hub/search', '{"query":"q","anything":1,"limit":-0}'],
    ['Files Hub/search', '{"query":"q","anything":1,"limit":1e400}'],
    ['Files Hub/search', '{"query":"q","anything":1,"mode":"slow"}'],
    ['Files Hub/search', '{"query":"q","anything":1,"tags":[1]}'],
    ['Files Hub/search', '{"query":"q","anything":1,"tags":"a"}'],
    ['Files Hub/search', '{"query":"q","anything":1,"filters":{}}'],
    ['Files Hub/search', '{"query":"q","anything":1,"filters":null}'],
    ['Files Hub/search', '{"query":"q","anything":1,"meta":"x"}'],
    ['Files Hub/search', '{"query":"q","anything":1,"meta":[]}'],
    ['Files Hub/search', '{"query":"q","anything":1,"meta":null}'],
    ['Files Hub/search', '{"query":"q","anything":1,"meta":{"__proto__":{"a":1}}}'],
    ['Files Hub/search', '{"query":"q","anything":1,"nil":0}'],
    ['Files Hub/search', '[]'],
    ['Files Hub/search', '"s"'],
    ['Files Hub/search', 'null'],
    ['Files Hub/ping', '{}'],
    ['Files Hub/ping', '{"a":1}'],
    ['Files Hub/num keys', '{"a":1e2,"2":"x"}'],
    ['Files Hub/num keys', '{"a":"1","2":"x"}'],
    ['web/fetch', '{"url":"https://example.com"}'],
    ['mcp_read_resource', '{"server_name":"web","uri":"x://a"}'],
    ['mcp_read_resource', '{"uri":"x://a"}'],
    ['mcp_list_resources', '{}'],
    ['mcp_list_resources', '{"server_name":3}'],
];

describe('MCP tools of a Go-composed turn', () => {
    it('match g35_mcp.json', async () => {
        const servers = (mcpClientManager as any).servers as Map<string, unknown>;
        servers.clear();
        for (const s of SERVERS) servers.set(s.name, { name: s.name, tools: s.tools, resources: s.resources, resourceTemplates: [], initialized: true });
        const tools = normalizeToolSchemas({ ...mcpClientManager.getMCPToolSet(), ...mcpClientManager.getMCPResourceToolSet() });
        const defs = await toolSchemas(tools, name => getToolResultSafetyMode(name));
        const prices = (compactOverheadForWire({ selectedTools: tools, systemPrompt: '' } as any) as any).tools;
        const cases = [];
        for (const [ref, input] of CASES) {
            const at = ref.indexOf('/');
            const name = at < 0 ? ref : buildMCPToolId(ref.slice(0, at), ref.slice(at + 1));
            const r = await safeParseJSON({ text: input, schema: (tools as any)[name].inputSchema });
            cases.push(r.success ? { tool: name, input, ok: true, out: JSON.stringify(r.value) } : { tool: name, input, ok: false });
        }
        servers.clear();
        const got = JSON.stringify({ servers: SERVERS, defs, prices, cases }, null, 2) + '\n';
        if (process.env.G35_GOLDEN_UPDATE === '1') {
            fs.mkdirSync(path.dirname(GOLDEN), { recursive: true });
            fs.writeFileSync(GOLDEN, got);
        }
        expect(got).toBe(fs.readFileSync(GOLDEN, 'utf8'));
    });
});
