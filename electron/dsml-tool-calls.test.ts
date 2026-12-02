import { describe, expect, it } from 'vitest';
import { createDsmlToolCallMiddleware, dsmlTransform, parseDsmlCalls } from './dsml-tool-calls';

const fullWidth =
    '＜｜｜DSML｜｜ calls＞\n＜｜｜DSML｜｜ invoke name="Bash"＞\n＜｜｜DSML｜｜ parameter name="command" string="true"＞alma version＜/｜｜DSML｜｜ parameter＞\n＜/｜｜DSML｜｜ invoke＞\n＜/｜｜DSML｜｜ calls＞';
const doubleBars =
    '<｜｜DSML｜｜ calls>\n<｜｜DSML｜｜ invoke name="Read">\n<｜｜DSML｜｜ parameter name="file_path" string="true">V:\\a.md</｜｜DSML｜｜ parameter>\n<｜｜DSML｜｜ parameter name="offset" string="false">1</｜｜DSML｜｜ parameter>\n</｜｜DSML｜｜ invoke>\n</｜｜DSML｜｜ calls>';
const asciiArgs =
    '< | DSML |  calls>\n< | DSML |  invoke name="Bash">\n< | DSML |  parameter name="arguments" string="false">{"command": "echo a < b"}</ | DSML |  parameter>\n</ | DSML |  invoke>\n</ | DSML |  calls>';
const quoted = '模型输出了：\n<｜DSML｜ calls>\n<｜DSML｜ invoke name="...">\n<｜DSML｜ parameter name="command">...</｜DSML｜ parameter>\n</｜DSML｜ invoke>\n</｜DSML｜ calls>\n就这样。';

const known = (n: string) => n === 'Bash' || n === 'Read';

function chunked(s: string, n: number): string[] {
    const rs = Array.from(s);
    const out: string[] = [];
    for (let i = 0; i < rs.length; i += n) out.push(rs.slice(i, i + n).join(''));
    return out;
}

async function run(text: string, n: number) {
    const parts: any[] = [{ type: 'stream-start', warnings: [] }, { type: 'text-start', id: 't' }];
    for (const d of chunked(text, n)) parts.push({ type: 'text-delta', id: 't', delta: d });
    parts.push({ type: 'text-end', id: 't' }, { type: 'finish', finishReason: { unified: 'stop', raw: 'stop' }, usage: {} });
    const src = new ReadableStream<any>({
        start(c) {
            for (const p of parts) c.enqueue(p);
            c.close();
        },
    });
    const out: any[] = [];
    const reader = src.pipeThrough(dsmlTransform(known)).getReader();
    for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        out.push(value);
    }
    return {
        text: out.filter((p) => p.type === 'text-delta').map((p) => p.delta).join(''),
        calls: out.filter((p) => p.type === 'tool-call'),
        finish: out.find((p) => p.type === 'finish')?.finishReason?.unified,
    };
}

describe('DSML tool calls (Discord: WuSix)', () => {
    for (const n of [1, 3, 7, 1000]) {
        it(`recovers full-width brackets, chunks of ${n}`, async () => {
            const r = await run('查一下。\n' + fullWidth, n);
            expect(r.calls.map((c) => [c.toolName, c.input])).toEqual([['Bash', '{"command":"alma version"}']]);
            expect(r.text).toBe('查一下。\n');
            expect(r.finish).toBe('tool-calls');
        });
        it(`recovers double bars and ASCII bars, chunks of ${n}`, async () => {
            const r = await run(doubleBars + '\n' + asciiArgs, n);
            expect(r.calls.map((c) => [c.toolName, c.input])).toEqual([
                ['Read', '{"file_path":"V:\\\\a.md","offset":1}'],
                ['Bash', '{"command":"echo a < b"}'],
            ]);
            expect(r.text).not.toContain('DSML');
        });
        it(`leaves quoted DSML naming no tool as text, chunks of ${n}`, async () => {
            const r = await run(quoted, n);
            expect(r.calls).toEqual([]);
            expect(r.text).toBe(quoted);
            expect(r.finish).toBe('stop');
        });
        it(`leaves ordinary angle brackets alone, chunks of ${n}`, async () => {
            const s = 'a < b and <div> and ＜注意＞ and < | not dsml';
            const r = await run(s, n);
            expect(r.text).toBe(s);
            expect(r.calls).toEqual([]);
        });
    }

    it('parses a single "arguments" parameter as the whole input', () => {
        expect(parseDsmlCalls(asciiArgs, null)).toEqual([{ name: 'Bash', input: '{"command":"echo a < b"}' }]);
    });

    it('wrapGenerate converts and keeps the surrounding text', async () => {
        const mw = createDsmlToolCallMiddleware();
        const res: any = await mw.wrapGenerate!({
            doGenerate: async () => ({ content: [{ type: 'text', text: 'On it.\n' + fullWidth }], finishReason: { unified: 'stop', raw: 'stop' } }) as any,
            params: { tools: [{ type: 'function', name: 'Bash' }] } as any,
        } as any);
        expect(res.content[0]).toEqual({ type: 'text', text: 'On it.' });
        expect(res.content[1]).toMatchObject({ type: 'tool-call', toolName: 'Bash', input: '{"command":"alma version"}' });
        expect(res.finishReason.unified).toBe('tool-calls');
    });

    it('does nothing for a call without tools', async () => {
        const mw = createDsmlToolCallMiddleware();
        const content = [{ type: 'text', text: fullWidth }];
        const res: any = await mw.wrapGenerate!({ doGenerate: async () => ({ content, finishReason: 'stop' }) as any, params: {} as any } as any);
        expect(res.content).toBe(content);
    });
});

describe('DSML under hermes (Discord: WuSix)', () => {
    it('recovers the call when the model is on the hermes path, which sends it no tools', async () => {
        const { wrapLanguageModel } = await import('ai');
        const { hermesToolMiddleware } = await import('@ai-sdk-tool/parser');
        const { withDsmlToolCalls } = await import('./dsml-tool-calls');
        let sawTools = -1;
        const inner: any = {
            specificationVersion: 'v3',
            provider: 'test.chat',
            modelId: 'group/deepseek',
            supportedUrls: {},
            doGenerate: async () => {
                throw new Error('unused');
            },
            doStream: async (params: any) => {
                sawTools = params.tools?.length ?? 0;
                const parts: any[] = [{ type: 'stream-start', warnings: [] }, { type: 'text-start', id: 't' }];
                for (const d of chunked('我先看一下。\n' + doubleBars, 3)) parts.push({ type: 'text-delta', id: 't', delta: d });
                parts.push({ type: 'text-end', id: 't' }, { type: 'finish', finishReason: { unified: 'stop', raw: 'stop' }, usage: {} });
                return {
                    stream: new ReadableStream<any>({
                        start(c) {
                            for (const p of parts) c.enqueue(p);
                            c.close();
                        },
                    }),
                };
            },
        };
        // getAIModel's order: hermes first, the DSML recovery outside it.
        const model: any = withDsmlToolCalls(wrapLanguageModel({ model: inner, middleware: hermesToolMiddleware as any }));
        const { stream } = await model.doStream({
            prompt: [{ role: 'user', content: [{ type: 'text', text: 'read it' }] }],
            tools: [{ type: 'function', name: 'Read', inputSchema: { type: 'object', properties: { file_path: { type: 'string' }, offset: { type: 'number' } } } }],
        });
        const out: any[] = [];
        const reader = stream.getReader();
        for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            out.push(value);
        }
        expect(sawTools).toBe(0);
        expect(out.filter((p) => p.type === 'tool-call').map((p) => [p.toolName, p.input])).toEqual([['Read', '{"file_path":"V:\\\\a.md","offset":1}']]);
        expect(out.filter((p) => p.type === 'text-delta').map((p) => p.delta).join('')).not.toContain('DSML');
    });
});
