import { describe, expect, it, vi } from 'vitest';

vi.mock('./resolve-model-capabilities', () => ({
    resolveModelCapabilities: async () => ({ maxOutputTokens: 8192 }),
    resolveModelCapabilitiesFromString: async () => ({ maxOutputTokens: 8192 }),
}));
vi.mock('./network', () => ({
    networkFetch: vi.fn(),
    withStreamChunkTimeout: (s: unknown) => s,
    readWithTimeout: vi.fn(),
}));

import { anthropicMessagesRequestSchema, buildAnthropicChatPayload, buildAnthropicResponsesRequest } from './anthropic-api';
import { convertAnthropicToGemini } from './google-anthropic-proxy';
import { prepareProxyRequest, type ProxyBridgeHost } from './go-proxy-bridge';

const opts = { baseUrl: 'https://up.example.invalid/v1', apiKey: 'k-test', providerId: 'p1' };

const proxyHost: ProxyBridgeHost = {
    resolve: async () => ({ kind: 'proxy', options: opts, google: false }),
};

describe('anthropic proxy mid-conversation role: system support', () => {
    it('accepts mid-conversation role: system with string content, block array, cache_control, clear_at, and output_config', () => {
        const parsed = anthropicMessagesRequestSchema.safeParse({
            model: 'claude-sonnet-4-6',
            max_tokens: 100,
            system: 'Top system',
            messages: [
                { role: 'user', content: 'hello' },
                {
                    role: 'system',
                    content: [{ type: 'text', text: '<system-reminder>mode: plan</system-reminder>', cache_control: { type: 'ephemeral' } }],
                    clear_at: 'next_user_message',
                },
                { role: 'system', content: [], output_config: { effort: 'high' } },
                { role: 'assistant', content: 'ok' },
                { role: 'system', content: 'plain string reminder' },
                { role: 'user', content: 'next' },
            ],
        });
        expect(parsed.success).toBe(true);
    });

    it('still rejects invalid message roles with 400 invalid_request_error', async () => {
        const answer = await prepareProxyRequest(
            {
                route: 'anthropic',
                providerId: 'p1',
                body: { model: 'm', max_tokens: 5, messages: [{ role: 'bot', content: 'x' }] },
            },
            proxyHost
        );
        expect(answer.kind).toBe('reply');
        if (answer.kind !== 'reply') return;
        expect(answer.status).toBe(400);
        expect(answer.body).toBe(
            '{"type":"error","error":{"type":"invalid_request_error","message":"Invalid request body","details":[{"code":"invalid_value","values":["user","assistant","system"],"path":["messages",0,"role"],"message":"Invalid option: expected one of \\"user\\"|\\"assistant\\"|\\"system\\""}]}}'
        );
    });

    const openAICases = [
        {
            name: 'claude code turn 1 trailing system string',
            body: {
                model: 'm',
                max_tokens: 100,
                system: 'Top system',
                messages: [
                    { role: 'user', content: 'hello' },
                    { role: 'system', content: '<system-reminder>mode: plan</system-reminder>', clear_at: 'next_user_message' },
                ],
            },
            wantChat: [
                { role: 'system', content: 'Top system' },
                { role: 'user', content: 'hello' },
                { role: 'system', content: '<system-reminder>mode: plan</system-reminder>' },
            ],
            wantResp: [
                { type: 'message', role: 'user', content: [{ type: 'input_text', text: 'hello' }] },
                { type: 'message', role: 'system', content: [{ type: 'input_text', text: '<system-reminder>mode: plan</system-reminder>' }] },
            ],
            wantInstr: 'Top system',
        },
        {
            name: 'mid-conversation system block array with cache_control and empty effort-only message',
            body: {
                model: 'm',
                max_tokens: 100,
                messages: [
                    { role: 'user', content: 'first' },
                    {
                        role: 'system',
                        content: [
                            { type: 'text', text: 'line 1', cache_control: { type: 'ephemeral' } },
                            { type: 'text', text: '   ' },
                            { type: 'text', text: 'line 2' },
                        ],
                    },
                    { role: 'system', content: [], output_config: { effort: 'high' } },
                    { role: 'assistant', content: 'ok' },
                    { role: 'user', content: 'second' },
                ],
            },
            wantChat: [
                { role: 'user', content: 'first' },
                { role: 'system', content: 'line 1\nline 2' },
                { role: 'assistant', content: 'ok' },
                { role: 'user', content: 'second' },
            ],
            wantResp: [
                { type: 'message', role: 'user', content: [{ type: 'input_text', text: 'first' }] },
                { type: 'message', role: 'system', content: [{ type: 'input_text', text: 'line 1\nline 2' }] },
                { type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'ok' }] },
                { type: 'message', role: 'user', content: [{ type: 'input_text', text: 'second' }] },
            ],
            wantInstr: null,
        },
        {
            name: 'leading and consecutive system messages merge',
            body: {
                model: 'm',
                max_tokens: 100,
                system: [{ type: 'text', text: 'Top' }],
                messages: [
                    { role: 'system', content: 'Lead 1' },
                    { role: 'user', content: 'hi' },
                    { role: 'system', content: 'Mid 1' },
                    { role: 'system', content: [{ type: 'text', text: 'Mid 2' }] },
                    { role: 'assistant', content: 'bye' },
                ],
            },
            wantChat: [
                { role: 'system', content: 'Top\n\nLead 1' },
                { role: 'user', content: 'hi' },
                { role: 'system', content: 'Mid 1\n\nMid 2' },
                { role: 'assistant', content: 'bye' },
            ],
            wantResp: [
                { type: 'message', role: 'system', content: [{ type: 'input_text', text: 'Lead 1' }] },
                { type: 'message', role: 'user', content: [{ type: 'input_text', text: 'hi' }] },
                { type: 'message', role: 'system', content: [{ type: 'input_text', text: 'Mid 1\n\nMid 2' }] },
                { type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'bye' }] },
            ],
            wantInstr: 'Top',
        },
        {
            name: 'system between tool_use and tool_result preserves tool adjacency',
            body: {
                model: 'm',
                max_tokens: 100,
                messages: [
                    { role: 'user', content: 'run tool' },
                    { role: 'assistant', content: [{ type: 'tool_use', id: 'call_1', name: 'Read', input: { path: '/a' } }] },
                    { role: 'system', content: 'keep concise' },
                    { role: 'user', content: [{ type: 'tool_result', tool_use_id: 'call_1', content: 'file contents' }] },
                    { role: 'assistant', content: 'done' },
                ],
            },
            wantChat: [
                { role: 'user', content: 'run tool' },
                {
                    role: 'assistant',
                    content: ' ',
                    tool_calls: [{ id: 'call_1', type: 'function', function: { name: 'Read', arguments: '{"path":"/a"}' } }],
                },
                { role: 'tool', tool_call_id: 'call_1', content: 'file contents' },
                { role: 'system', content: 'keep concise' },
                { role: 'assistant', content: 'done' },
            ],
            wantResp: [
                { type: 'message', role: 'user', content: [{ type: 'input_text', text: 'run tool' }] },
                { type: 'function_call', call_id: 'call_1', name: 'Read', arguments: '{"path":"/a"}' },
                { type: 'function_call_output', call_id: 'call_1', output: 'file contents' },
                { type: 'message', role: 'system', content: [{ type: 'input_text', text: 'keep concise' }] },
                { type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'done' }] },
            ],
            wantInstr: null,
        },
        {
            name: 'assistant prefill after mid-conversation system and whitespace-only system skipped',
            body: {
                model: 'm',
                max_tokens: 100,
                system: 'Base',
                messages: [
                    { role: 'user', content: 'return json' },
                    { role: 'system', content: '   \n\t ' },
                    { role: 'system', content: 'strict schema' },
                    { role: 'assistant', content: '{' },
                ],
            },
            wantChat: [
                { role: 'system', content: 'Base\n\nIMPORTANT: Your response must start with "{" and be valid JSON.' },
                { role: 'user', content: 'return json' },
                { role: 'system', content: 'strict schema' },
            ],
            wantResp: [
                { type: 'message', role: 'user', content: [{ type: 'input_text', text: 'return json' }] },
                { type: 'message', role: 'system', content: [{ type: 'input_text', text: 'strict schema' }] },
            ],
            wantInstr: 'Base\n\nIMPORTANT: Your response must start with "{" and be valid JSON.',
        },
    ];

    for (const tc of openAICases) {
        it(`converts OpenAI Chat Completions and Responses API: ${tc.name}`, async () => {
            const parsed = anthropicMessagesRequestSchema.parse(tc.body);
            const chat = await buildAnthropicChatPayload(parsed, opts, false);
            expect(chat.messages).toEqual(tc.wantChat);

            const resp = await buildAnthropicResponsesRequest(parsed, opts, false);
            expect(resp.payload.input).toEqual(tc.wantResp);
            expect(resp.payload.instructions).toBe(tc.wantInstr);

            const prep = await prepareProxyRequest({ route: 'anthropic', providerId: 'p1', body: tc.body }, proxyHost);
            expect(prep.kind).toBe('go');
            if (prep.kind !== 'go' || prep.route !== 'anthropic') return;
            expect(JSON.parse(prep.chat!.body).messages).toEqual(tc.wantChat);
            expect(JSON.parse(prep.responses.body).input).toEqual(tc.wantResp);
        });
    }

    const googleCases = [
        {
            name: 'trailing system after user merges into user turn',
            body: {
                model: 'gemini-2.5-flash',
                max_tokens: 100,
                system: 'Top',
                messages: [
                    { role: 'user', content: 'hello' },
                    {
                        role: 'system',
                        content: [{ type: 'text', text: '<system-reminder>plan</system-reminder>', cache_control: { type: 'ephemeral' } }],
                        clear_at: 'next_user_message',
                    },
                ],
            },
            want: '{"contents":[{"role":"user","parts":[{"text":"hello"},{"text":"<system-reminder>plan</system-reminder>"}]}],"systemInstruction":{"parts":[{"text":"Top"}]},"generationConfig":{"maxOutputTokens":100}}',
        },
        {
            name: 'leading system folds into systemInstruction and mid system merges cleanly',
            body: {
                model: 'gemini-2.5-flash',
                max_tokens: 100,
                system: 'Top',
                messages: [
                    { role: 'system', content: 'Lead' },
                    { role: 'user', content: 'u1' },
                    { role: 'system', content: 'm1' },
                    { role: 'system', content: [], output_config: { effort: 'low' } },
                    { role: 'assistant', content: 'a1' },
                    { role: 'system', content: 'm2' },
                    { role: 'user', content: 'u2' },
                ],
            },
            want: '{"contents":[{"role":"user","parts":[{"text":"u1"},{"text":"m1"}]},{"role":"model","parts":[{"text":"a1"}]},{"role":"user","parts":[{"text":"m2"},{"text":"u2"}]}],"systemInstruction":{"parts":[{"text":"Top\\n\\nLead"}]},"generationConfig":{"maxOutputTokens":100}}',
        },
        {
            name: 'system between tool_use and tool_result keeps functionResponse first',
            body: {
                model: 'gemini-2.5-flash',
                max_tokens: 100,
                messages: [
                    { role: 'user', content: 'read' },
                    { role: 'assistant', content: [{ type: 'tool_use', id: 't1', name: 'Read', input: { path: '/a' } }] },
                    { role: 'system', content: 'note' },
                    { role: 'user', content: [{ type: 'tool_result', tool_use_id: 't1', content: 'ok' }] },
                ],
            },
            want: '{"contents":[{"role":"user","parts":[{"text":"read"}]},{"role":"model","parts":[{"functionCall":{"name":"Read","args":{"path":"/a"}}}]},{"role":"user","parts":[{"functionResponse":{"name":"Read","response":{"content":"ok"}}},{"text":"note"}]}],"generationConfig":{"maxOutputTokens":100}}',
        },
        {
            name: 'trailing system after assistant emits user turn',
            body: {
                model: 'gemini-2.5-flash',
                max_tokens: 100,
                messages: [
                    { role: 'user', content: 'hi' },
                    { role: 'assistant', content: 'hey' },
                    { role: 'system', content: 'continue' },
                ],
            },
            want: '{"contents":[{"role":"user","parts":[{"text":"hi"}]},{"role":"model","parts":[{"text":"hey"}]},{"role":"user","parts":[{"text":"continue"}]}],"generationConfig":{"maxOutputTokens":100}}',
        },
        {
            name: 'leading system without top-level system creates systemInstruction',
            body: {
                model: 'gemini-2.5-flash',
                max_tokens: 100,
                messages: [
                    { role: 'system', content: '   ' },
                    { role: 'system', content: [{ type: 'text', text: 'Init' }] },
                    { role: 'user', content: 'hi' },
                ],
            },
            want: '{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"systemInstruction":{"parts":[{"text":"Init"}]},"generationConfig":{"maxOutputTokens":100}}',
        },
    ];

    for (const tc of googleCases) {
        it(`converts Google Gemini without invalid role system: ${tc.name}`, () => {
            const parsed = anthropicMessagesRequestSchema.parse(tc.body);
            const gemini = convertAnthropicToGemini(parsed);
            expect(JSON.stringify(gemini)).toBe(tc.want);
        });
    }
});
