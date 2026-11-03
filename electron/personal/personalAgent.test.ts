import * as fs from 'fs';
import * as os from 'os';
import * as path from 'path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PersonalAgent, type PersonalHost, type PersonalNoticeMeta } from './personalAgent';
import {
    classifyToolCall,
    conclusionOf,
    decide,
    DEFAULT_PERSONAL_SETTINGS,
    fallbackTriage,
    inboundKey,
    normalizePersonalSettings,
    parseTriage,
} from './policy';

// ── policy ──────────────────────────────────────────────────────────────

describe('classifyToolCall', () => {
    it('marks sending as the user', () => {
        expect(classifyToolCall('Bash', { command: 'alma telegram send 123 "hi"' })).toContain('send');
        expect(classifyToolCall('Bash', { command: 'alma mail reply abc --body "ok"' })).toContain('send');
        expect(classifyToolCall('Bash', { command: 'gh pr create --title x' })).toContain('send');
        expect(classifyToolCall('Bash', { command: `osascript -e 'tell application "Messages" to send "hi" to buddy "x"'` })).toContain('send');
    });
    it('does not mark reading as sending', () => {
        expect(classifyToolCall('Bash', { command: 'alma mail list' })).not.toContain('send');
        expect(classifyToolCall('Bash', { command: 'ls -la' })).toEqual([]);
    });
    it('marks a purchase in the browser as spending', () => {
        expect(classifyToolCall('BrowserClick', { selector: 'button', text: 'Place order' })).toEqual(expect.arrayContaining(['spend', 'browser']));
        expect(classifyToolCall('BrowserRead', { url: 'https://example.com/checkout' })).toEqual(['browser']);
    });
    it('marks file changes and web reads', () => {
        expect(classifyToolCall('Write', { file_path: '/tmp/x', content: '' })).toEqual(['files']);
        expect(classifyToolCall('WebSearch', { query: 'x' })).toEqual(['web']);
        expect(classifyToolCall('Read', { file_path: '/tmp/x' })).toEqual([]);
    });
});

describe('decide', () => {
    it('takes the strictest rule', () => {
        const p = { ...DEFAULT_PERSONAL_SETTINGS.permissions, browser: 'allow' as const, spend: 'never' as const };
        expect(decide(['browser', 'spend'], p)).toEqual({ mode: 'never', category: 'spend' });
        expect(decide([], p).mode).toBe('allow');
    });
});

describe('settings', () => {
    it('fills defaults and drops junk', () => {
        const s = normalizePersonalSettings({ permissions: { send: 'never', web: 'bogus' }, dailyBudgetUsd: -3 });
        expect(s.permissions.send).toBe('never');
        expect(s.permissions.web).toBe('allow');
        expect(s.dailyBudgetUsd).toBe(DEFAULT_PERSONAL_SETTINGS.dailyBudgetUsd);
        expect(normalizePersonalSettings({ dailyBudgetUsd: null }).dailyBudgetUsd).toBeNull();
    });
});

describe('triage', () => {
    const candidates = [{ id: 't1', title: 'Trip planning' }];
    it('parses a JSON decision, even fenced', () => {
        const d = parseTriage(
            '```json\n{"action":"existing_thread","threadId":"t1","interrupt":true,"summary":"Hotel confirmed","reason":"trip"}\n```',
            candidates,
            true
        );
        expect(d).toMatchObject({ action: 'existing_thread', threadId: 't1', interrupt: true });
    });
    it('refuses an unknown thread', () => {
        const d = parseTriage('{"action":"existing_thread","threadId":"nope","interrupt":false,"summary":"x","reason":"y"}', candidates, true);
        expect(d?.action).not.toBe('existing_thread');
    });
    it('only notifies when handing off is off', () => {
        const d = parseTriage('{"action":"new_thread","interrupt":false,"summary":"x","reason":"y"}', candidates, false);
        expect(d?.action).toBe('notify');
    });
    it('falls back without a model', () => {
        expect(fallbackTriage({ source: 'email', from: 'news@shop.com', subject: 'Weekly deals', text: 'unsubscribe' }).action).toBe('ignore');
        expect(fallbackTriage({ source: 'email', from: 'amy@x.com', subject: 'Dinner?', text: 'Free tonight?' }).action).toBe('notify');
    });
    it('keeps an email conversation together', () => {
        expect(inboundKey({ source: 'email', from: 'A@x.com', subject: 'Re: Plans', text: '' })).toBe(
            inboundKey({ source: 'email', from: 'a@x.com', subject: 'Plans', text: '' })
        );
    });
});

describe('conclusionOf', () => {
    it('takes the first prose paragraph', () => {
        expect(conclusionOf('# Report\n\nFound 3 flights under $900.\n\n| a | b |')).toBe('Found 3 flights under $900.');
        expect(conclusionOf('')).toBe('');
    });
});

// ── the agent ───────────────────────────────────────────────────────────

interface Posted {
    id: string;
    threadId: string;
    text: string;
    meta: PersonalNoticeMeta;
}

function makeHost(over: Partial<PersonalHost> = {}) {
    const threads = new Map<string, Record<string, unknown>>([['main', { title: 'Alma' }]]);
    const posted: Posted[] = [];
    const turns: { threadId: string; text: string; source: string }[] = [];
    const pushes: string[] = [];
    let generating = new Set<string>();
    let n = 0;
    const host: PersonalHost = {
        threadExists: id => threads.has(id),
        threadMetadata: id => threads.get(id) ?? null,
        threadModel: () => 'p:model',
        defaultModel: () => 'p:model',
        isGenerating: id => generating.has(id),
        postNotice: (threadId, text, meta) => {
            if (generating.has(threadId)) return null;
            const id = `m${++n}`;
            posted.push({ id, threadId, text, meta });
            return id;
        },
        updateNoticeMeta: (id, meta) => {
            const p = posted.find(x => x.id === id);
            if (p) p.meta = meta;
        },
        updateNotice: (id, text, meta) => {
            const p = posted.find(x => x.id === id);
            if (!p) return false;
            p.text = text;
            p.meta = meta;
            return true;
        },
        createThread: (title, _model, metadata) => {
            const id = `t${++n}`;
            threads.set(id, { title, ...metadata });
            return id;
        },
        startTurn: async (threadId, _model, text, source) => {
            turns.push({ threadId, text, source });
        },
        messageText: () => 'Booked nothing; found 3 options.\n\nDetails…',
        pushPhone: (_t, title) => pushes.push(title),
        costOf: () => 0.5,
        smallText: async () => null,
        recentThreads: () => [],
        broadcast: () => {},
        ...over,
    };
    return {
        host,
        threads,
        posted,
        turns,
        pushes,
        setGenerating: (ids: string[]) => (generating = new Set(ids)),
    };
}

describe('PersonalAgent', () => {
    let dir: string;
    beforeEach(() => {
        dir = fs.mkdtempSync(path.join(os.tmpdir(), 'personal-'));
        vi.useFakeTimers({ toFake: ['setTimeout'] });
    });
    afterEach(() => {
        vi.useRealTimers();
        fs.rmSync(dir, { recursive: true, force: true });
    });

    function setup(over: Partial<PersonalHost> = {}) {
        const h = makeHost(over);
        const agent = new PersonalAgent(dir);
        agent.attach(h.host);
        agent.setMainThread('main');
        return { agent, ...h };
    }

    it('turns a message sent to the busy main conversation into its own run', async () => {
        const { agent, turns } = setup();
        const run = await agent.dispatchWhileBusy('main', '查一下明天的天气', 'user: hi');
        expect(run).not.toBeNull();
        expect(run!.kind).toBe('dispatch');
        expect(turns[0].threadId).toBe(run!.threadId);
        expect(turns[0].text).toContain('查一下明天的天气');
        expect(turns[0].text).toContain('user: hi');
        expect(await agent.dispatchWhileBusy('other', 'x', '')).toBeNull();
        expect(await agent.dispatchWhileBusy('main', '   ', '')).toBeNull();
    });

    it('reports a dispatched job back to the main conversation', async () => {
        const { agent, posted, turns, pushes } = setup();
        const run = await agent.dispatch({ title: 'Flights', task: 'Find flights' });
        expect(turns[0]).toMatchObject({ threadId: run.threadId, source: 'dispatch' });
        agent.onThreadEvent('generation_completed', {
            threadId: run.threadId!,
            source: 'dispatch',
            assistantMessageId: 'a1',
            model: 'model',
            providerId: 'p',
            usage: { inputTokens: 10 },
        });
        expect(agent.getRun(run.id)).toMatchObject({ status: 'done', costUsd: 0.5, summary: 'Booked nothing; found 3 options.' });
        const reports = posted.filter(p => p.meta.type === 'report');
        expect(reports).toHaveLength(1);
        expect(reports[0].threadId).toBe('main');
        expect(reports[0].text).toContain(`alma://thread/${run.threadId}`);
        expect(reports[0].meta).toMatchObject({ type: 'report', runId: run.id });
        expect(pushes).toHaveLength(1);
        expect(agent.spentToday()).toBe(0.5);
    });

    it('waits for a busy main conversation before posting', async () => {
        const { agent, posted, setGenerating } = setup();
        const run = await agent.dispatch({ task: 'x' });
        setGenerating(['main']);
        agent.onThreadEvent('generation_completed', { threadId: run.threadId!, source: 'dispatch' });
        expect(posted.map(p => p.meta.type)).toEqual(['progress']);
        setGenerating([]);
        vi.advanceTimersByTime(4100);
        expect(posted.map(p => p.meta.type)).toEqual(['progress', 'report']);
    });

    it('keeps one progress card per dispatched job, updated in place', async () => {
        const { agent, posted } = setup();
        const run = await agent.dispatch({ title: 'Flights', task: 'Find flights' });
        const cards = () => posted.filter(p => p.meta.type === 'progress');
        expect(cards()).toHaveLength(1);
        expect(cards()[0].text).toMatch(/\*\*Dispatched:\*\* Flights — working…/);
        expect(cards()[0].text).toContain(`alma://thread/${run.threadId}`);

        await agent.gate('WebSearch', { query: 'SFO HND' }, { threadId: run.threadId, source: 'dispatch' });
        expect(cards()[0].text).toMatch(/working \(1 step\)/);
        // Steps within 15 s are folded into one later rewrite.
        await agent.gate('WebSearch', { query: 'more' }, { threadId: run.threadId, source: 'dispatch' });
        expect(cards()[0].text).toMatch(/\(1 step\)/);
        vi.advanceTimersByTime(15_100);
        expect(cards()[0].text).toMatch(/\(2 steps\)/);

        // A milestone shows at once.
        agent.reportProgress(run.threadId!, 'Found 12 flights;\n comparing the cheapest 5');
        expect(cards()[0].text).toContain('Latest: Found 12 flights; comparing the cheapest 5');

        await agent.gate('Bash', { command: 'alma telegram send 1 "hi"' }, { threadId: run.threadId, source: 'dispatch' });
        expect(cards()[0].text).toMatch(/waiting for your OK/);
        expect(cards()[0].meta.status).toBe('waiting');

        const [approval] = agent.pendingApprovals();
        await agent.decideApproval(approval.id, true);
        agent.onThreadEvent('generation_completed', { threadId: run.threadId!, source: 'dispatch' });
        expect(cards()).toHaveLength(1);
        expect(cards()[0].text).toMatch(/— done after 3 steps\./);
        expect(cards()[0].meta.status).toBe('done');
        expect(() => agent.reportProgress(run.threadId!, 'late')).toThrow(/not a running background run/);
        expect(() => agent.reportProgress('main', 'x')).toThrow();
    });

    it('a progress card that waited for a busy main conversation shows where the run is now', async () => {
        const { agent, posted, setGenerating } = setup();
        setGenerating(['main']);
        const run = await agent.dispatch({ title: 'Draft', task: 'Write it' });
        agent.reportProgress(run.threadId!, 'Outline done');
        expect(posted).toHaveLength(0);
        setGenerating([]);
        vi.advanceTimersByTime(4100);
        expect(posted[0].meta.type).toBe('progress');
        expect(posted[0].text).toContain('Latest: Outline done');
    });

    it('routes Mac notifications only when switched on, and drops the ignored ones from the list', async () => {
        const { agent, posted } = setup();
        const batch = { bundleId: 'com.tinyspeck.slackmacgap', app: 'Slack', subject: 'Slack: 2 notifications', text: 'Amy: lunch?\nBob: deploy is red' };
        await agent.onNotifications(batch);
        expect(agent.listRuns(10)).toHaveLength(0);

        agent.updateSettings({ routing: { ...agent.settings().routing, notifications: true } });
        // No model: the fallback ignores notifications (the user already saw them on the Mac).
        await agent.onNotifications(batch);
        expect(agent.listRuns(10)).toHaveLength(0);
        expect(posted).toHaveLength(0);
    });

    it('a notification that needs the user is noted under the app name', async () => {
        const decision = '{"action":"notify","interrupt":true,"summary":"Deploy on main is red","reason":"needs action"}';
        const { agent, posted, pushes } = setup({ smallText: async () => decision });
        agent.updateSettings({ routing: { ...agent.settings().routing, notifications: true } });
        await agent.onNotifications({ bundleId: 'com.github.GitHubClient', app: 'GitHub', subject: 'CI failed', text: 'main: build failed' });
        expect(agent.listRuns(5)[0]).toMatchObject({ kind: 'inbound', title: 'CI failed' });
        expect(posted[0].text).toContain('Deploy on main is red');
        expect(pushes[0]).toContain('GitHub');
        expect(agent.overview().notifications).toEqual({ status: 'off', apps: [] });
    });

    it('gates only background turns', async () => {
        const { agent } = setup();
        const send = { command: 'alma telegram send 1 "hi"' };
        expect(await agent.gate('Bash', send, { threadId: 'main', source: undefined })).toBeNull();
        const run = await agent.dispatch({ task: 'x' });
        const held = await agent.gate('Bash', send, { threadId: run.threadId, source: 'dispatch' });
        expect(held).toMatch(/Held for the user's approval/);
        expect(await agent.gate('Bash', { command: 'ls' }, { threadId: run.threadId, source: 'dispatch' })).toBeNull();
    });

    it('holds, then resumes on approval and allows the step once', async () => {
        const { agent, posted, turns } = setup();
        const run = await agent.dispatch({ task: 'Text Amy' });
        const send = { command: 'alma telegram send 1 "hi"' };
        await agent.gate('Bash', send, { threadId: run.threadId, source: 'dispatch' });
        const [approval] = agent.pendingApprovals();
        expect(posted.find(p => p.meta.type === 'approval')?.meta.approvalId).toBe(approval.id);
        // The model stops; the run is waiting, not done.
        agent.onThreadEvent('generation_completed', { threadId: run.threadId!, source: 'dispatch' });
        expect(agent.getRun(run.id)?.status).toBe('waiting');
        // Same request again is not a second card.
        await agent.gate('Bash', send, { threadId: run.threadId, source: 'dispatch' });
        expect(posted.filter(p => p.meta.type === 'approval')).toHaveLength(1);

        await agent.decideApproval(approval.id, true);
        expect(posted.find(p => p.meta.type === 'approval')?.meta.status).toBe('approved');
        expect(turns.at(-1)).toMatchObject({ threadId: run.threadId, source: 'dispatch' });
        expect(await agent.gate('Bash', send, { threadId: run.threadId, source: 'dispatch' })).toBeNull();
        expect(await agent.gate('Bash', send, { threadId: run.threadId, source: 'dispatch' })).toMatch(/Held/);
    });

    it('a background run cannot approve itself', async () => {
        const { agent } = setup();
        const run = await agent.dispatch({ task: 'x' });
        expect(await agent.gate('Bash', { command: 'alma personal approve abc' }, { threadId: run.threadId, source: 'dispatch' })).toMatch(/only the user/);
    });

    it('never-rules block outright', async () => {
        const { agent } = setup();
        agent.updateSettings({ permissions: { ...DEFAULT_PERSONAL_SETTINGS.permissions, files: 'never' } });
        expect(await agent.gate('Write', { file_path: '/x' }, { threadId: 'any', source: 'cron' })).toMatch(/Blocked by the user's rules/);
    });

    it('stops background work at the daily budget', async () => {
        const { agent, posted } = setup({ costOf: () => 6 });
        const run = await agent.dispatch({ task: 'x' });
        agent.onThreadEvent('generation_completed', { threadId: run.threadId!, source: 'dispatch', model: 'm', usage: { inputTokens: 1 } });
        expect(await agent.gate('Read', {}, { threadId: run.threadId, source: 'dispatch' })).toMatch(/daily budget/);
        await expect(agent.dispatch({ task: 'y' })).rejects.toThrow(/budget/);
        const obs = agent.cronObserver();
        expect(obs.beforeRun({ id: 'j', name: 'Daily brief' })).toMatch(/budget/);
        obs.onRunEnd({ id: 'j', name: 'Daily brief' }, 'r1', null, '[Skipped] Daily background budget');
        expect(agent.listRuns(5)[0]).toMatchObject({ kind: 'routine', status: 'skipped' });
        expect(posted.some(p => p.text.includes('Background budget reached'))).toBe(true);
    });

    it('reports routines, but not empty ones or ones in the main conversation', () => {
        const { agent, posted } = setup();
        const obs = agent.cronObserver();
        obs.onRunStart({ id: 'j', name: 'News' }, 'r1', 'c1');
        obs.onRunEnd({ id: 'j', name: 'News' }, 'r1', 'Three things happened today.', null, 'c1');
        obs.onRunStart({ id: 'j', name: 'News' }, 'r2', 'c2');
        obs.onRunEnd({ id: 'j', name: 'News' }, 'r2', '(no output)', null, 'c2');
        obs.onRunStart({ id: 'k', name: 'Check-in' }, 'r3', 'main');
        obs.onRunEnd({ id: 'k', name: 'Check-in' }, 'r3', 'Hi!', null, 'main');
        expect(posted.map(p => p.text)).toEqual([expect.stringContaining('Three things happened today.')]);
        expect(agent.listRuns(10).map(r => r.status)).toEqual(['done', 'done', 'done']);
    });

    it('routes an inbound message and keeps the conversation in one thread', async () => {
        const decision = '{"action":"new_thread","title":"Dinner with Amy","interrupt":true,"summary":"Amy asks about dinner","reason":"personal"}';
        const { agent, turns, posted, pushes } = setup({ smallText: async () => decision });
        const first = await agent.inbound({ source: 'email', from: 'amy@x.com', subject: 'Dinner?', text: 'Free tonight?' });
        expect(first.decision.action).toBe('new_thread');
        expect(turns[0].source).toBe('routed');
        expect(posted[0].text).toContain('Amy asks about dinner');
        expect(pushes).toHaveLength(1);
        const second = await agent.inbound({ source: 'email', from: 'amy@x.com', subject: 'Re: Dinner?', text: '7pm?' });
        expect(second.decision.action).toBe('existing_thread');
        expect(second.run.threadId).toBe(first.run.threadId);
    });

    it('ignores noise quietly', async () => {
        const { agent, posted } = setup({ smallText: async () => '{"action":"ignore","interrupt":false,"summary":"newsletter","reason":"marketing"}' });
        const { run } = await agent.inbound({ source: 'email', from: 'deals@shop.com', subject: 'Sale', text: '50% off' });
        expect(run.status).toBe('done');
        expect(posted).toHaveLength(0);
    });

    it('tells the main conversation its role, and background runs their rules', async () => {
        const { agent } = setup();
        expect(agent.contextFor('main', undefined)).toMatch(/alma personal dispatch/);
        expect(agent.contextFor('main', 'cron')).toMatch(/Background run rules/);
        expect(agent.contextFor('other', undefined)).toBeNull();
        const run = await agent.dispatch({ task: 'x' });
        expect(agent.contextFor(run.threadId!, 'background-resume')).toMatch(/Background run rules/);
        expect(agent.ownsNotification(run.threadId!)).toBe(true);
        expect(agent.ownsNotification('main')).toBe(false);
    });

    it('keeps its state across restarts', async () => {
        const { agent } = setup();
        await agent.dispatch({ task: 'x' });
        const again = new PersonalAgent(dir);
        again.attach(makeHost().host);
        expect(again.listRuns(5)).toHaveLength(1);
        expect(again.settings().threadId).toBe('main');
    });
});
