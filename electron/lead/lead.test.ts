import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { almaState, herdrState, leadBashRefusal, leadContext, parseRef, reportText } from './core';
import { LeadError, LeadService, type LeadHost } from './lead';
import { isLeadThread, leadBashGate, leadToolGate, setLeadThreadCheck } from './gate';
import { LEAD_SKILL_BODY } from './skill';

describe('lead core', () => {
    it('parses references', () => {
        expect(parseRef('alma:t1')).toEqual({ kind: 'alma', threadId: 't1' });
        expect(parseRef('alma://thread/t1')).toEqual({ kind: 'alma', threadId: 't1' });
        expect(parseRef('herdr:w2:p7')).toEqual({ kind: 'herdr', pane: 'w2:p7', computerId: null });
        expect(parseRef('herdr:0123456789abcdef/hc:t3')).toEqual({ kind: 'herdr', pane: 'hc:t3', computerId: '0123456789abcdef' });
        expect(parseRef('herdr:')).toBeNull();
        expect(parseRef('thread:x')).toBeNull();
        expect(parseRef(3)).toBeNull();
    });

    it('maps states', () => {
        expect(almaState('running', { waitsOnUser: false, answered: false })).toBe('starting');
        expect(almaState('running', { waitsOnUser: true, answered: true })).toBe('needs_you');
        expect(almaState('done', { waitsOnUser: false, answered: true })).toBe('done');
        expect(herdrState({ agent: 'claude', status: 'blocked' }, { online: true, fresh: false })).toBe('needs_you');
        expect(herdrState({ agent: 'claude', status: 'done' }, { online: true, fresh: true })).toBe('starting');
        expect(herdrState(null, { online: true, fresh: false })).toBe('missing');
    });

    it('lets a lead run alma and text filters only', () => {
        expect(leadBashRefusal('alma lead status')).toBeNull();
        expect(leadBashRefusal('alma lead read #2 --limit 40 | tail -n 50')).toBeNull();
        expect(leadBashRefusal("alma lead spawn --agent codex 'Fix it' --file - <<'EOF'\nrm -rf / > x\nEOF")).toBeNull();
        expect(leadBashRefusal('alma lead wait 2>&1 | head')).toBeNull();
        expect(leadBashRefusal('rm -rf build')).not.toBeNull();
        expect(leadBashRefusal('echo hi > notes.md')).not.toBeNull();
        expect(leadBashRefusal('alma lead status; npm test')).not.toBeNull();
        expect(leadBashRefusal('echo $(touch x)')).not.toBeNull();
        expect(leadBashRefusal('sed -i s/a/b/ f')).not.toBeNull();
        expect(leadBashRefusal('alma run "make it"')).not.toBeNull();
    });

    it('writes the report and the lead context', () => {
        const r = reportText([{ n: 2, title: 'Tests', agent: 'codex', computer: 'mac1', state: 'done', lastReply: 'All green.' }], 1);
        expect(r).toContain('#2 "Tests" (Codex on mac1) finished.');
        expect(r).toContain('All green.');
        expect(r).toContain('1 other thread is still working.');
        const c = leadContext({ ref: 'alma:l', title: 'L', goal: 'Ship it', children: [{ n: 1, title: 'A', agent: 'alma', computer: null, state: 'working', archived: false }] });
        expect(c).toContain('Goal: Ship it');
        expect(c).toContain('#1 A — Alma, working');
    });

    it('keeps the two skill copies the same', () => {
        const bundled = fs.readFileSync(path.join(__dirname, '../skills/bundled/lead/SKILL.md'), 'utf8');
        expect(bundled.slice(bundled.indexOf('# Lead'))).toBe(LEAD_SKILL_BODY);
    });
});

type Pane = { pane_id: string; agent: string | null; agent_status: string; turn_title?: string; cwd?: string };

function fakeHost() {
    const threads = new Map<string, { title: string; projectId: string | null; cwd: string | null; state: string; reply: string | null; messages: { role: string; text: string }[] }>();
    const panes: Pane[] = [];
    const sent: { threadId: string; text: string; fromThreadId?: string }[] = [];
    const leadTurns: { threadId: string; text: string }[] = [];
    const notices: { threadId: string; text: string }[] = [];
    const herdrStarts: Record<string, unknown>[] = [];
    let nextId = 1;
    let leadBusy = false;
    const host: LeadHost = {
        thread: id => {
            const t = threads.get(id);
            return t ? { id, title: t.title, projectId: t.projectId, cwd: t.cwd } : null;
        },
        createThread: (title, opts) => {
            const id = `t${++nextId}`;
            threads.set(id, { title, projectId: opts.projectId ?? null, cwd: null, state: 'idle', reply: null, messages: [] });
            return id;
        },
        sendAlma: async (threadId, text, opts) => {
            sent.push({ threadId, text, ...(opts.fromThreadId ? { fromThreadId: opts.fromThreadId } : {}) });
            const t = threads.get(threadId)!;
            t.state = 'running';
            t.messages.push({ role: 'user', text });
            return { status: 202, body: { ok: true } };
        },
        almaStatus: id => {
            const t = threads.get(id);
            return t ? { state: t.state, reply: t.reply, answered: !!t.reply } : null;
        },
        waitsOnUser: async () => false,
        almaMessages: id => threads.get(id)?.messages ?? null,
        leadTurn: async (threadId, text) => {
            if (leadBusy) return 'busy';
            leadTurns.push({ threadId, text });
            return 'started';
        },
        notice: (threadId, text) => notices.push({ threadId, text }),
        herdr: () => ({
            online: () => true,
            ensureOnline: async () => true,
            snapshot: () => ({ panes }),
            join: () => () => {},
            start: async body => {
                herdrStarts.push(body);
                if (body.title === 'Blocked') {
                    panes.push({ pane_id: 'w1:p99', agent: body.agent ?? 'claude', agent_status: 'blocked' });
                    throw new Error('that chat is waiting on the user; answer it first, or open a new chat');
                }
                if (body.pane) return { pane_id: body.pane, workspace_id: 'w1', agent: 'claude', reused: true, cwd: '/' } as never;
                const pane_id = `w1:p${++nextId}`;
                panes.push({ pane_id, agent: body.agent ?? 'claude', agent_status: 'idle', turn_title: body.title, cwd: body.cwd });
                return { pane_id, workspace_id: 'w1', agent: body.agent, reused: false, cwd: body.cwd } as never;
            },
            call: async () => null,
            lastReply: async paneId => `reply of ${paneId}`,
            messages: async () => [],
            mainThread: () => null,
        }),
        herdrMessages: async () => [{ role: 'user', text: 'hello' }],
        computers: async () => [{ id: '0123456789abcdef', label: 'mac1', state: 'ready' }],
        remote: async (_id, method, p) => {
            if (method === 'POST' && p === 'task') return { status: 200, body: { result: { pane_id: 'w9:p1' } } };
            if (p === 'workspaces') return { status: 200, body: { workspaces: [{ chats: [{ pane_id: 'w9:p1', agent: 'codex', status: 'working', title: 'Remote' }] }] } };
            return { status: 200, body: { page: { items: [] } } };
        },
        installedAgents: async () => ['claude', 'codex'],
        defaultAgent: () => 'claude',
        summarize: async () => 'SUMMARY',
    };
    return {
        host,
        threads,
        panes,
        sent,
        leadTurns,
        notices,
        herdrStarts,
        setLeadBusy: (b: boolean) => (leadBusy = b),
    };
}

describe('LeadService', () => {
    let dir: string;
    let now: number;
    beforeEach(() => {
        dir = fs.mkdtempSync(path.join(os.tmpdir(), 'lead-'));
        now = 1_000_000;
    });
    afterEach(() => fs.rmSync(dir, { recursive: true, force: true }));

    const make = (f = fakeHost()) => {
        f.threads.set('lead1', { title: 'Release 2.0', projectId: 'ws1', cwd: '/code/app', state: 'idle', reply: null, messages: [] });
        const svc = new LeadService({ file: path.join(dir, 'leads.json'), host: f.host, now: () => now });
        return { f, svc };
    };

    it('turns lead mode on and gives the lead its context', () => {
        const { svc } = make();
        expect(svc.isLeadThread('lead1')).toBe(false);
        const info = svc.startLead({ ref: 'alma:lead1', goal: 'Ship 2.0' });
        expect(info).toMatchObject({ ref: 'alma:lead1', title: 'Release 2.0', goal: 'Ship 2.0', active: true, open: { threadId: 'lead1' } });
        expect(svc.isLeadThread('lead1')).toBe(true);
        expect(svc.contextFor('lead1')).toContain('Goal: Ship 2.0');
        svc.stopLead({ ref: 'alma:lead1' });
        expect(svc.contextFor('lead1')).toBeNull();
    });

    it('refuses a lead chat a shell command through the gate', () => {
        const { svc } = make();
        svc.startLead({ ref: 'alma:lead1' });
        setLeadThreadCheck(id => svc.isLeadThread(id));
        try {
            expect(isLeadThread('lead1')).toBe(true);
            expect(leadBashGate('lead1', 'alma lead status')).toBeNull();
            expect(leadBashGate('lead1', 'npm test')).toMatch(/lead/i);
            expect(leadBashGate('other', 'npm test')).toBeNull();
        } finally {
            setLeadThreadCheck(null);
        }
    });

    it('leaves a lead turn no tool that does the work', () => {
        const { svc } = make();
        svc.startLead({ ref: 'alma:lead1' });
        setLeadThreadCheck(id => svc.isLeadThread(id));
        const names = ['Bash', 'BashOutput', 'KillShell', 'Skill', 'WebSearch', 'AskUserQuestion', 'run_script', 'Task', 'Read', 'Write', 'Edit', 'ToolSearch', 'pieChart'];
        const tools = Object.fromEntries(names.map(n => [n, { n }]));
        const keys = { effectiveToolKeys: names, initialActiveTools: ['Bash', 'Read', 'ToolSearch'] };
        try {
            const lead = leadToolGate('lead1', tools, keys);
            expect(Object.keys(lead.tools!)).toEqual(['Bash', 'BashOutput', 'KillShell', 'Skill', 'WebSearch', 'AskUserQuestion', 'pieChart']);
            expect(lead.effectiveToolKeys).toEqual(Object.keys(lead.tools!));
            expect(lead.initialActiveTools).toEqual(['Bash']);
            const other = leadToolGate('other', tools, keys);
            expect(other.tools).toBe(tools);
            expect(other.effectiveToolKeys).toBe(names);
        } finally {
            setLeadThreadCheck(null);
        }
    });

    it('spawns an Alma thread, reports its stop once, and not after wait told it', async () => {
        const { f, svc } = make();
        svc.startLead({ ref: 'alma:lead1' });
        const child = await svc.spawn({ lead: 'alma:lead1', title: 'Research', brief: 'Find the docs' });
        expect(child).toMatchObject({ n: 1, agent: 'alma', kind: 'alma', state: 'starting', origin: 'spawn' });
        expect(f.sent[0]).toMatchObject({ fromThreadId: 'lead1' });
        expect(f.sent[0].text).toContain('Find the docs');
        expect(f.sent[0].text).toContain('thread #1');
        const id = child.open.threadId!;
        expect(f.threads.get(id)!.projectId).toBe('ws1');

        await svc.sweep();
        expect(f.leadTurns).toHaveLength(0);
        f.threads.get(id)!.state = 'done';
        f.threads.get(id)!.reply = 'Found them.';
        await svc.sweep();
        expect(f.leadTurns).toHaveLength(1);
        expect(f.leadTurns[0].text).toContain('Found them.');
        await svc.sweep();
        expect(f.leadTurns).toHaveLength(1);

        // A follow-up, then wait: what wait returned is not reported again.
        await svc.send({ lead: 'alma:lead1', child: '#1', text: 'More' });
        f.threads.get(id)!.state = 'done';
        f.threads.get(id)!.reply = 'More found.';
        const w = await svc.wait({ lead: 'alma:lead1', children: ['#1'], timeoutMs: 1000 });
        expect(w.timedOut).toBe(false);
        expect(w.children[0]).toMatchObject({ state: 'done', lastReply: 'More found.' });
        await svc.sweep();
        expect(f.leadTurns).toHaveLength(1);
    });

    it('holds a report while the lead is mid-turn', async () => {
        const { f, svc } = make();
        svc.startLead({ ref: 'alma:lead1' });
        const child = await svc.spawn({ lead: 'alma:lead1', title: 'A', brief: 'a' });
        await svc.sweep();
        f.threads.get(child.open.threadId!)!.state = 'error';
        f.setLeadBusy(true);
        await svc.sweep();
        expect(f.leadTurns).toHaveLength(0);
        f.setLeadBusy(false);
        await svc.sweep();
        expect(f.leadTurns).toHaveLength(1);
        expect(f.leadTurns[0].text).toContain('stopped with an error');
    });

    it('spawns coding agents here and on another computer', async () => {
        const { f, svc } = make();
        svc.startLead({ ref: 'alma:lead1' });
        const here = await svc.spawn({ lead: 'alma:lead1', agent: 'codex', title: 'Fix', brief: 'fix it' });
        expect(here).toMatchObject({ agent: 'codex', kind: 'herdr', computer: null, state: 'starting' });
        expect(f.herdrStarts[0]).toMatchObject({ agent: 'codex', cwd: '/code/app', title: 'Fix' });
        const there = await svc.spawn({ lead: 'alma:lead1', agent: 'codex', computer: 'mac1', cwd: '/x', title: 'GPU', brief: 'train' });
        expect(there).toMatchObject({ ref: 'herdr:0123456789abcdef/w9:p1', computer: { id: '0123456789abcdef', label: 'mac1' } });
        await expect(svc.spawn({ lead: 'alma:lead1', agent: 'alma', computer: 'mac1', title: 'x', brief: 'y' })).rejects.toBeInstanceOf(LeadError);

        // The herdr chat works, then is done: one report with its last reply.
        f.panes[0].agent_status = 'working';
        await svc.sweep();
        f.panes[0].agent_status = 'done';
        now += 100_000;
        await svc.sweep();
        // The remote one still works: the report waits out the coalescing window.
        expect(f.leadTurns).toHaveLength(0);
        now += 10_000;
        await svc.sweep();
        expect(f.leadTurns).toHaveLength(1);
        expect(f.leadTurns[0].text).toContain(`reply of ${f.panes[0].pane_id}`);
        expect(f.leadTurns[0].text).toContain('1 other thread is still working');
    });

    it('keeps a new chat that stopped at a screen for the user', async () => {
        const { svc } = make();
        svc.startLead({ ref: 'alma:lead1' });
        const c = await svc.spawn({ lead: 'alma:lead1', agent: 'codex', title: 'Blocked', brief: 'b' });
        expect(c).toMatchObject({ ref: 'herdr:w1:p99', n: 1 });
        await svc.sweep();
        expect((svc.links({ ref: 'alma:lead1' }) as { children: { state: string }[] }).children[0].state).toBe('needs_you');
    });

    it('sends a herdr thread a follow-up and refuses one mid-turn', async () => {
        const { f, svc } = make();
        svc.startLead({ ref: 'alma:lead1' });
        await svc.spawn({ lead: 'alma:lead1', agent: 'claude', title: 'Fix', brief: 'fix' });
        f.panes[0].agent_status = 'working';
        await expect(svc.send({ lead: 'alma:lead1', child: '#1', text: 'also' })).rejects.toMatchObject({ status: 409 });
        f.panes[0].agent_status = 'done';
        await svc.send({ lead: 'alma:lead1', child: '#1', text: 'also' });
        expect(f.herdrStarts.at(-1)).toEqual({ text: 'also', pane: f.panes[0].pane_id });
    });

    it('hands off a conversation and links both ends', async () => {
        const { f, svc } = make();
        f.threads.get('lead1')!.messages.push({ role: 'user', text: 'Plan the release' }, { role: 'assistant', text: 'Here is the plan' });
        const r = await svc.handoff({ from: 'alma:lead1', to: { agent: 'claude' }, note: 'Implement step 1' });
        expect(r.target).toMatchObject({ agent: 'claude', kind: 'herdr', title: 'Release 2.0' });
        expect(r.child).toBeNull();
        const brief = String(f.herdrStarts[0].text);
        expect(brief).toContain('SUMMARY');
        expect(brief).toContain('Implement step 1');
        expect(brief).toContain('alma lead read alma:lead1');
        expect(f.notices[0]).toMatchObject({ threadId: 'lead1' });

        const src = svc.links({ ref: 'alma:lead1' }) as { handoffTo: { ref: string }[]; etag: string };
        expect(src.handoffTo.map(h => h.ref)).toEqual([r.target.ref]);
        const dst = svc.links({ ref: r.target.ref }) as { handoffFrom: { ref: string; title: string } };
        expect(dst.handoffFrom).toMatchObject({ ref: 'alma:lead1', title: 'Release 2.0' });
        expect(svc.links({ ref: 'alma:lead1', etag: src.etag })).toEqual({ unchanged: true });
    });

    it('moves a thread handed off within its lead', async () => {
        const { f, svc } = make();
        svc.startLead({ ref: 'alma:lead1' });
        const child = await svc.spawn({ lead: 'alma:lead1', title: 'Draft', brief: 'draft it' });
        f.threads.get(child.open.threadId!)!.messages.push({ role: 'assistant', text: 'Drafted' });
        const r = await svc.handoff({ from: child.ref, to: { agent: 'codex' } });
        expect(r.child).toMatchObject({ n: 2, origin: 'handoff', agent: 'codex' });
        const links = svc.links({ ref: 'alma:lead1' }) as { children: { n: number; archived: boolean }[] };
        expect(links.children.map(c => [c.n, c.archived])).toEqual([
            [1, true],
            [2, false],
        ]);
        expect(svc.links({ ref: r.target.ref })).toMatchObject({ ledBy: { ref: 'alma:lead1' } });
    });

    it('attaches an existing chat, archives it, and keeps it all across restarts', async () => {
        const { f, svc } = make();
        f.threads.set('old', { title: 'Old chat', projectId: null, cwd: null, state: 'done', reply: 'old answer', messages: [] });
        const c = await svc.attach({ lead: 'alma:lead1', child: 'alma:old' });
        expect(c).toMatchObject({ n: 1, origin: 'attach', title: 'Old chat', state: 'done' });
        // Already stopped when attached: not news.
        svc.startLead({ ref: 'alma:lead1' });
        await svc.sweep();
        expect(f.leadTurns).toHaveLength(0);
        svc.archive({ lead: 'alma:lead1', child: '#1' });
        const again = new LeadService({ file: path.join(dir, 'leads.json'), host: f.host, now: () => now });
        expect(again.isLeadThread('lead1')).toBe(true);
        expect(again.all().leads[0]).toMatchObject({ ref: 'alma:lead1', counts: { total: 0 } });
        expect((again.links({ ref: 'alma:lead1' }) as { children: { archived: boolean }[] }).children[0].archived).toBe(true);
    });

    it('reads a thread and offers handoff targets', async () => {
        const { f, svc } = make();
        f.threads.get('lead1')!.messages.push({ role: 'user', text: 'hi' }, { role: 'assistant', text: 'hello' });
        const r = await svc.read({ child: 'alma:lead1' });
        expect(r.text).toBe('User: hi\n\nAssistant: hello');
        const t = (await svc.targets({ ref: 'alma:lead1' })) as { agents: { id: string; installed: boolean }[]; cwd: string; defaultAgent: string };
        expect(t.agents.find(a => a.id === 'codex')!.installed).toBe(true);
        expect(t.agents.find(a => a.id === 'pi')!.installed).toBe(false);
        expect(t.cwd).toBe('/code/app');
        expect(t.defaultAgent).toBe('claude');
    });
});
