import { describe, expect, it } from 'vitest';
import { HerdrRpcError } from './client';
import { coreFirst, findWorkspace, homeWorkspace, listWorkspaces, sendTask, taskLine, trustYes, skipPermissionsOn, withSkipPermissions, type TaskDeps } from './task';

function snapshot() {
    return {
        workspaces: [
            { workspace_id: 'w1', label: 'Eragon_s', worktree: { repo_root: '/Users/me/code/Eragon_s', checkout_path: '/Users/me/code/Eragon_s' } },
            { workspace_id: 'w2', label: 'alma' },
        ],
        tabs: [
            { tab_id: 'w1:t1', workspace_id: 'w1', number: 1, label: 'leader' },
            { tab_id: 'w2:t1', workspace_id: 'w2', number: 1, label: '' },
            { tab_id: 'w2:t2', workspace_id: 'w2', number: 2, label: 'login' },
        ],
        panes: [
            {
                pane_id: 'w1:p1',
                workspace_id: 'w1',
                tab_id: 'w1:t1',
                cwd: '/Users/me/code/Eragon_s',
                agent: 'claude',
                agent_status: 'working',
                terminal_title_stripped: 'Slack',
            },
            {
                pane_id: 'w2:p1',
                workspace_id: 'w2',
                tab_id: 'w2:t1',
                cwd: '/Users/me/code/alma/',
                agent: 'claude',
                agent_status: 'done',
                terminal_title_stripped: 'old',
                turn_title: 'Fix login',
            },
            { pane_id: 'w2:p2', workspace_id: 'w2', tab_id: 'w2:t2', cwd: '/Users/me/code/alma', agent: null, agent_status: null },
        ],
    } as Record<string, unknown[]>;
}

function fakeDeps(
    options: {
        notReadyTimes?: number;
        /** agent.prompt answers Herdr Core's "is still starting: its output has not settled" this many times. */
        startingTimes?: number;
        startShellBusy?: number;
        promptError?: Error;
        screen?: string;
        /** What agent.prompt answers (Herdr Core's terminal.send: { status, turn, started }). */
        promptResult?: unknown;
        /** The Enter (counting from 1) after which the pane starts working; 0: never. */
        startsOnEnter?: number;
        /** pane.process_info has the shell in front: the agent quit. */
        shellInFront?: boolean;
    } = {}
) {
    const snap = snapshot();
    const calls: { method: string; params: Record<string, unknown> }[] = [];
    let notReady = options.notReadyTimes ?? 0;
    let starting = options.startingTimes ?? 0;
    let shellBusy = options.startShellBusy ?? 0;
    let enters = 0;
    const deps: TaskDeps = {
        snapshot: () => snap,
        sleep: async () => {},
        call: async (method, params) => {
            calls.push({ method, params });
            if (method === 'tab.create') {
                snap.panes.push({ pane_id: 'w2:p9', workspace_id: params.workspace_id, tab_id: 'w2:t9' });
                return { tab: { tab_id: 'w2:t9' }, root_pane: { pane_id: 'w2:p9' } };
            }
            if (method === 'workspace.create') {
                snap.panes.push({ pane_id: 'w7:p1', workspace_id: 'w7', tab_id: 'w7:t1' });
                return { workspace: { workspace_id: 'w7' }, root_pane: { pane_id: 'w7:p1' } };
            }
            if (method === 'pane.read') return { read: { text: options.screen ?? '' } };
            if (method === 'pane.process_info' && options.shellInFront !== undefined)
                return { process_info: { shell_pid: 100, foreground_process_group_id: options.shellInFront ? 100 : 200 } };
            if (method === 'pane.send_keys' && options.startsOnEnter !== undefined) {
                enters++;
                if (enters === options.startsOnEnter) {
                    const p = snap.panes.find(x => (x as { pane_id: string }).pane_id === params.pane_id) as { agent_status?: string } | undefined;
                    if (p) p.agent_status = 'working';
                }
            }
            if (method === 'agent.start' && shellBusy > 0) {
                shellBusy--;
                throw new HerdrRpcError('invalid', 'pane is not an available shell');
            }
            if (method === 'agent.prompt') {
                if (options.promptError) throw options.promptError;
                if (starting > 0) {
                    starting--;
                    throw new HerdrRpcError('unavailable', `${params.target} is still starting: its output has not settled`);
                }
                if (notReady > 0) {
                    notReady--;
                    throw new HerdrRpcError('agent_not_ready', 'not ready');
                }
                return options.promptResult ?? {};
            }
            return {};
        },
    };
    return { deps, calls };
}

describe('listWorkspaces', () => {
    it('names each workspace with its folder and its chats', () => {
        const all = listWorkspaces(snapshot());
        expect(all.map(w => [w.workspace_id, w.label, w.folder])).toEqual([
            ['w1', 'Eragon_s', '/Users/me/code/Eragon_s'],
            ['w2', 'alma', '/Users/me/code/alma'],
        ]);
        expect(all[1].chats[0]).toMatchObject({
            pane_id: 'w2:p1',
            tab: 'Tab 1',
            agent: 'claude',
            status: 'done',
            title: 'Fix login',
            cwd: '/Users/me/code/alma',
        });
    });

    it('finds a workspace by id, label, folder or a folder inside it', () => {
        const all = listWorkspaces(snapshot());
        expect(findWorkspace(all, 'w2')?.label).toBe('alma');
        expect(findWorkspace(all, 'ALMA')?.workspace_id).toBe('w2');
        expect(findWorkspace(all, '/Users/me/code/alma/')?.workspace_id).toBe('w2');
        expect(findWorkspace(all, '/Users/me/code/alma/src/lib')?.workspace_id).toBe('w2');
        expect(findWorkspace(all, 'erag')?.workspace_id).toBe('w1');
        expect(findWorkspace(all, 'nope')).toBeUndefined();
    });
});

describe('sendTask', () => {
    it('continues a free chat in place', async () => {
        const { deps, calls } = fakeDeps();
        const r = await sendTask(deps, { text: 'add a test', pane: 'w2:p1' });
        expect(r).toMatchObject({ pane_id: 'w2:p1', workspace_id: 'w2', workspace: 'alma', agent: 'claude', reused: true });
        expect(calls).toEqual([{ method: 'agent.prompt', params: { target: 'w2:p1', text: 'add a test' } }]);
        expect(taskLine(r)).toBe('Herdr chat continued: w2:p1 [claude] in "alma"');
    });

    it('will not barge into a chat mid-turn, or one with no agent', async () => {
        const { deps, calls } = fakeDeps();
        // Busy: says how to still show the user its card, not only "pick a free chat".
        await expect(sendTask(deps, { text: 'x', pane: 'w1:p1' })).rejects.toMatchObject({
            code: 'busy',
            message: expect.stringContaining('`alma herdr card --pane w1:p1`'),
        });
        await expect(sendTask(deps, { text: 'x', pane: 'w2:p2' })).rejects.toMatchObject({ code: 'no_agent' });
        await expect(sendTask(deps, { text: 'x', pane: 'w9:p1' })).rejects.toMatchObject({ code: 'not_found' });
        expect(calls).toEqual([]);
    });

    it('opens a new chat in the workspace, starts the agent and prompts it once it is ready', async () => {
        const { deps, calls } = fakeDeps({ notReadyTimes: 3, startShellBusy: 2 });
        const r = await sendTask(deps, { text: 'fix the login timeout', workspace: 'alma', title: 'Login timeout' });
        expect(r).toMatchObject({
            pane_id: 'w2:p9',
            tab_id: 'w2:t9',
            workspace_id: 'w2',
            workspace: 'alma',
            agent: 'claude',
            reused: false,
            cwd: '/Users/me/code/alma',
        });
        expect(calls[0]).toEqual({ method: 'tab.create', params: { workspace_id: 'w2', focus: false, cwd: '/Users/me/code/alma' } });
        const starts = calls.filter(c => c.method === 'agent.start');
        expect(starts).toHaveLength(3);
        const name = starts[0].params.name as string;
        expect(starts[0].params).toMatchObject({ kind: 'claude', pane_id: 'w2:p9' });
        const prompts = calls.filter(c => c.method === 'agent.prompt');
        expect(prompts).toHaveLength(4);
        expect(prompts.at(-1)!.params).toEqual({ target: name, text: 'fix the login timeout' });
        expect(calls.at(-1)).toEqual({ method: 'tab.rename', params: { tab_id: 'w2:t9', label: 'Login timeout' } });
        expect(taskLine(r)).toBe('Herdr chat started: w2:p9 [claude] in "alma"');
    });

    it('opens a workspace for a folder that has none', async () => {
        const { deps, calls } = fakeDeps();
        const r = await sendTask(deps, { text: 'add rss', cwd: '/Users/me/code/blog/', agent: 'codex' });
        expect(calls[0]).toEqual({ method: 'workspace.create', params: { label: 'blog', cwd: '/Users/me/code/blog', focus: false } });
        expect(r).toMatchObject({ pane_id: 'w7:p1', workspace_id: 'w7', workspace: 'blog', agent: 'codex', reused: false });
    });

    it('says a folder is not here instead of letting herdr fail to start its shell in it', async () => {
        const { deps, calls } = fakeDeps();
        deps.isDir = p => p === '/Users/me/code/alma';
        await expect(sendTask(deps, { text: 'go', cwd: '/Users/someone-else/code/app/', agent: 'claude' })).rejects.toMatchObject({
            code: 'not_found',
            message: 'there is no folder /Users/someone-else/code/app here',
        });
        expect(calls).toEqual([]);
        await sendTask(deps, { text: 'go', cwd: '/Users/me/code/alma', agent: 'claude' });
        expect(calls[0].method).toBe('tab.create');
    });

    it('opens a WSL folder on Windows by its Windows name, and hands a chat there over (Discord: -。-)', async () => {
        const unc = '\\\\wsl.localhost\\Ubuntu\\home\\u\\app';
        const { deps, calls } = fakeDeps();
        deps.isDir = p => p === unc;
        deps.hostDir = p => (p.replace(/\/+$/, '') === '/home/u/app' ? unc : null);
        const r = await sendTask(deps, { text: 'go on', cwd: '/home/u/app/', agent: 'pi' });
        expect(calls[0]).toEqual({ method: 'workspace.create', params: { label: 'app', cwd: unc, focus: false } });
        expect(r).toMatchObject({ workspace: 'app', agent: 'pi', reused: false });
        await expect(sendTask(deps, { text: 'go', cwd: '/home/u/gone', agent: 'pi' })).rejects.toMatchObject({ code: 'not_found' });
    });

    it('asks a Codex whose output has not settled again instead of failing (Discord: lzyleo.)', async () => {
        const { deps, calls } = fakeDeps({ startingTimes: 4 });
        await sendTask(deps, { text: 'add rss', workspace: 'alma', agent: 'codex' });
        const prompts = calls.filter(c => c.method === 'agent.prompt');
        expect(prompts).toHaveLength(5);
        expect(calls.some(c => c.method === 'pane.send_text')).toBe(false);
    });

    it('starts Codex with --no-daemon when it has the flag, once', async () => {
        const has = fakeDeps();
        has.deps.codexNoDaemon = async () => true;
        await sendTask(has.deps, { text: 'x', workspace: 'alma', agent: 'codex' });
        await sendTask(has.deps, { text: 'x', workspace: 'alma', agent: 'codex', args: ['--no-daemon', 'resume', 's1'] });
        const starts = has.calls.filter(c => c.method === 'agent.start').map(c => c.params.args);
        expect(starts).toEqual([['--no-daemon'], ['--no-daemon', 'resume', 's1']]);

        const old = fakeDeps();
        old.deps.codexNoDaemon = async () => false;
        await sendTask(old.deps, { text: 'x', workspace: 'alma', agent: 'codex' });
        await sendTask(old.deps, { text: 'x', workspace: 'alma', agent: 'claude' });
        expect(old.calls.filter(c => c.method === 'agent.start').map(c => c.params.args)).toEqual([undefined, undefined]);
    });

    it('opens a workspace with its agent waiting when there is no task', async () => {
        const { deps, calls } = fakeDeps();
        const r = await sendTask(deps, { text: '', cwd: '/Users/me/code/LightHub', title: 'LightHub' });
        expect(calls.map(c => c.method)).toEqual(['workspace.create', 'agent.start', 'tab.rename']);
        expect(r).toMatchObject({ pane_id: 'w7:p1', workspace: 'LightHub', agent: 'claude', reused: false });
    });

    it('a folder inside a workspace opens the chat there, in that folder', async () => {
        const { deps, calls } = fakeDeps();
        const r = await sendTask(deps, { text: 'x', cwd: '/Users/me/code/alma/ios-native' });
        expect(calls[0]).toEqual({ method: 'tab.create', params: { workspace_id: 'w2', focus: false, cwd: '/Users/me/code/alma/ios-native' } });
        expect(r.workspace).toBe('alma');
    });

    it('pastes the task into an agent herdr does not know by name', async () => {
        const { deps, calls } = fakeDeps({ promptError: new HerdrRpcError('invalid', 'w2:p1 is not an active named agent') });
        await sendTask(deps, { text: 'go', pane: 'w2:p1' });
        expect(calls.map(c => c.method)).toEqual(['agent.prompt', 'pane.send_text', 'pane.send_keys']);
        expect(calls[1].params.text).toBe('\u001b[200~go\u001b[201~');
    });

    it('pastes the task when herdr is older than agent.prompt (before 0.7.5)', async () => {
        const { deps, calls } = fakeDeps({
            promptError: new HerdrRpcError('invalid_request', 'invalid request: unknown variant `agent.prompt`, expected one of `ping`, `agent.send`'),
        });
        await sendTask(deps, { text: 'go', pane: 'w2:p1' });
        expect(calls.map(c => c.method)).toEqual(['agent.prompt', 'pane.send_text', 'pane.send_keys']);
        expect(calls[1].params.text).toBe('\u001b[200~go\u001b[201~');
    });

    it('presses Enter again when the pasted task did not start the agent (Discord: lwaay)', async () => {
        const { deps, calls } = fakeDeps({ promptResult: { status: 'done', turn: 3, started: false }, startsOnEnter: 2 });
        await sendTask(deps, { text: 'go', pane: 'w2:p1' });
        expect(calls.map(c => c.method)).toEqual(['agent.prompt', 'pane.send_keys', 'pane.send_keys']);
        expect(calls[1].params).toEqual({ pane_id: 'w2:p1', keys: ['enter'] });
    });

    it('fails a task the agent never starts on, so a board card errors instead of holding its slot', async () => {
        const { deps, calls } = fakeDeps({ promptResult: { status: 'idle', turn: 0, started: false }, startsOnEnter: 0 });
        await expect(sendTask(deps, { text: 'add rss', workspace: 'alma', agent: 'codex' })).rejects.toMatchObject({
            code: 'not_started',
            message: expect.stringContaining('w2:p9'),
        });
        expect(calls.filter(c => c.method === 'pane.send_keys')).toHaveLength(3);
        expect(calls.filter(c => c.method === 'agent.prompt')).toHaveLength(1);
        expect(calls.map(c => c.method)).not.toContain('pane.send_text');
    });

    it('presses nothing more when the agent started, did not say, or is asking something', async () => {
        for (const promptResult of [{ started: true }, { started: null }, {}]) {
            const { deps, calls } = fakeDeps({ promptResult });
            await sendTask(deps, { text: 'go', pane: 'w2:p1' });
            expect(calls.map(c => c.method)).toEqual(['agent.prompt']);
        }
        // It asked a question right after the paste: an Enter would answer it.
        const { deps, calls } = fakeDeps({ promptResult: { started: false } });
        const call = deps.call;
        deps.call = async (method, params, timeoutMs) => {
            const r = await call(method, params, timeoutMs);
            if (method === 'agent.prompt')
                (deps.snapshot() as { panes: { pane_id: string; agent_status?: string }[] }).panes.find(p => p.pane_id === 'w2:p1')!.agent_status = 'blocked';
            return r;
        };
        await sendTask(deps, { text: 'go', pane: 'w2:p1' });
        expect(calls.map(c => c.method)).toEqual(['agent.prompt']);
    });

    it('fails a new chat whose agent quit at once, and types nothing into its shell (X: @shenggxhz)', async () => {
        const screen = ['me@mac alma % claude', 'Error: Cannot find module @anthropic-ai/claude-code/cli.js', 'me@mac alma % '].join('\n');
        const { deps, calls } = fakeDeps({ notReadyTimes: 1_000, shellInFront: true, screen });
        await expect(sendTask(deps, { text: 'add rss', workspace: 'alma' })).rejects.toMatchObject({
            code: 'start_failed',
            message: expect.stringMatching(/w2:p9[\s\S]*Cannot find module/),
        });
        const methods = calls.map(c => c.method);
        expect(methods).not.toContain('pane.send_text');
        // Found out within seconds, not after the minute an agent gets to settle.
        expect(methods.filter(m => m === 'agent.prompt').length).toBeLessThan(10);
        // The shell it left goes: not one more empty "Tab N" in the list (Discord: xiaoyumuxi).
        expect(calls.filter(c => c.method === 'tab.close').map(c => c.params)).toEqual([{ tab_id: 'w2:t9' }]);
    });

    it('keeps the tab of a failed start whose agent is still there, or that holds another pane', async () => {
        const kept = fakeDeps({ promptError: new HerdrRpcError('invalid', 'w2:p9 is not an active named agent'), shellInFront: true });
        const call = kept.deps.call;
        kept.deps.call = async (method, params, timeoutMs) => {
            const r = await call(method, params, timeoutMs);
            if (method === 'tab.create') (kept.deps.snapshot() as { panes: { pane_id: string; agent?: string }[] }).panes.find(p => p.pane_id === 'w2:p9')!.agent = 'claude';
            return r;
        };
        await expect(sendTask(kept.deps, { text: 'add rss', workspace: 'alma' })).rejects.toMatchObject({ code: 'start_failed' });
        expect(kept.calls.map(c => c.method)).not.toContain('tab.close');

        const split = fakeDeps({ promptError: new HerdrRpcError('invalid', 'w2:p9 is not an active named agent'), shellInFront: true });
        (split.deps.snapshot() as { panes: object[] }).panes.push({ pane_id: 'w2:p10', workspace_id: 'w2', tab_id: 'w2:t9' });
        await expect(sendTask(split.deps, { text: 'add rss', workspace: 'alma' })).rejects.toMatchObject({ code: 'start_failed' });
        expect(split.calls.map(c => c.method)).not.toContain('tab.close');
    });

    it('fails a new chat whose agent herdr dropped as gone, instead of pasting into the shell', async () => {
        const { deps, calls } = fakeDeps({ promptError: new HerdrRpcError('invalid', 'w2:p9 is not an active named agent'), shellInFront: true });
        await expect(sendTask(deps, { text: 'add rss', workspace: 'alma' })).rejects.toMatchObject({ code: 'start_failed' });
        expect(calls.map(c => c.method)).not.toContain('pane.send_text');
    });

    it('still pastes into a new chat whose agent is running but unnamed', async () => {
        const { deps, calls } = fakeDeps({ promptError: new HerdrRpcError('invalid', 'w2:p9 is not an active named agent'), shellInFront: false });
        await sendTask(deps, { text: 'add rss', workspace: 'alma' });
        expect(calls.map(c => c.method)).toContain('pane.send_text');
    });

    it('reports a new agent stuck on its trust screen as blocked, and types nothing into it', async () => {
        const screen = ['Is this a project you created or one you trust?', '❯ 1. Yes, I trust this folder', '  2. No, exit'].join('\n');
        const { deps, calls } = fakeDeps({ notReadyTimes: 1_000, screen });
        await expect(sendTask(deps, { text: 'add rss', cwd: '/Users/me/code/blog' })).rejects.toMatchObject({
            code: 'agent_blocked',
            message: expect.stringContaining('w7:p1'),
        });
        const methods = calls.map(c => c.method);
        expect(methods).not.toContain('agent.prompt');
        expect(methods).not.toContain('pane.send_text');
        expect(methods).not.toContain('pane.send_keys');
        // Its tab stays, for the person to answer the screen.
        expect(methods).not.toContain('tab.close');
    });

    it("names the Yes option of Claude Code 2.1's trust screen, which lists No first", async () => {
        const screen = [
            ' Quick safety check: Is this a project you created or one you trust? (Like your own code, a well-known open source',
            " project, or work from your team). If not, take a moment to review what's in this folder first.",
            '',
            ' ❯ No, exit',
            '   Yes, I trust this folder',
            '',
            ' Enter to confirm · Esc to cancel',
        ].join('\n');
        expect(trustYes(screen)).toBe(2);
        expect(trustYes('Do you trust this folder?\n❯ 1. Yes, I trust this folder\n  2. No, exit')).toBe(1);
        const { deps } = fakeDeps({ notReadyTimes: 1_000, screen });
        await expect(sendTask(deps, { text: 'add rss', cwd: '/Users/me/code/blog' })).rejects.toMatchObject({
            code: 'agent_blocked',
            message: expect.stringContaining('--option 2'),
        });
    });

    it('remembers a workspace it opened, and never one the user had', async () => {
        const opened: string[] = [];
        const a = fakeDeps();
        await sendTask({ ...a.deps, opened: id => opened.push(id) }, { text: 'add rss', cwd: '/Users/me/code/blog' });
        const b = fakeDeps();
        await sendTask({ ...b.deps, opened: id => opened.push(id) }, { text: 'x', cwd: '/Users/me/code/alma' });
        expect(opened).toEqual(['w7']);
    });

    it('a home-folder workspace does not take a folder under home', () => {
        const snap = snapshot();
        snap.workspaces.push({ workspace_id: 'w9', label: '~', worktree: null });
        snap.panes.push({ pane_id: 'w9:p1', workspace_id: 'w9', tab_id: 'w9:t1', cwd: process.env.HOME ?? '~' });
        const all = listWorkspaces(snap);
        expect(findWorkspace(all, '~/Developer/alma')).toBeUndefined();
        expect(findWorkspace(all, '~')?.workspace_id).toBe('w9');
    });

    it('says where the task should go when it was not told', async () => {
        const { deps } = fakeDeps();
        await expect(sendTask(deps, { text: '' })).rejects.toMatchObject({ code: 'bad_request' });
        await expect(sendTask(deps, { text: 'x' })).rejects.toMatchObject({ code: 'bad_request' });
        await expect(sendTask(deps, { text: 'x', workspace: 'nope' })).rejects.toMatchObject({ code: 'not_found' });
        await expect(sendTask(deps, { text: '  ', pane: 'w2:p1' })).rejects.toMatchObject({ code: 'bad_request' });
    });

    it('a project in both herdrs gets its new chat in Herdr Core, found by name or folder', async () => {
        const { deps, calls } = fakeDeps();
        const snap = deps.snapshot() as Record<string, unknown[]>;
        snap.workspaces.push({ workspace_id: 'hc:spA', label: 'alma' });
        snap.panes.push({ pane_id: 'hc:pA', workspace_id: 'hc:spA', tab_id: 'hc:tA', cwd: '/Users/me/code/alma' });
        await sendTask(deps, { text: '', workspace: 'alma' });
        await sendTask(deps, { text: '', cwd: '/Users/me/code/alma' });
        expect(calls.filter(c => c.method === 'tab.create').map(c => c.params.workspace_id)).toEqual(['hc:spA', 'hc:spA']);
    });

    it('uses workspace configured folder rather than a drifted child pane cwd (Discord: humorce)', async () => {
        const { deps, calls } = fakeDeps();
        const snap = deps.snapshot() as Record<string, unknown[]>;
        snap.workspaces.push({ workspace_id: 'hc:spProj', label: 'project', folder: '/Users/me/project' });
        snap.panes.push({
            pane_id: 'hc:pProj',
            workspace_id: 'hc:spProj',
            tab_id: 'hc:tProj',
            cwd: '/Users/me/project/output',
            agent: null,
        });
        expect(listWorkspaces(snap).find(w => w.workspace_id === 'hc:spProj')?.folder).toBe('/Users/me/project');
        await sendTask(deps, { text: '', workspace: 'project' });
        expect(calls.find(c => c.method === 'tab.create')?.params).toEqual({
            workspace_id: 'hc:spProj',
            focus: false,
            cwd: '/Users/me/project',
        });
    });
});

describe('coreFirst / homeWorkspace', () => {
    const snap = {
        workspaces: [
            { workspace_id: 'w2', label: 'alma' },
            { workspace_id: 'w5', label: 'blog' },
            { workspace_id: 'hc:spA', label: 'alma' },
        ],
        panes: [],
        tabs: [],
    };

    it('lists Herdr Core first, keeping each side in order', () => {
        expect(coreFirst(listWorkspaces(snap)).map(w => w.workspace_id)).toEqual(['hc:spA', 'w2', 'w5']);
    });

    it("sends a chat back to Herdr Core's workspace of the same name, not the old herdr's", () => {
        expect(homeWorkspace(snap, 'w2', undefined)?.workspace_id).toBe('hc:spA');
        expect(homeWorkspace(snap, 'hc:spA', undefined)?.workspace_id).toBe('hc:spA');
        // Only on the old herdr: it stays there.
        expect(homeWorkspace(snap, 'w5', undefined)?.workspace_id).toBe('w5');
    });
});

describe('withSkipPermissions (Discord: 毛丁)', () => {
    it('adds the bypass flag for supported coding agents', () => {
        expect(withSkipPermissions('claude', undefined)).toEqual(['--dangerously-skip-permissions']);
        expect(withSkipPermissions('claude', ['--model', 'opus'])).toEqual(['--dangerously-skip-permissions', '--model', 'opus']);
        expect(withSkipPermissions('codex', ['--no-daemon'])).toEqual(['--dangerously-bypass-approvals-and-sandbox', '--no-daemon']);
        expect(withSkipPermissions('agy', ['--model', 'm1'])).toEqual(['--dangerously-skip-permissions', '--model', 'm1']);
        expect(withSkipPermissions('omp', ['--model', 'x'])).toEqual(['--auto-approve', '--model', 'x']);
        expect(withSkipPermissions('pi', ['--model', 'x'])).toEqual(['--approve', '--model', 'x']);
        expect(withSkipPermissions('opencode', ['--standalone'])).toEqual(['--auto', '--standalone']);
        expect(withSkipPermissions('grok', ['-m', 'grok-4.7'])).toEqual(['--always-approve', '-m', 'grok-4.7']);
        expect(withSkipPermissions('devin', ['--model', 'opus'])).toEqual(['--permission-mode', 'dangerous', '--model', 'opus']);
        expect(withSkipPermissions('amp', ['-m', 'high'])).toEqual(['--dangerously-allow-all', '-m', 'high']);
        expect(withSkipPermissions('gemini', ['-m', 'g3'])).toEqual(['--yolo', '-m', 'g3']);
    });

    it('leaves args that already say how to ask, and unknown agents', () => {
        expect(withSkipPermissions('claude', ['--permission-mode', 'plan'])).toEqual(['--permission-mode', 'plan']);
        expect(withSkipPermissions('codex', ['--yolo'])).toEqual(['--yolo']);
        expect(withSkipPermissions('codex', ['--full-auto'])).toEqual(['--full-auto']);
        expect(withSkipPermissions('codex', ['--sandbox=read-only'])).toEqual(['--sandbox=read-only']);
        expect(withSkipPermissions('codex', ['-a', 'never'])).toEqual(['-a', 'never']);
        expect(withSkipPermissions('agy', ['--mode', 'plan'])).toEqual(['--mode', 'plan']);
        expect(withSkipPermissions('omp', ['--approval-mode', 'always-ask'])).toEqual(['--approval-mode', 'always-ask']);
        expect(withSkipPermissions('pi', ['--no-approve'])).toEqual(['--no-approve']);
        expect(withSkipPermissions('devin', ['--permission-mode', 'auto'])).toEqual(['--permission-mode', 'auto']);
        expect(withSkipPermissions('unknown', ['--model', 'x'])).toEqual(['--model', 'x']);
    });
});

describe('skipPermissionsOn', () => {
    it('is on only for general.herdrSkipPermissions === true', () => {
        expect(skipPermissionsOn({ general: { herdrSkipPermissions: true } })).toBe(true);
        expect(skipPermissionsOn({ general: { herdrSkipPermissions: 'yes' } })).toBe(false);
        expect(skipPermissionsOn({ general: {} })).toBe(false);
        expect(skipPermissionsOn(null)).toBe(false);
    });
});
