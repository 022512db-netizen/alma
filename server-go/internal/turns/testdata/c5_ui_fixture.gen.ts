// Generates server-go/internal/turns/testdata/c5_ui_fixture.json: Node's
// compactContext / fallbackCompaction on the scenarios Go's
// TestUICompactionMatchesNode replays. To regenerate, copy this file to
// electron/c5-fixture.gen.test.ts, run `npx vitest run electron/c5-fixture.gen.test.ts`
// and take the JSON line between the C5FIXTURE markers.
import { describe, it, vi } from 'vitest';
import { streamText } from 'ai';
import type { UIMessage } from 'ai';
import * as fs from 'node:fs';

vi.mock('ai', async importOriginal => {
    const actual = await importOriginal<typeof import('ai')>();
    return { ...actual, streamText: vi.fn() };
});
const streamTextMock = vi.mocked(streamText);

type Reply = { text?: string; error?: string };

const sentAt = (n: number) => `2026-11-01T08:0${n}:00.000Z`;
const big = (n: number) => 'lorem ipsum dolor sit amet '.repeat(n);

const turns = (n: number, prefix: string): UIMessage[] =>
    Array.from({ length: n }, (_, i) => [
        { id: `${prefix}-u${i}`, role: 'user', parts: [{ type: 'text', text: `${prefix} question ${i}  \n\n\n\nwith   spacing` }], metadata: { sentAt: sentAt(i) } },
        {
            id: `${prefix}-a${i}`,
            role: 'assistant',
            parts: [
                { type: 'step-start' },
                { type: 'reasoning', text: 'thinking hard' },
                { type: 'text', text: `${prefix} answer ${i}` },
                { type: 'tool-Bash', toolCallId: `${prefix}-c${i}`, state: 'output-available', input: { command: `ls ${i}` }, output: { stdout: `file${i}` } },
                { type: 'step-start' },
                { type: 'dynamic-tool', toolName: 'mcp_x', toolCallId: `${prefix}-d${i}`, state: 'output-error', input: 'raw', errorText: 'boom' },
                { type: 'file', mediaType: 'image/png', filename: `pic${i}.png`, url: 'data:image/png;base64,AAAA' },
                { type: 'text', text: 'after tools' },
            ],
        },
    ]).flat() as UIMessage[];

const carrier = (): UIMessage[] =>
    [
        {
            id: 'sum-1',
            role: 'user',
            parts: [{ type: 'text', text: '<context_summary>\nOld summary body.\n</context_summary>\n\n*[Auto-generated summary]*' }],
            metadata: { isCompactionSummary: true },
        },
        { id: 'sum-ack-1', role: 'assistant', parts: [{ type: 'text', text: 'Understood. I have reviewed the conversation summary and will continue from here.' }], metadata: { isCompactionSummary: true } },
    ] as UIMessage[];

const agentic = (id: string, steps: number, size: number): UIMessage =>
    ({
        id,
        role: 'assistant',
        parts: Array.from({ length: steps }, (_, n) => [
            { type: 'step-start' },
            { type: 'tool-Read', toolCallId: `${id}-r${n}`, state: 'output-available', input: { path: `f${n}` }, output: big(size) },
        ]).flat(),
        metadata: { compactedPartsBefore: 2 },
    }) as UIMessage;

const scenarios: Array<{ name: string; messages: UIMessage[]; systemPrompt: string; target?: number; keep: number; replies: Reply[]; fallback?: boolean }> = [
    { name: 'normal', messages: [...turns(3, 'n'), { id: 'n-u9', role: 'user', parts: [{ type: 'text', text: 'latest ask' }] } as UIMessage], systemPrompt: 'sys prompt', keep: 1, replies: [{ text: '## ct summary normal' }] },
    { name: 'iterative', messages: [...carrier(), ...turns(2, 'it'), { id: 'it-u9', role: 'user', parts: [{ type: 'text', text: 'next' }] } as UIMessage], systemPrompt: 'sys', keep: 1, replies: [{ text: 'updated summary' }] },
    { name: 'reuse', messages: [...carrier(), { id: 'r-u9', role: 'user', parts: [{ type: 'text', text: 'next' }] } as UIMessage], systemPrompt: 'sys', keep: 1, replies: [] },
    {
        name: 'partial-split',
        messages: [...turns(1, 'ps'), { id: 'ps-u5', role: 'user', parts: [{ type: 'text', text: 'do the big task' }] } as UIMessage, agentic('ps-a5', 6, 60)],
        systemPrompt: 'sys',
        target: 1500,
        keep: 2,
        replies: [{ text: 'split summary' }],
    },
    {
        name: 'row-split',
        messages: [
            ...turns(1, 'rs'),
            { id: 'rs-u5', role: 'user', parts: [{ type: 'text', text: 'multi row task' }] } as UIMessage,
            { id: 'rs-a5', role: 'assistant', parts: [{ type: 'text', text: big(80) }] } as UIMessage,
            { id: 'rs-a6', role: 'assistant', parts: [{ type: 'text', text: big(80) }] } as UIMessage,
            { id: 'rs-a7', role: 'assistant', parts: [{ type: 'text', text: 'short end' }] } as UIMessage,
        ],
        systemPrompt: 'sys',
        target: 1000,
        keep: 2,
        replies: [{ text: 'row summary' }],
    },
    {
        name: 'fold-all',
        messages: [...turns(1, 'fa'), { id: 'fa-u5', role: 'user', parts: [{ type: 'text', text: 'write an essay' }] } as UIMessage, { id: 'fa-a5', role: 'assistant', parts: [{ type: 'text', text: big(400) }] } as UIMessage],
        systemPrompt: 'sys',
        target: 1000,
        keep: 2,
        replies: [{ text: 'fold summary' }],
    },
    { name: 'retry', messages: [...turns(3, 'rt'), { id: 'rt-u9', role: 'user', parts: [{ type: 'text', text: 'ask' }] } as UIMessage], systemPrompt: 'sys', keep: 1, replies: [{ error: 'first refused' }, { text: 'second summary' }] },
    { name: 'empty-retry', messages: [...turns(3, 'er'), { id: 'er-u9', role: 'user', parts: [{ type: 'text', text: 'ask' }] } as UIMessage], systemPrompt: 'sys', keep: 1, replies: [{ text: '   ' }, { text: 'after empty' }] },
    { name: 'failure', messages: [...turns(3, 'f'), { id: 'f-u9', role: 'user', parts: [{ type: 'text', text: 'ask' }] } as UIMessage], systemPrompt: 'sys', keep: 1, replies: [{ error: 'refused one' }, { error: 'refused two' }] },
    { name: 'nothing', messages: [{ id: 'x-u0', role: 'user', parts: [{ type: 'text', text: 'only' }] } as UIMessage], systemPrompt: 'sys', keep: 4, replies: [] },
    { name: 'fallback', messages: [...turns(3, 'fb'), { id: 'fb-u9', role: 'user', parts: [{ type: 'text', text: 'ask' }] } as UIMessage], systemPrompt: 'sys', keep: 1, replies: [], fallback: true },
    { name: 'fallback-none', messages: [{ id: 'fn-u0', role: 'user', parts: [{ type: 'text', text: 'only' }] } as UIMessage], systemPrompt: 'sys', keep: 1, replies: [], fallback: true },
];

describe('c5 fixture', () => {
    it('writes', async () => {
        const { compactContext, fallbackCompaction } = await import('./context-compactor');
        vi.spyOn(Date, 'now').mockReturnValue(1767225600000);
        const out: unknown[] = [];
        for (const sc of scenarios) {
            const prompts: Array<{ instructions: string; prompt: string }> = [];
            let i = 0;
            streamTextMock.mockImplementation(((opts: { system?: string; instructions?: string; prompt: string }) => {
                prompts.push({ instructions: String(opts.instructions ?? opts.system ?? ''), prompt: opts.prompt });
                const r = sc.replies[i++] ?? { error: 'no reply scripted' };
                if (r.error) {
                    // A failed request: result.text rejects as the SDK does.
                    const text = Promise.reject(new Error('No output generated. Check the stream for errors.'));
                    text.catch(() => {});
                    return { text, finishReason: Promise.resolve('error'), consumeStream: async () => {} };
                }
                return { text: Promise.resolve(r.text), finishReason: Promise.resolve('stop'), consumeStream: async () => {} };
            }) as never);
            const result = sc.fallback
                ? fallbackCompaction(sc.messages, sc.systemPrompt, sc.keep)
                : await compactContext(sc.messages, sc.systemPrompt, { targetTokenLimit: sc.target ?? 100000, keepRecentMessages: sc.keep, model: {} as never });
            out.push({ ...sc, prompts, result });
        }
        fs.writeFileSync(process.env.C5_FIXTURE_OUT || 'c5_ui_fixture.json', JSON.stringify(out, null, 1));
        console.log('C5FIXTURE-BEGIN');
        console.log(JSON.stringify(out));
        console.log('C5FIXTURE-END');
    });
});
