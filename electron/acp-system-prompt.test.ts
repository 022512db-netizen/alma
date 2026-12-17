/**
 * An ACP agent that takes a system prompt gets Alma's on session/new and
 * session/resume — ACP's `systemPrompt` (codex-acp), agy's
 * `_meta.antigravity.systemPrompt.append`, acp-extension-claude's
 * `_meta.systemPrompt.append` — not as "System:" user text pasted into the
 * first prompt, which agy answered as a quote (X: @Xezn_w) and Codex titled
 * every session by (X: @yuhaijun). These run the real acp-ai-provider model
 * against a fake agent process that records what it was sent.
 */
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import {
    ACP_BACKGROUND_NOTICE_PREFIX,
    agentTakesSystemPromptAppend,
    appliedSystemPrompt,
    extractTrailingAcpNotices,
    installAcpSystemPrompt,
    RESEND_INTERVAL_MS,
    setAcpPendingNotices,
    splitLeadingSystem,
    systemPromptChannel,
    withSystemPromptAppend,
} from './acp-system-prompt';
import { loadAcpSdk } from './acp-sdk';

const FAKE_AGENT = String.raw`
const fs = require('node:fs');
const log = process.env.FAKE_LOG;
const append = process.env.FAKE_APPEND === '1';
const std = process.env.FAKE_STD === '1';
const name = process.env.FAKE_NAME || 'fake';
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
                        sessionCapabilities: { resume: {}, ...(std ? { systemPrompt: {} } : {}) },
                        ...(append ? { _meta: { antigravity: { systemPrompt: { append: true } } } } : {}),
                    },
                    agentInfo: { name, version: '1.0.0' },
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
    installAcpSystemPrompt(model, { log: () => {}, ...opts });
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

    it('reads the channel from initialize', () => {
        expect(systemPromptChannel({ agentCapabilities: { sessionCapabilities: { resume: {}, systemPrompt: {} } }, agentInfo: { name: '@agentclientprotocol/codex-acp' } })).toBe('acp');
        expect(systemPromptChannel({ agentCapabilities: { _meta: { antigravity: { systemPrompt: { append: true } } } } })).toBe('agy');
        expect(systemPromptChannel({ agentCapabilities: { sessionCapabilities: { resume: {} } }, agentInfo: { name: 'acp-extension-claude' } })).toBe('claude');
        expect(systemPromptChannel({ agentCapabilities: { sessionCapabilities: { resume: {} } }, agentInfo: { name: 'gemini-cli' } })).toBeNull();
        expect(systemPromptChannel({})).toBeNull();
    });
});

describe('installAcpSystemPrompt with the real provider', () => {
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
    it('gives codex-acp the prompt as ACP systemPrompt, so the first message is the user\'s (X: @yuhaijun)', async () => {
        const model = await makeModel({ FAKE_STD: '1', FAKE_NAME: '@agentclientprotocol/codex-acp' });
        await turn(model, 'You are running inside Alma.', 'fix the build');
        const [created] = sent('session/new');
        expect(created.params.systemPrompt).toEqual({ mode: 'append', content: [{ type: 'text', text: 'You are running inside Alma.' }] });
        expect(created.params._meta).toBeUndefined();
        expect(promptTexts(0)).toEqual(['fix the build']);
        expect(appliedSystemPrompt(model, 'sess-1')).toBe('You are running inside Alma.');
        await turn(model, 'You are running inside Alma.', 'again');
        expect(sent('session/resume')).toHaveLength(0);
        expect(promptTexts(1)).toEqual(['again']);
    });

    it('gives a codex-acp session opened before the turn its prompt through session/resume', async () => {
        const model = await makeModel({ FAKE_STD: '1' });
        await model.initSession();
        expect(sent('session/new')[0].params.systemPrompt).toBeUndefined();
        await turn(model, 'You are Alma.', 'hi');
        const resumes = sent('session/resume');
        expect(resumes).toHaveLength(1);
        expect(resumes[0].params).toEqual({
            sessionId: 'sess-1',
            cwd: dir,
            mcpServers: [{ name: 'alma', command: 'node', args: ['x.js'], env: [] }],
            systemPrompt: { mode: 'append', content: [{ type: 'text', text: 'You are Alma.' }] },
        });
        expect(promptTexts(0)).toEqual(['hi']);
    });

    it('gives acp-extension-claude the prompt as _meta.systemPrompt.append', async () => {
        const model = await makeModel({ FAKE_NAME: 'acp-extension-claude' });
        await turn(model, 'You are Alma.', 'hi');
        const [created] = sent('session/new');
        expect(created.params._meta).toEqual({ systemPrompt: { append: 'You are Alma.' } });
        expect(created.params.systemPrompt).toBeUndefined();
        expect(promptTexts(0)).toEqual(['hi']);
    });

    it('keeps the inline prompt for an acp-extension-claude session opened before the turn', async () => {
        // A resume of a session it holds open changes nothing there.
        const model = await makeModel({ FAKE_NAME: 'acp-extension-claude' });
        await model.initSession();
        await turn(model, 'You are Alma.', 'hi');
        expect(sent('session/resume')).toHaveLength(0);
        expect(promptTexts(0)).toEqual(['System: You are Alma. ', 'hi']);
    });

    it('extracts trailing pn-* personal and thread notices before the current user turn (Discord: lantian_x)', () => {
        const msgs = [
            { id: 'u1', role: 'user', parts: [{ type: 'text', text: 'start herdr' }] },
            { id: 'a1', role: 'assistant', parts: [{ type: 'text', text: 'started' }] },
            { id: 'pn-dup', role: 'assistant', parts: [{ type: 'text', text: 'dup' }], metadata: { personal: { kind: 'herdr-done' }, personalDuplicateOf: 'pn-1' } },
            { id: 'pn-1', role: 'assistant', parts: [{ type: 'text', text: 'Herdr build succeeded' }], metadata: { personal: { kind: 'herdr-done' } } },
            { id: 'tn-skip', role: 'assistant', parts: [{ type: 'text', text: 'silent' }], metadata: { threadNotice: true, noContext: true } },
            { id: 'tn-1', role: 'assistant', parts: [{ type: 'text', text: 'Deploy finished' }], metadata: { threadNotice: true } },
            { id: 'u2', role: 'user', parts: [{ type: 'text', text: 'continue' }] },
        ];
        const notices = extractTrailingAcpNotices(msgs);
        expect(notices).toEqual([
            { id: 'pn-1', text: `${ACP_BACKGROUND_NOTICE_PREFIX}\n\nHerdr build succeeded` },
            {
                id: 'tn-1',
                text: '[Thread notice — posted by an outside process with `alma thread notify`, not typed by the user]\n\nDeploy finished',
            },
        ]);
        // Normal assistant reply after pn-1 stops extraction on the next turn.
        expect(
            extractTrailingAcpNotices([
                ...msgs,
                { id: 'a2', role: 'assistant', parts: [{ type: 'text', text: 'acknowledged' }] },
                { id: 'u3', role: 'user', parts: [{ type: 'text', text: 'next' }] },
            ])
        ).toEqual([]);
    });

    it('injects unseen pn-* notices on reused ACP sessions without duplicating on fresh sessions (Discord: lantian_x)', async () => {
        const model = await makeModel({ FAKE_APPEND: '1' });
        // Turn 1 (fresh): full replay already carries history, so pending notice is not duplicated.
        setAcpPendingNotices(model, [{ id: 'pn-init', text: `${ACP_BACKGROUND_NOTICE_PREFIX}\n\ninit report` }]);
        await turn(model, 'You are Alma.', 'dispatch herdr');
        expect(promptTexts(0)).toEqual(['dispatch herdr']);

        // Turn 2 (reused): pn-done arrived while idle; prepended before user prompt (pn-init deduplicated).
        setAcpPendingNotices(model, [
            { id: 'pn-init', text: `${ACP_BACKGROUND_NOTICE_PREFIX}\n\ninit report` },
            { id: 'pn-done', text: `${ACP_BACKGROUND_NOTICE_PREFIX}\n\nHerdr task finished` },
        ]);
        await turn(model, 'You are Alma.', 'what did it output?');
        expect(promptTexts(1)).toEqual([`${ACP_BACKGROUND_NOTICE_PREFIX}\n\nHerdr task finished`, 'what did it output?']);

        // Turn 3 (reused): already-delivered pn-done is not re-sent.
        setAcpPendingNotices(model, [{ id: 'pn-done', text: `${ACP_BACKGROUND_NOTICE_PREFIX}\n\nHerdr task finished` }]);
        await turn(model, 'You are Alma.', 'thanks');
        expect(promptTexts(2)).toEqual(['thanks']);
    });
});
