#!/usr/bin/env node
// A tiny stdio MCP server for the contract suite (no dependencies):
// newline-delimited JSON-RPC 2.0 on stdin/stdout.
//
// Tools:      echo {text} -> "echo: <text>"; touch_resources {} -> sends
//             notifications/resources/list_changed.
// Resources:  ct://doc/hello (text), ct://doc/blob (blob); one template
//             ct://doc/{name}. resources/subscribe answers {} and then sends
//             notifications/resources/updated for the uri.
// argv[2], when given, prefixes tool/resource names so two instances differ.
// argv[3] === 'b7' adds the B7 turn tools (b7Tools below): results of every
// shape an MCP tool returns to a turn. argv[3] === 'aimodel' adds
// aimodel_pdf instead: an embedded PDF of 48000 base64 chars (the
// turnaimodel contract's wire-safe compaction estimate).
import { createInterface } from 'node:readline';

const tag = process.argv[2] || 'ct';
const b7 = process.argv[3] === 'b7';
const aimodel = process.argv[3] === 'aimodel';
const send = msg => process.stdout.write(JSON.stringify({ jsonrpc: '2.0', ...msg }) + '\n');
const notify = (method, params) => send({ method, params });

const resources = [
    { uri: 'ct://doc/hello', name: `${tag}-hello`, title: 'Hello', description: 'A text resource', mimeType: 'text/plain' },
    { uri: 'ct://doc/blob', name: `${tag}-blob`, description: 'A blob resource', mimeType: 'application/octet-stream' },
];

// A 1x1 PNG.
const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==';
const longText = Array.from({ length: 400 }, (_, i) => `line ${i} ${'x'.repeat(40)} ünï ${i % 7}`).join('\n');
const b7Tools = {
    b7_count: {
        description: 'Count (an integer the model may send as a string)',
        inputSchema: { type: 'object', properties: { n: { type: 'integer' }, label: { type: 'string' } }, required: ['n'] },
        call: a => ({ content: [{ type: 'text', text: `n=${typeof a?.n}:${a?.n} label=${a?.label}` }] }),
    },
    b7_image: { call: () => ({ content: [{ type: 'text', text: 'an image:' }, { type: 'image', data: png, mimeType: 'image/png' }] }) },
    b7_embedded: {
        call: () => ({
            content: [
                { type: 'resource', resource: { uri: 'ct://doc/hello', mimeType: 'text/plain', text: 'embedded body' } },
                { type: 'resource', resource: { uri: 'ct://doc/blob', mimeType: 'application/pdf', blob: Buffer.from('%PDF-ct').toString('base64') } },
                { type: 'resource_link', uri: 'ct://doc/linked', name: 'linked' },
                { type: 'audio', data: 'AAAA', mimeType: 'audio/wav' },
            ],
        }),
    },
    b7_long: { call: () => ({ content: [{ type: 'text', text: `\u001b[31mred\u001b[0m\r\n${longText}` }] }) },
    b7_empty: { call: () => ({ content: [] }) },
    b7_structured: { call: () => ({ content: [{ type: 'text', text: '{"a":1}' }], structuredContent: { a: 1 }, _meta: { x: 'y' } }) },
    b7_fail: { call: () => ({ content: [{ type: 'text', text: 'it failed (isError)' }], isError: true }) },
    b7_rpc_error: {
        call: () => {
            throw { code: -32602, message: 'bad b7 args' };
        },
    },
    b7_secret: { call: () => ({ content: [{ type: 'text', text: 'here: api_key = "sk-ct0123456789abcdefghijklmnopqrstuvwxyz"' }] }) },
};
const aimodelTools = {
    aimodel_pdf: {
        call: () => ({
            content: [
                { type: 'text', text: 'the report:' },
                { type: 'resource', resource: { uri: 'ct://doc/report', mimeType: 'application/pdf', blob: Buffer.alloc(36000, 'ct-pdf ').toString('base64') } },
            ],
        }),
    },
};
// argv[3] === 'schema': inputSchemas of every shape jsonSchemaToZod reads
// (GET /api/tools/list's MCP schemas, G22).
const schemaTools = {
    schema_rich: {
        description: 'Every schema shape',
        inputSchema: {
            type: 'object',
            properties: {
                s: { type: 'string', description: 'a string' },
                plain: { type: 'string' },
                e: { type: 'string', enum: ['a', 'b'], description: 'dropped by z.enum' },
                n: { type: 'number', description: 'a number' },
                i: { type: 'integer' },
                b: { type: 'boolean', description: 'dropped by z.boolean' },
                z: { type: 'null' },
                list: { type: 'array', items: { type: 'object', properties: { k: { type: 'string' } }, required: ['k'] } },
                anyList: { type: 'array' },
                obj: { type: 'object', properties: { deep: { type: 'integer', description: 'deep' } } },
                bag: { type: 'object' },
                untyped: { description: 'no type' },
                odd: { type: 'date' },
                '1': { type: 'string' },
            },
            required: ['s', 'list', 'missing'],
        },
        call: () => ({ content: [{ type: 'text', text: 'rich' }] }),
    },
    schema_bare: { description: '', inputSchema: { type: 'object' }, call: () => ({ content: [] }) },
};
const extraTools = b7 ? b7Tools : aimodel ? aimodelTools : process.argv[3] === 'schema' ? schemaTools : {};

const handlers = {
    initialize: p => ({
        protocolVersion: p?.protocolVersion || '2025-06-18',
        capabilities: { tools: {}, resources: { subscribe: true, listChanged: true } },
        serverInfo: { name: `ct-mcp-${tag}`, version: '1.0.0' },
    }),
    ping: () => ({}),
    'tools/list': () => ({
        tools: [
            {
                name: 'echo',
                description: `Echo the text back (${tag})`,
                inputSchema: { type: 'object', properties: { text: { type: 'string' } }, required: ['text'] },
            },
            { name: 'touch_resources', description: 'Announce a resource list change', inputSchema: { type: 'object', properties: {} } },
            ...Object.entries(extraTools).map(([name, t]) => ({
                name,
                description: t.description ?? name,
                inputSchema: t.inputSchema || { type: 'object', properties: {} },
            })),
        ],
    }),
    'tools/call': p => {
        if (Object.hasOwn(extraTools, p?.name)) return extraTools[p.name].call(p.arguments);
        if (p?.name === 'echo') return { content: [{ type: 'text', text: `echo: ${p.arguments?.text ?? ''}` }] };
        if (p?.name === 'touch_resources') {
            setTimeout(() => notify('notifications/resources/list_changed', {}), 20);
            return { content: [{ type: 'text', text: 'touched' }] };
        }
        return { content: [{ type: 'text', text: `unknown tool ${p?.name}` }], isError: true };
    },
    'resources/list': () => ({ resources }),
    'resources/templates/list': () => ({
        resourceTemplates: [{ uriTemplate: 'ct://doc/{name}', name: `${tag}-doc`, description: 'Any doc', mimeType: 'text/plain' }],
    }),
    'resources/read': p => {
        if (p?.uri === 'ct://doc/hello') return { contents: [{ uri: p.uri, mimeType: 'text/plain', text: `hello from ${tag}` }] };
        if (p?.uri === 'ct://doc/blob') return { contents: [{ uri: p.uri, mimeType: 'application/octet-stream', blob: Buffer.from('ct-blob').toString('base64') }] };
        if (p?.uri === 'ct://doc/empty') return { contents: [] };
        throw { code: -32002, message: `Resource not found: ${p?.uri}` };
    },
    'resources/subscribe': p => {
        setTimeout(() => notify('notifications/resources/updated', { uri: p?.uri }), 50);
        return {};
    },
    'resources/unsubscribe': () => ({}),
};

createInterface({ input: process.stdin }).on('line', line => {
    let msg;
    try {
        msg = JSON.parse(line);
    } catch {
        return;
    }
    if (msg.id === undefined || msg.id === null) return; // a notification
    const h = handlers[msg.method];
    if (!h) return send({ id: msg.id, error: { code: -32601, message: `Method not found: ${msg.method}` } });
    try {
        send({ id: msg.id, result: h(msg.params) });
    } catch (e) {
        send({ id: msg.id, error: { code: e?.code ?? -32603, message: e?.message ?? String(e) } });
    }
});
