import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { AGENT_ASKS_FIRST, HerdrLaunches, launchRequest, type LaunchCallError, type LaunchDeps } from './launch';

type Reply = (method: string, params: Record<string, unknown>, n: number) => Promise<{ result?: unknown; error?: LaunchCallError }> | { result?: unknown; error?: LaunchCallError };

function fake(reply: Reply, extra: Partial<LaunchDeps> = {}) {
    const calls: string[] = [];
    const notes: string[] = [];
    const count: Record<string, number> = {};
    let clock = 0;
    const deps: LaunchDeps = {
        call: async (method, params) => {
            calls.push(`${method} ${JSON.stringify(params)}`);
            count[method] = (count[method] ?? 0) + 1;
            return reply(method, params, count[method]);
        },
        notify: msg => notes.push(JSON.stringify(msg)),
        sleep: async ms => {
            clock += ms;
        },
        randHex: () => 'abcd1234',
        now: () => clock,
        ...extra,
    };
    return { launches: new HerdrLaunches(deps), calls, notes, count };
}

const tab = (pane: string) => ({ result: { tab: { tab_id: 't9', panes: [{ pane_id: pane }] } } });
const req = (body: unknown) => {
    const r = launchRequest(body);
    if (typeof r === 'string') throw new Error(r);
    return r;
};

const agyScreen = (name: string) => readFileSync(join(__dirname, '../../desktop-native/internal/herdr/testdata/agy-screens', name), 'utf8');

describe('herdr launch', () => {
    // Discord (Cerk): agy dropped a message typed while its pane still showed
    // the shell; the message now waits for agy's input box.
    it("holds agy's first message until its input box is up", async () => {
        const shell = agyScreen('startup-shell.txt');
        const box = agyScreen('startup-box.txt');
        const f = fake((method, _p, n) => {
            if (method === 'tab.create') return tab('p3');
            if (method === 'pane.read') return { result: { read: { text: n < 4 ? shell : box } } };
            return { result: {} };
        });
        expect(await f.launches.ask(req({ id: 'L9', workspace_id: 'w1', agent: 'agy', prompt: 'hi' }))).toEqual({ state: 'done', pane_id: 'p3' });
        const reads = f.calls.filter(c => c.startsWith('pane.read'));
        expect(reads.length).toBe(4);
        expect(f.calls.at(-1)).toBe('agent.prompt {"target":"agy-abcd1234","text":"hi"}');
        expect(f.calls.indexOf(f.calls.at(-1)!)).toBeGreaterThan(f.calls.lastIndexOf(reads[3]));
    });

    it('sends agy its message anyway when no box shows, and holds no other agent', async () => {
        const shell = agyScreen('startup-shell.txt');
        const f = fake(method => {
            if (method === 'tab.create') return tab('p4');
            if (method === 'pane.read') return { result: { read: { text: shell } } };
            return { result: {} };
        });
        expect(await f.launches.ask(req({ id: 'L10', workspace_id: 'w1', agent: 'agy', prompt: 'hi' }))).toEqual({ state: 'done', pane_id: 'p4' });
        expect(f.count['pane.read']).toBe(100); // 15 s at 150 ms
        expect(f.calls.at(-1)).toBe('agent.prompt {"target":"agy-abcd1234","text":"hi"}');

        const g = fake(method => (method === 'tab.create' ? tab('p5') : { result: {} }));
        await g.launches.ask(req({ id: 'L11', workspace_id: 'w1', agent: 'claude', prompt: 'hi' }));
        expect(g.count['pane.read']).toBeUndefined();
    });

    // Discord (HuanCheng Bai): agy in a folder new to it asks whether to
    // trust it; the message stays with the phone instead of going into
    // herdr-core's "t30 is blocked (permission)" or the question.
    it("holds agy's first message while it asks to trust the folder", async () => {
        const trust = agyScreen('trust-folder.txt');
        const f = fake(method => {
            if (method === 'tab.create') return tab('p7');
            if (method === 'pane.read') return { result: { read: { text: trust } } };
            return { result: {} };
        });
        expect(await f.launches.ask(req({ id: 'L7', workspace_id: 'w1', agent: 'agy', prompt: 'hi' }))).toEqual({
            state: 'done',
            pane_id: 'p7',
            prompt_error: AGENT_ASKS_FIRST,
            typed: false,
        });
        expect(f.count['pane.read']).toBe(2);
        expect(f.calls.some(c => c.startsWith('agent.prompt') || c.startsWith('pane.send_text'))).toBe(false);
    });

    it('runs the steps here, waiting out the shell and the warm-up', async () => {
        const f = fake((method, _p, n) => {
            if (method === 'tab.create') return tab('p9');
            if (method === 'agent.start' && n < 3) return { error: { code: 'unavailable', message: 'pane p9 is not an available shell' } };
            if (method === 'agent.prompt' && n < 2) return { error: { code: 'agent_not_ready', message: 'claude is still starting' } };
            return { result: {} };
        });
        const body = { id: 'L1', workspace_id: 'w1', cwd: '~/app', agent: 'claude', agent_name: 'Claude', args: ['--model', 'opus'], prompt: 'fix it' };
        expect(await f.launches.ask(req(body))).toEqual({ state: 'done', pane_id: 'p9' });
        expect(f.calls).toEqual([
            'tab.create {"workspace_id":"w1","focus":false,"cwd":"~/app"}',
            ...Array(3).fill('agent.start {"name":"claude-abcd1234","kind":"claude","pane_id":"p9","args":["--model","opus"]}'),
            ...Array(2).fill('agent.prompt {"target":"claude-abcd1234","text":"fix it"}'),
        ]);
        expect(f.notes).toEqual([
            '{"type":"worktree_progress","id":"L1","step":"open","detail":""}',
            '{"type":"worktree_progress","id":"L1","step":"agent","detail":"Claude"}',
            '{"type":"worktree_progress","id":"L1","step":"send","detail":""}',
        ]);
        // The phone came back: the answer, not a second tab.
        expect(await f.launches.ask(req(body))).toEqual({ state: 'done', pane_id: 'p9' });
        expect(f.count['tab.create']).toBe(1);
    });

    it('outlives the phone that asked', async () => {
        let release!: () => void;
        const gate = new Promise<void>(r => (release = r));
        const f = fake(
            async method => {
                if (method === 'tab.create') {
                    await gate;
                    return tab('p7');
                }
                return { result: {} };
            },
            { waitMs: 10 },
        );
        const body = { id: 'L2', workspace_id: 'w1', worktree: true, agent: 'codex', prompt: 'go' };
        expect(await f.launches.ask(req(body))).toEqual({ state: 'running' });
        expect(await f.launches.ask(req(body))).toEqual({ state: 'running' });
        release();
        await new Promise(r => setTimeout(r, 20));
        expect(await f.launches.ask(req(body))).toEqual({ state: 'done', pane_id: 'p7' });
        expect(f.count['tab.create']).toBe(1);
        expect(f.calls[0]).toBe('tab.create {"workspace_id":"w1","focus":false,"worktree":{"progress":"L2"}}');
        expect(f.notes.some(n => n.includes('"step":"open"'))).toBe(false);
    });

    it('answers a failed tab and a bad request', async () => {
        const f = fake(() => ({ error: { code: 'worktree_failed', message: 'not a git repository' } }));
        expect(await f.launches.ask(req({ id: 'L3', workspace_id: 'w1', worktree: true, prompt: 'x' }))).toEqual({
            state: 'failed',
            error: { code: 'worktree_failed', message: 'not a git repository' },
        });
        expect(launchRequest({ workspace_id: 'w1' })).toBe('expected {id, workspace_id, prompt}');
        expect(launchRequest({ id: 'x', workspace_id: 'w1', agent: 'gemini' })).toMatch(/^agent is claude/);
    });

    it('pastes for an agent that never says ready, and keeps a failed start with the phone', async () => {
        const f = fake(
            method => {
                if (method === 'tab.create') return tab('p5');
                if (method === 'agent.prompt') return { error: { code: 'agent_not_ready', message: 'still starting' } };
                if (method === 'pane.send_keys') return { error: { code: 'herdr_unavailable', message: 'herdr went away' } };
                return { result: {} };
            },
            { settleMs: 0 },
        );
        expect(await f.launches.ask(req({ id: 'L5', workspace_id: 'w1', agent: 'pi', prompt: 'hi' }))).toEqual({
            state: 'done',
            pane_id: 'p5',
            prompt_error: 'herdr went away',
            typed: true,
        });
        expect(f.calls).toContain('pane.send_text {"pane_id":"p5","text":"\\u001b[200~hi\\u001b[201~"}');

        const g = fake(method => {
            if (method === 'tab.create') return tab('p6');
            if (method === 'agent.start') return { error: { code: 'unknown', message: 'unknown variant `agent.start`' } };
            return { result: {} };
        });
        expect(await g.launches.ask(req({ id: 'L6', workspace_id: 'w1', agent: 'claude', prompt: 'hi' }))).toEqual({
            state: 'done',
            pane_id: 'p6',
            prompt_error: 'unknown variant `agent.start`',
            typed: false,
        });
        expect(g.calls.some(c => c.startsWith('agent.prompt'))).toBe(false);
        expect(g.calls).toContain('pane.send_text {"pane_id":"p6","text":"claude"}');
    });
});
