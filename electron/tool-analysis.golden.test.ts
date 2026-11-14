/**
 * The differential golden for the Go port (server-go/internal/toolanalysis):
 * every case in testdata/cases.json run through analyzeToolsForMessage (the
 * model call stubbed with the case's answer) or excerptText, one JSON line
 * each. `TOOL_ANALYSIS_GOLDEN_UPDATE=1` writes golden.jsonl; otherwise the
 * output must equal it. The Go test reads the same cases and compares its
 * own output to the same file, byte for byte.
 */
import crypto from 'crypto';
import fs from 'fs';
import path from 'path';
import { describe, expect, it, vi } from 'vitest';
import { wellFormedJsonStringify } from './well-formed-json';

const TESTDATA = path.join(__dirname, '..', 'server-go', 'internal', 'toolanalysis', 'testdata');
const GOLDEN = path.join(TESTDATA, 'golden.jsonl');

type Part = { type: string; text: string };
interface Case {
    op: 'analyze' | 'excerpt';
    name: string;
    platform?: string;
    relay?: boolean;
    message?: string;
    model?: string;
    context?: Array<{ role: 'user' | 'assistant'; text: string }>;
    mcpTools?: Array<{ id: string; name: string; description: string; serverName: string }>;
    content?: Part[];
    usage?: { inputTokens?: number; outputTokens?: number };
    throw?: string;
    providerNull?: boolean;
    showSystem?: boolean;
    text?: string;
    max?: number;
}

const state = vi.hoisted(() => ({
    relay: false,
    providerNull: false,
    calls: [] as Array<{ instructions: string; prompt: string }>,
    next: null as null | { content?: Part[]; usage?: object; throw?: string },
}));

vi.mock('ai', () => ({
    generateText: vi.fn(async (opts: { instructions: string; prompt: string }) => {
        state.calls.push({ instructions: opts.instructions, prompt: opts.prompt });
        const n = state.next!;
        if (n.throw) throw new Error(n.throw);
        const content = n.content ?? [];
        const reasoning = content.filter(p => p.type === 'reasoning');
        // As the SDK derives them from the step's content.
        return {
            text: content
                .filter(p => p.type === 'text')
                .map(p => p.text)
                .join(''),
            reasoningText: reasoning.length ? reasoning.map(p => p.text).join('') : undefined,
            content,
            usage: n.usage,
        };
    }),
}));
vi.mock('./tool-model', () => ({ getEffectiveToolModel: async () => ({ model: null }) }));
vi.mock('./ai-model', () => ({ getAIModelByProviderId: async () => (state.providerNull ? null : {}) }));
vi.mock('./tools/chromeRelayManager', () => ({ chromeRelayManager: { isConnected: () => state.relay } }));

async function load(platform: string) {
    const real = process.platform;
    Object.defineProperty(process, 'platform', { value: platform });
    try {
        vi.resetModules();
        return await import('./tool-analysis');
    } finally {
        Object.defineProperty(process, 'platform', { value: real });
    }
}

describe('tool-analysis golden (server-go/internal/toolanalysis)', () => {
    it('matches testdata/golden.jsonl', async () => {
        const mods: Record<string, Awaited<ReturnType<typeof load>>> = { darwin: await load('darwin'), linux: await load('linux') };
        const { excerptText } = await import('./analysis-input');
        const cases = JSON.parse(fs.readFileSync(path.join(TESTDATA, 'cases.json'), 'utf8')) as Case[];
        const lines: string[] = [];
        for (const c of cases) {
            if (c.op === 'excerpt') {
                lines.push(wellFormedJsonStringify({ name: c.name, out: excerptText(c.text!, c.max!) })!);
                continue;
            }
            state.relay = !!c.relay;
            state.providerNull = !!c.providerNull;
            state.calls = [];
            state.next = { content: c.content, usage: c.usage, throw: c.throw };
            const mod = mods[c.platform ?? 'darwin'];
            const result = await mod.analyzeToolsForMessage(c.message!, undefined, c.context, c.mcpTools, c.model || undefined);
            const out: Record<string, unknown> = { name: c.name };
            const call = state.calls[0];
            if (call) {
                out.systemSha = crypto.createHash('sha256').update(call.instructions).digest('hex');
                if (c.showSystem) out.system = call.instructions;
                out.prompt = call.prompt;
            }
            out.result = result;
            lines.push(wellFormedJsonStringify(out)!);
        }
        const got = lines.join('\n') + '\n';
        if (process.env.TOOL_ANALYSIS_GOLDEN_UPDATE === '1') fs.writeFileSync(GOLDEN, got);
        expect(got.split('\n')).toEqual(fs.readFileSync(GOLDEN, 'utf8').split('\n'));
    });
});
