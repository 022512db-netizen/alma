/**
 * agy takes Alma's system prompt as `_meta.antigravity.systemPrompt.append`
 * on session/new and session/resume, not as "System:" user text pasted into
 * the first prompt (X: @Xezn_w). These run the real acp-ai-provider model
 * against a fake agent process that records what it was sent.
 */
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import {
    agentTakesSystemPromptAppend,
    appliedSystemPrompt,
    installAgySystemPrompt,
    RESEND_INTERVAL_MS,
    splitLeadingSystem,
    withSystemPromptAppend,
} from './acp-agy-system-prompt';
import { loadAcpSdk } from './acp-sdk';

const FAKE_AGENT = String.raw`
const fs = require('node:fs');
const log = process.env.FAKE_LOG;
const append = process.env.FAKE_APPEND === '1';
const failResume = process.env.FAKE_FAIL_RESUME === '1';
let buf = '';
let n = 0;
const send = m => process.stdout.write(JSON.stringify(m) + '\n');
process.stdin.on('data', d => {
    buf += d;
    let i;
    while ((i = buf.indexOf('\n')) >= 0) {
        const line = buf.slice(0, i);
        buf = buf.slice(i + 1);
        if (!line.trim()) continue;
        const m = JSON.parse(line);
        if (m.id === undefined || !m.method) continue;
        fs.appendFileSync(log, JSON.stringify({ method: m.method, params: m.params }) + '\n');
        const reply = result => send({ jsonrpc: '2.0', id: m.id, result });
        switch (m.method) {
            case 'initialize':
                reply({
                    protocolVersion: 1,
                    agentCapabilities: {
                        loadSession: true,
                        sessionCapabilities: { resume: {} },
                        ...(append ? { _meta: { antigravity: { systemPrompt: { append: true } } } } : {}),
                    },
                    authMethods: [],
                });
                break;
            case 'session/new':
                reply({ sessionId: 'sess-' + ++n });
                break;
            case 'session/resume':
                if (failResume) send({ jsonrpc: '2.0', id: m.id, error: { code: -32603, message: 'no' } });
                else reply({});
                break;
            case 'session/prompt':
                reply({ stopReason: 'end_turn' });
                break;
            default:
                reply({});
        }
    }
});
`;

type Sent = { method: string; params: Record<string, unknown> };

let dir: string;
let logPath: string;
let agentPath: string;
const models: Array<{ forceCleanup?: () => void }> = [];

beforeEach(() => {
    dir = mkdtempSync(join(tmpdir(), 'alma-agy-sysprompt-'));
    logPath = join(dir, 'sent.log');
    agentPath = join(dir, 'agent.cjs');
    writeFileSync(agentPath, FAKE_AGENT);
    writeFileSync(logPath, '');
});

afterEach(() => {
    for (const m of models.splice(0)) m.forceCleanup?.();
    rmSync(dir, { recursive: true, force: true });
});

function sent(method?: string): Sent[] {
    const all = readFileSync(logPath, 'utf8')
        .split('\n')
        .filter(Boolean)
        .map(l => JSON.parse(l) as Sent);
    return method ? all.filter(s => s.method === method) : all;
}

function promptTexts(i: number): string[] {
    const p = sent('session/prompt')[i];
    return (p.params.prompt as Array<{ text?: string }>).map(b => b.text ?? '');
}

async function makeModel(env: Record<string, string>, opts: { now?: () => number } = {}) {
    const { createACPProvider } = await loadAcpSdk();
    const provider = createACPProvider({
        command: process.execPath,
        args: [agentPath],
        env: { FAKE_LOG: logPath, ...env },
        session: { cwd: dir, mcpServers: [{ name: 'alma', command: 'node', args: ['x.js'], env: [] }] },
        persistSession: true,
    } as Parameters<typeof createACPProvider>[0]);
    const model = provider.languageModel() as unknown as {
        doStream: (o: unknown) => Promise<{ stream: ReadableStream<unknown> }>;
        initSession: (tools?: unknown) => Promise<unknown>;
        forceCleanup: () => void;
    };
    models.push(model);
    installAgySystemPrompt(model, { log: () => {}, ...opts });
    return model;
}

async function turn(model: Awaited<ReturnType<typeof makeModel>>, system: string, user: string, history: unknown[] = []) {
    const { stream } = await model.doStream({
        prompt: [
            { role: 'system', content: system },
            ...history,
            { role: 'user', content: [{ type: 'text', text: user }] },
        ],
    });
    const reader = stream.getReader();
    while (!(await reader.read()).done) {
        /* drain */
    }
}

describe('splitLeadingSystem', () => {
    it('takes the leading system messages and keeps the rest', () => {
        const prompt = [
            { role: 'system', content: 'You are Alma.' },
            { role: 'system', content: 'Skills: none.' },
            { role: 'user', content: [] },
            { role: 'system', content: 'legacy' },
        ];
        const { system, rest } = splitLeadingSystem(prompt);
        expect(system).toBe('You are Alma.\n\nSkills: none.');
        expect(rest).toEqual(prompt.slice(2));
    });

    it('is empty without a leading system message', () => {
        const prompt = [{ role: 'user', content: [] }];
        expect(splitLeadingSystem(prompt)).toEqual({ system: '', rest: prompt });
    });
});

describe('withSystemPromptAppend / agentTakesSystemPromptAppend', () => {
    it('keeps other _meta keys', () => {
        expect(withSystemPromptAppend({ x: 1, antigravity: { eagerMcpServers: ['a'] } }, 'P')).toEqual({
            x: 1,
            antigravity: { eagerMcpServers: ['a'], systemPrompt: { append: 'P' } },
        });
        expect(withSystemPromptAppend(undefined, 'P')).toEqual({ antigravity: { systemPrompt: { append: 'P' } } });
    });

    it('reads the capability from initialize', () => {
        expect(agentTakesSystemPromptAppend({ agentCapabilities: { _meta: { antigravity: { systemPrompt: { append: true } } } } })).toBe(true);
        expect(agentTakesSystemPromptAppend({ agentCapabilities: { _meta: { antigravity: { tier: true } } } })).toBe(false);
        expect(agentTakesSystemPromptAppend({})).toBe(false);
    });
});

describe('installAgySystemPrompt with the real provider', () => {
    it('hands the system prompt over on session/new and sends no "System:" block', async () => {
        const model = await makeModel({ FAKE_APPEND: '1' });
        await turn(model, 'You are Alma.', 'hi', [
            { role: 'user', content: [{ type: 'text', text: 'earlier' }] },
            { role: 'assistant', content: [{ type: 'text', text: 'reply' }] },
        ]);
        const [created] = sent('session/new');
        expect(created.params._meta).toEqual({ antigravity: { systemPrompt: { append: 'You are Alma.' } } });
        expect(created.params.mcpServers).toEqual([{ name: 'alma', command: 'node', args: ['x.js'], env: [] }]);
        const texts = promptTexts(0);
        expect(texts.some(t => t.startsWith('System:'))).toBe(false);
        // The fresh session still gets the history.
        expect(texts).toEqual(['earlier', 'Assistant: reply', 'hi']);
        expect(sent('session/resume')).toHaveLength(0);
        expect(appliedSystemPrompt(model, 'sess-1')).toBe('You are Alma.');

        // Same prompt next turn: nothing more goes.
        await turn(model, 'You are Alma.', 'again');
        expect(sent('session/resume')).toHaveLength(0);
        expect(promptTexts(1)).toEqual(['again']);
    });

    it('gives a session opened before the turn its prompt through session/resume', async () => {
        const model = await makeModel({ FAKE_APPEND: '1' });
        await model.initSession();
        expect(sent('session/new')[0].params._meta).toBeUndefined();
        await turn(model, 'You are Alma.', 'hi');
        const resumes = sent('session/resume');
        expect(resumes).toHaveLength(1);
        expect(resumes[0].params).toEqual({
            sessionId: 'sess-1',
            cwd: dir,
            mcpServers: [{ name: 'alma', command: 'node', args: ['x.js'], env: [] }],
            _meta: { antigravity: { systemPrompt: { append: 'You are Alma.' } } },
        });
        expect(promptTexts(0)).toEqual(['hi']);
    });

    it('sends a changed prompt again only after the resend interval', async () => {
        let now = 1_000_000;
        const model = await makeModel({ FAKE_APPEND: '1' }, { now: () => now });
        await turn(model, 'Date: Monday.', 'one');
        now += 60_000;
        await turn(model, 'Date: Tuesday.', 'two');
        expect(sent('session/resume')).toHaveLength(0);
        now += RESEND_INTERVAL_MS;
        await turn(model, 'Date: Tuesday.', 'three');
        const resumes = sent('session/resume');
        expect(resumes).toHaveLength(1);
        expect(resumes[0].params._meta).toEqual({ antigravity: { systemPrompt: { append: 'Date: Tuesday.' } } });
        expect(promptTexts(2)).toEqual(['three']);
    });

    it('keeps the inline prompt for an agent without the capability', async () => {
        const model = await makeModel({});
        await turn(model, 'You are Alma.', 'hi');
        expect(sent('session/new')[0].params._meta).toBeUndefined();
        expect(promptTexts(0)).toEqual(['System: You are Alma. ', 'hi']);
        expect(sent('session/resume')).toHaveLength(0);
    });

    it('falls back to the inline prompt when the resume fails', async () => {
        const model = await makeModel({ FAKE_APPEND: '1', FAKE_FAIL_RESUME: '1' });
        await model.initSession();
        await turn(model, 'You are Alma.', 'hi');
        expect(sent('session/resume')).toHaveLength(1);
        expect(promptTexts(0)).toEqual(['System: You are Alma. ', 'hi']);
        // Later turns send only the new message, as the provider does.
        await turn(model, 'You are Alma.', 'again');
        expect(promptTexts(1)).toEqual(['again']);
    });
});
