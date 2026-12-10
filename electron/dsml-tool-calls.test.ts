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

async function run(text: string, n: number, isKnown: (n: string) => boolean = known) {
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
    const reader = src.pipeThrough(dsmlTransform(isKnown)).getReader();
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

describe('Qwen <tool_call> and DeepSeek raw token recovery', () => {
    const collect = async (text: string, size: number, known: (n: string) => boolean, opts?: { allowJsonToolCall?: boolean }) => {
        const { dsmlTransform } = await import('./dsml-tool-calls');
        const src = new ReadableStream<any>({
            start(c) {
                c.enqueue({ type: 'stream-start', warnings: [] });
                c.enqueue({ type: 'text-start', id: 't' });
                for (const d of chunked(text, size)) c.enqueue({ type: 'text-delta', id: 't', delta: d });
                c.enqueue({ type: 'text-end', id: 't' });
                c.enqueue({ type: 'finish', finishReason: { unified: 'stop', raw: 'stop' }, usage: {} });
                c.close();
            },
        });
        const out: any[] = [];
        const reader = src.pipeThrough(dsmlTransform(known, opts)).getReader();
        for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            out.push(value);
        }
        return {
            text: out.filter((p) => p.type === 'text-delta').map((p) => p.delta).join(''),
            calls: out.filter((p) => p.type === 'tool-call').map((p) => [p.toolName, p.input]),
            finish: out.find((p) => p.type === 'finish')?.finishReason?.unified,
        };
    };

    it('recovers Qwen3-Coder XML <tool_call><function=...> across arbitrary chunks (even with allowJsonToolCall=false)', async () => {
        const payload = '先看一下。\n<tool_call>\n<function=Read>\n<parameter=file_path>\nsrc/app.ts\n</parameter>\n<parameter=offset>\n10\n</parameter>\n</function>\n</tool_call>';
        for (const allowJson of [true, false]) {
            for (const n of [1, 3, 1000]) {
                const res = await collect(payload, n, (name) => name === 'Read', { allowJsonToolCall: allowJson });
                expect(res.text).toBe('先看一下。\n');
                expect(res.calls).toEqual([['Read', '{"file_path":"src/app.ts","offset":"10"}']]);
                expect(res.finish).toBe('tool-calls');
            }
        }
    });

    it('recovers Qwen2.5/Qwen3 JSON <tool_call> in native mode and skips it when allowJsonToolCall=false', async () => {
        const payload = 'Checking.\n<tool_call>\n{"name": "Bash", "arguments": {"command": "echo </tool_call>"}}\n</tool_call>';
        for (const n of [1, 4, 1000]) {
            const native = await collect(payload, n, (name) => name === 'Bash', { allowJsonToolCall: true });
            expect(native.text).toBe('Checking.\n');
            expect(native.calls).toEqual([['Bash', '{"command":"echo </tool_call>"}']]);
            expect(native.finish).toBe('tool-calls');
        }
        const underHermes = await collect(payload, 5, (name) => name === 'Bash', { allowJsonToolCall: false });
        expect(underHermes.calls).toEqual([]);
        expect(underHermes.text).toBe(payload);
        expect(underHermes.finish).toBe('stop');
    });

    it('recovers DeepSeek V3/R1 raw special token tool calls', async () => {
        const payload = '<｜tool▁calls▁begin｜><｜tool▁call▁begin｜>function<｜tool▁sep｜>Bash\n```json\n{"command":"ls -la"}\n```<｜tool▁call▁end｜><｜tool▁calls▁end｜>';
        for (const n of [2, 7, 1000]) {
            const res = await collect(payload, n, (name) => name === 'Bash');
            expect(res.text).toBe('');
            expect(res.calls).toEqual([['Bash', '{"command":"ls -la"}']]);
            expect(res.finish).toBe('tool-calls');
        }
    });

    it('leaves unknown tools, prototype keys, and normal HTML/prose untouched', async () => {
        const prose = 'Use <tool_call>{"name":"example_tool","arguments":{}}</tool_call> and <table>x</table>.';
        const res = await collect(prose, 3, (name) => name === 'Bash');
        expect(res.calls).toEqual([]);
        expect(res.text).toBe(prose);
        expect(res.finish).toBe('stop');

        const proto = '<tool_call>{"name":"Bash","arguments":{"command":"ls","__proto__":{"x":1}}}</tool_call>';
        const pres = await collect(proto, 4, (name) => name === 'Bash');
        expect(pres.calls).toEqual([]);
        expect(pres.text).toBe(proto);
    });

    it('recovers multiple blocks in wrapGenerate', async () => {
        const mw = createDsmlToolCallMiddleware();
        const text =
            'Running two:\n' +
            '<tool_call>{"name":"Read","arguments":{"file_path":"a.ts"}}</tool_call>\n' +
            '<tool_call><function=Read><parameter=file_path>b.ts</parameter></function></tool_call>';
        const res: any = await mw.wrapGenerate!({
            doGenerate: async () => ({ content: [{ type: 'text', text }], finishReason: 'stop' }) as any,
            params: { tools: [{ name: 'Read' }] } as any,
        } as any);
        expect(res.finishReason).toBe('tool-calls');
        expect(res.content.filter((p: any) => p.type === 'tool-call').map((p: any) => p.input)).toEqual([
            '{"file_path":"a.ts"}',
            '{"file_path":"b.ts"}',
        ]);
    });

    it('recovers aliased tool names and preserves invalid JSON regex backslashes', async () => {
        const mw = createDsmlToolCallMiddleware();
        const text =
            '<tool_call>{"name":"bash","arguments":{"command":"ls"}}</tool_call>\n' +
            '<｜DSML｜ calls><｜DSML｜ invoke name="read_file"><｜DSML｜ parameter name="file_path" string="true">x.ts</｜DSML｜ parameter></｜DSML｜ invoke></｜DSML｜ calls>\n' +
            String.raw`<tool_call>{"name":"Grep","arguments":{"pattern":"\d+\s+"}}</tool_call>`;
        const res: any = await mw.wrapGenerate!({
            doGenerate: async () => ({ content: [{ type: 'text', text }], finishReason: 'stop' }) as any,
            params: { tools: [{ name: 'Bash' }, { name: 'Read' }, { name: 'Grep' }] } as any,
        } as any);
        expect(res.finishReason).toBe('tool-calls');
        expect(res.content.filter((p: any) => p.type === 'tool-call').map((p: any) => [p.toolName, p.input])).toEqual([
            ['Bash', '{"command":"ls"}'],
            ['Read', '{"file_path":"x.ts"}'],
            ['Grep', '{"pattern":"\\\\d+\\\\s+"}'],
        ]);

        // Prose quoting an unknown tool stays untouched
        const prose = 'Do not call <tool_call>{"name":"example_tool","arguments":{}}</tool_call> or <tool_call>{"name":"...","arguments":{}}</tool_call>.';
        const pres: any = await mw.wrapGenerate!({
            doGenerate: async () => ({ content: [{ type: 'text', text: prose }], finishReason: 'stop' }) as any,
            params: { tools: [{ name: 'Bash' }, { name: 'Read' }] } as any,
        } as any);
        expect(pres.finishReason).toBe('stop');
        expect(pres.content).toEqual([{ type: 'text', text: prose }]);
    });
});

describe('<tool_call name=… arguments=…> and stray closes (Discord: WuSix)', () => {
    const leak =
        '\n<tool_call name="Bash" arguments={"command":"cd /d/picturea && grep -n x src/App.tsx | head -40 2>&1 > out.txt","description":"看 App 主体与配置","run_in_background":false}></tool_call>\n</tool_call>';
    const want =
        '{"command":"cd /d/picturea && grep -n x src/App.tsx | head -40 2>&1 > out.txt","description":"看 App 主体与配置","run_in_background":false}';
    for (const n of [1, 2, 5, 13, 1000]) {
        it(`runs the attribute-form call and drops the second close, chunks of ${n}`, async () => {
            const r = await run(leak, n);
            expect(r.calls.map((c) => [c.toolName, c.input])).toEqual([['Bash', want]]);
            expect(r.text.trim()).toBe('');
            expect(r.finish).toBe('tool-calls');
        });
    }
    it('reads quoted arguments, a self-closed tag and a JSON body', async () => {
        for (const payload of [
            '<tool_call name="Bash" arguments="{\\"command\\":\\"ls\\"}"/>',
            `<tool_call name='Bash' arguments='{"command":"ls"}'></tool_call>`,
            '<tool_call name="Bash">{"command":"ls"}</tool_call>',
        ]) {
            for (const n of [1, 4, 1000]) {
                const r = await run(payload, n);
                expect(r.text).toBe('');
                expect(r.calls.map((c) => c.input)).toEqual(['{"command":"ls"}']);
            }
        }
    });
    it('leaves an unknown tool and prose about the tag as text', async () => {
        for (const payload of ['<tool_call name="Nope" arguments={"x":1}></tool_call>', 'Use <tool_call name=...> only in examples.']) {
            const r = await run(payload, 3);
            expect(r.text).toBe(payload);
            expect(r.calls).toEqual([]);
        }
    });
    it('keeps prose after the call', async () => {
        const r = await run('<tool_call name="Bash" arguments={"command":"ls"}></tool_call></tool_call>\n然后继续。', 3);
        expect(r.calls).toHaveLength(1);
        expect(r.text.trim()).toBe('然后继续。');
    });
    it('reads parameters wrapped in an "arguments" parameter', () => {
        const block =
            '<｜DSML｜function_calls>\n<｜DSML｜invoke name="Bash">\n<｜DSML｜parameter name="arguments" string="false">\n<｜DSML｜ parameter name="description" string="true">统计状态数量与文件体积</｜DSML｜parameter>\n<｜DSML｜parameter name="command" string="true">wc -l a.txt</｜DSML｜parameter>\n</｜DSML｜parameter>\n</｜DSML｜invoke>\n</｜DSML｜function_calls>';
        expect(parseDsmlCalls(block, known)).toEqual([{ name: 'Bash', input: '{"description":"统计状态数量与文件体积","command":"wc -l a.txt"}' }]);
    });
});

describe('generative-UI tools written as tags (Discord: WuSix)', () => {
    const uiKnown = (n: string) => ['Bash', 'barChart', 'pieChart', 'widgetRenderer'].includes(n);
    const chart = '{"title":"销量","description":"按季度 > 0","data":[{"label":"Q1","value":3},{"label":"Q2","value":5}]}';
    const cases: [string, string, string][] = [
        ['<barChart title="销量" description="按季度 > 0" data=[{"label":"Q1","value":3},{"label":"Q2","value":5}] />', 'barChart', chart],
        [`<barChart title="销量" description="按季度 > 0" data='[{"label":"Q1","value":3},{"label":"Q2","value":5}]'></barChart>`, 'barChart', chart],
        ['<barChart title="销量" description="按季度 > 0" data=[{"label":"Q1","value":3},{"label":"Q2","value":5}]>', 'barChart', chart],
        ['<pieChart>\n' + chart + '\n</pieChart>', 'pieChart', chart],
        ['<pieChart arguments=' + chart + '/>', 'pieChart', chart],
        [
            '<widgetRenderer title="T" description="D">\n<div class="a">x > y</div>\n</widgetRenderer>',
            'widgetRenderer',
            '{"title":"T","description":"D","html":"<div class=\\"a\\">x > y</div>"}',
        ],
    ];
    it('runs the tool and keeps the prose around it', async () => {
        for (const [payload, name, want] of cases) {
            for (const n of [1, 3, 7, 1000]) {
                const r = await run('看图：\n' + payload + '\n就这些。', n, uiKnown);
                expect(
                    r.calls.map((c) => [c.toolName, c.input]),
                    `${payload} n=${n}`
                ).toEqual([[name, want]]);
                expect(r.finish).toBe('tool-calls');
                expect(r.text.startsWith('看图：')).toBe(true);
                expect(r.text.trim().endsWith('就这些。')).toBe(true);
                expect(r.text).not.toContain('Chart');
            }
        }
    });
    it('leaves prose, an undeclared tag and plain HTML as text', async () => {
        for (const payload of ['用 <barChart> 画柱状图。', '<lineChart title="x" data=[]/>', '<b>bold</b> and <bar>x</bar>', 'a <pie> b']) {
            for (const n of [1, 4, 1000]) {
                const r = await run(payload, n, uiKnown);
                expect(r.text).toBe(payload);
                expect(r.calls).toEqual([]);
            }
        }
        const r = await run('<barChart title="x" data=[]/>', 3);
        expect(r.text).toBe('<barChart title="x" data=[]/>');
        expect(r.calls).toEqual([]);
    });
});

describe('a broken-off DSML call (Discord: WuSix)', () => {
    for (const n of [1, 3, 1000]) {
        it(`is dropped, not shown, chunks of ${n}`, async () => {
            const r = await run('查完就给结论。\n\n<｜｜DSML｜｜ calls>\n<｜DSML｜ parameter name="command" string="true"', n);
            expect(r.text).toBe('查完就给结论。\n\n');
            expect(r.calls).toEqual([]);
        });
        it(`keeps prose that only names the opener, chunks of ${n}`, async () => {
            const r = await run('<｜DSML｜ calls> but no invoke at all', n);
            expect(r.text).toBe('<｜DSML｜ calls> but no invoke at all');
        });
    }
});
