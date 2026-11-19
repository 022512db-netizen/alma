// Generates middleware-corpus.json: what the real @ai-sdk-tool/parser 5.1.4
// hermesToolMiddleware does to a call's params (transformParams) and to its
// stream (wrapStream), for middleware_test.go.
//
// Run from the repository root (after pnpm install):
//   node server-go/internal/hermes/testdata/gen-middleware.mjs > server-go/internal/hermes/testdata/middleware-corpus.json
//
// Each case: {name, tools, toolChoice, prompt, parts, outPrompt, outTools,
// outToolChoice, outParts}. outParts drop usage; ids (id, toolCallId) are
// renamed id1, id2, ... by first appearance, since the middleware makes new
// ones at random.
import { hermesToolMiddleware } from '@ai-sdk-tool/parser';

const echo = {
    type: 'function',
    name: 'echo',
    description: 'Echo text back.',
    inputSchema: { type: 'object', properties: { text: { type: 'string', description: '  The text.  ' } }, required: ['text'] },
};
const count = {
    type: 'function',
    name: 'count',
    inputSchema: {
        type: 'object',
        properties: {
            n: { type: 'integer' },
            label: { type: 'string' },
            tags: { type: 'array', items: { type: 'string' } },
            any: { type: ['string', 'number'] },
            map: { type: 'object', additionalProperties: { type: 'boolean' } },
            flag: { type: 'boolean' },
            ratio: { type: 'number' },
            raw: {},
        },
    },
    inputExamples: [{ input: { n: 1, label: 'one' } }, { input: undefined }, { input: { n: 2 } }],
};
const bare = { type: 'function', name: 'bare', description: 'No properties.', inputSchema: { type: 'object' } };
const webSearch = { type: 'provider', id: 'openai.web_search', name: 'web_search', args: {} };
const noName = { type: 'provider', id: 'x.thing', args: {} };

const tools = [echo, count];

function textStream(text, n, finish = { unified: 'stop', raw: 'stop' }, opts = {}) {
    const parts = [];
    if (!opts.noStreamStart) parts.push({ type: 'stream-start', warnings: [] });
    if (opts.reasoning) {
        parts.push({ type: 'reasoning-start', id: 'r1' }, { type: 'reasoning-delta', id: 'r1', delta: opts.reasoning }, { type: 'reasoning-end', id: 'r1' });
    }
    parts.push({ type: 'text-start', id: 't1' });
    const cps = Array.from(text);
    for (let i = 0; i < cps.length; i += n) parts.push({ type: 'text-delta', id: 't1', delta: cps.slice(i, i + n).join('') });
    if (!opts.noTextEnd) parts.push({ type: 'text-end', id: 't1' });
    parts.push({ type: 'finish', finishReason: finish, usage: { inputTokens: { total: 1 }, outputTokens: { total: 1 } } });
    return parts;
}

const userPrompt = [{ role: 'user', content: [{ type: 'text', text: 'hello' }] }];
const call = (name, args) => `{"name":"${name}","arguments":${args}}`;

const cases = [
    { name: 'basic', tools, prompt: userPrompt, parts: textStream(`Hi <tool_call>${call('echo', '{"text":"a"}')}</tool_call> bye`, 3) },
    { name: 'coerce', tools, prompt: userPrompt, parts: textStream(`<tool_call>\n${call('count', '{"n":"7","flag":"true","ratio":"0.5","tags":"x"}')}\n</tool_call>`, 4) },
    { name: 'two-calls', tools, prompt: userPrompt, parts: textStream(`a<tool_call>${call('echo', '{"text":"1"}')}</tool_call>b<tool_call>${call('count', '{"n":3}')}</tool_call>c`, 7) },
    { name: 'bare-json', tools, prompt: userPrompt, parts: textStream(call('count', '{"n":2}'), 5) },
    { name: 'bare-json-array', tools, prompt: userPrompt, parts: textStream(`[${call('echo', '{"text":"x"}')}, ${call('echo', '{"text":"y"}')}]`, 6) },
    { name: 'bare-json-unknown', tools, prompt: userPrompt, parts: textStream(call('zzz', '{}'), 5) },
    { name: 'fence', tools, prompt: userPrompt, parts: textStream('```json\n' + call('echo', '{"text":"f"}') + '\n```', 4) },
    { name: 'brace-text', tools, prompt: userPrompt, parts: textStream('{not json at all} and more', 4) },
    { name: 'leading-text', tools, prompt: userPrompt, parts: textStream('Sure: ' + call('echo', '{"text":"z"}'), 4) },
    { name: 'unterminated', tools, prompt: userPrompt, parts: textStream(`go <tool_call>${call('echo', '{"text":"u"}')}`, 5) },
    { name: 'unknown-tool', tools, prompt: userPrompt, parts: textStream(`<tool_call>${call('nope', '{}')}</tool_call>`, 5) },
    { name: 'relaxed', tools, prompt: userPrompt, parts: textStream(`<tool_call>{name: 'echo', arguments: {text: 'r',}}</tool_call>`, 5) },
    { name: 'proto', tools, prompt: userPrompt, parts: textStream(`<tool_call>${call('echo', '{"text":"p","__proto__":{"x":1}}')}</tool_call>`, 5) },
    { name: 'reasoning', tools, prompt: userPrompt, parts: textStream(`<tool_call>${call('echo', '{"text":"q"}')}</tool_call>`, 8, undefined, { reasoning: 'think' }) },
    { name: 'finish-other', tools, prompt: userPrompt, parts: textStream(`<tool_call>${call('echo', '{"text":"o"}')}</tool_call>`, 8, { unified: 'other' }) },
    { name: 'finish-length', tools, prompt: userPrompt, parts: textStream(`<tool_call>${call('echo', '{"text":"l"}')}</tool_call>`, 8, { unified: 'length', raw: 'length' }) },
    { name: 'no-call', tools, prompt: userPrompt, parts: textStream('Just text, no calls.', 4) },
    { name: 'no-text-end', tools, prompt: userPrompt, parts: textStream(call('count', '{"n":5}'), 5, undefined, { noTextEnd: true }) },
    { name: 'provider-tool', tools: [echo, webSearch, noName], prompt: userPrompt, parts: textStream(`<tool_call>${call('echo', '{"text":"w"}')}</tool_call>`, 9) },
    {
        name: 'provider-tool-no-stream-start',
        tools: [echo, webSearch],
        prompt: userPrompt,
        parts: textStream('plain', 9, undefined, { noStreamStart: true }),
    },
    { name: 'toolchoice-none', tools, toolChoice: { type: 'none' }, prompt: userPrompt, parts: textStream(`<tool_call>${call('echo', '{"text":"n"}')}</tool_call>`, 9) },
    { name: 'toolchoice-auto', tools: [echo, count, bare], toolChoice: { type: 'auto' }, prompt: userPrompt, parts: textStream('ok', 9) },
    {
        name: 'prompt-conversion',
        tools,
        prompt: [
            { role: 'system', content: 'You are Alma.' },
            { role: 'user', content: [{ type: 'text', text: 'one' }, { type: 'text', text: 'two' }] },
            {
                role: 'assistant',
                content: [
                    { type: 'text', text: 'Calling.' },
                    { type: 'tool-call', toolCallId: 'c1', toolName: 'echo', input: { text: 'x' } },
                    { type: 'tool-call', toolCallId: 'c2', toolName: 'count', input: '{"n":1}' },
                    { type: 'tool-call', toolCallId: 'c3', toolName: 'count', input: 'not json' },
                ],
            },
            {
                role: 'tool',
                content: [
                    { type: 'tool-result', toolCallId: 'c1', toolName: 'echo', output: { type: 'text', value: 'x back' } },
                    { type: 'tool-approval-response', approvalId: 'a1', approved: true },
                    { type: 'tool-result', toolCallId: 'c2', toolName: 'count', output: { type: 'json', value: { n: 1, list: [1, 'a', null] } } },
                    { type: 'tool-approval-response', approvalId: 'a2', approved: false, reason: 'no thanks' },
                    { type: 'tool-result', toolCallId: 'c3', toolName: 'count', output: { type: 'execution-denied', reason: 'user said no' } },
                    { type: 'tool-result', toolCallId: 'c4', toolName: 'count', output: { type: 'execution-denied' } },
                    { type: 'tool-result', toolCallId: 'c5', toolName: 'echo', output: { type: 'error-text', value: 'boom' } },
                    { type: 'tool-result', toolCallId: 'c6', toolName: 'echo', output: { type: 'error-json', value: { code: 7 } } },
                ],
            },
            { role: 'user', content: [{ type: 'text', text: 'after tools' }] },
            {
                role: 'assistant',
                content: [
                    { type: 'reasoning', text: 'hmm' },
                    { type: 'text', text: 'With reasoning.' },
                    { type: 'tool-call', toolCallId: 'c7', toolName: 'echo', input: { text: 'y' } },
                ],
            },
            {
                role: 'tool',
                content: [
                    {
                        type: 'tool-result',
                        toolCallId: 'c7',
                        toolName: 'echo',
                        output: {
                            type: 'content',
                            value: [
                                { type: 'text', text: 'first' },
                                { type: 'text', text: '' },
                                { type: 'file', mediaType: 'image/png', data: { type: 'data', data: 'iVBORw0KGgo=' } },
                                { type: 'file', mediaType: 'application/pdf', filename: 'a.pdf', data: { type: 'url', url: 'https://example.com/a.pdf' } },
                                { type: 'file', mediaType: 'image/jpeg', data: { type: 'url', url: 'ftp://example.com/a.jpg' } },
                                { type: 'file', mediaType: 'text/plain', data: { type: 'text', text: 'inline text' } },
                                { type: 'file', mediaType: 'application/pdf', data: { type: 'reference', reference: { openai: 'file-1' } } },
                                { type: 'custom', kind: 'x' },
                                { type: 'text', text: 'last' },
                            ],
                        },
                    },
                ],
            },
            {
                role: 'tool',
                content: [
                    {
                        type: 'tool-result',
                        toolCallId: 'c8',
                        toolName: 'echo',
                        output: { type: 'content', value: [{ type: 'text', text: 'only text' }, { type: 'file', mediaType: 'image/gif', data: { type: 'url', url: 'nope' } }] },
                    },
                ],
            },
            { role: 'user', content: [{ type: 'text', text: 'see' }, { type: 'file', mediaType: 'image/png', data: { type: 'data', data: 'AAAA' } }] },
            { role: 'user', content: [{ type: 'text', text: 'tail' }] },
        ],
        parts: textStream('done', 9),
    },
    {
        name: 'prompt-no-system',
        tools: [echo, count, bare],
        prompt: [
            { role: 'user', content: [{ type: 'text', text: 'a' }] },
            { role: 'assistant', content: [{ type: 'text', text: 'b' }] },
            { role: 'user', content: [{ type: 'text', text: 'c' }] },
        ],
        parts: textStream('ok', 9),
    },
];

function maskIds(parts) {
    const ids = new Map();
    const m = (v) => {
        if (!ids.has(v)) ids.set(v, `id${ids.size + 1}`);
        return ids.get(v);
    };
    return parts.map((p) => {
        const q = { ...p };
        delete q.usage;
        if (typeof q.id === 'string') q.id = m(q.id);
        if (typeof q.toolCallId === 'string') q.toolCallId = m(q.toolCallId);
        return q;
    });
}

const out = [];
for (const c of cases) {
    const params = { prompt: c.prompt, tools: c.tools, ...(c.toolChoice ? { toolChoice: c.toolChoice } : {}) };
    const transformed = await hermesToolMiddleware.transformParams({ params, type: 'stream', model: {} });
    const res = await hermesToolMiddleware.wrapStream({
        doStream: async () => ({ stream: ReadableStream.from(c.parts.map((p) => structuredClone(p))) }),
        doGenerate: async () => {
            throw new Error('no generate');
        },
        params: transformed,
        model: {},
    });
    const got = [];
    for await (const p of res.stream) got.push(p);
    out.push({
        name: c.name,
        tools: c.tools,
        toolChoice: c.toolChoice ?? null,
        prompt: c.prompt,
        parts: c.parts,
        outPrompt: JSON.parse(JSON.stringify(transformed.prompt)),
        outTools: (transformed.tools ?? []).length,
        outToolChoice: transformed.toolChoice ?? null,
        outParts: JSON.parse(JSON.stringify(maskIds(got))),
    });
}
process.stdout.write(JSON.stringify(out, null, 1) + '\n');
