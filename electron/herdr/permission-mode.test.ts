import { describe, expect, it } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { applyPermissionMode, parsePermissionMode, permissionModeFromArgs, permissionModeFromArgv, supportsPermissionMode } from './permission-mode';
import { HerdrSleep } from './sleep';
import { restartAgent, type RestartDeps } from './restart';
import { HerdrLaunches, launchRequest } from './launch';

describe('permission-mode', () => {
    it('detects ask vs bypass for claude and codex', () => {
        expect(supportsPermissionMode('claude')).toBe(true);
        expect(supportsPermissionMode('codex')).toBe(true);
        expect(supportsPermissionMode('pi')).toBe(false);
        expect(parsePermissionMode('BYPASS')).toBe('bypass');
        expect(parsePermissionMode('ask')).toBe('ask');
        expect(parsePermissionMode('other')).toBeUndefined();

        expect(permissionModeFromArgv('claude', ['/path/claude', '--model', 'opus'])).toBe('ask');
        expect(permissionModeFromArgv('claude', ['/path/claude', '--dangerously-skip-permissions'])).toBe('bypass');
        expect(permissionModeFromArgv('claude', ['claude', '--permission-mode', 'bypassPermissions'])).toBe('bypass');
        expect(permissionModeFromArgv('claude', ['claude', '--permission-mode=dontAsk'])).toBe('bypass');
        expect(permissionModeFromArgv('claude', ['claude', '--permission-mode', 'plan'])).toBe('ask');

        expect(permissionModeFromArgv('codex', ['codex', '-m', 'gpt-5'])).toBe('ask');
        expect(permissionModeFromArgv('codex', ['codex', '--dangerously-bypass-approvals-and-sandbox'])).toBe('bypass');
        expect(permissionModeFromArgv('codex', ['codex', '--yolo'])).toBe('bypass');
        expect(permissionModeFromArgv('codex', ['codex', '-a', 'never'])).toBe('bypass');
        expect(permissionModeFromArgs('pi', ['--model', 'opus'])).toBeUndefined();
    });

    it('rewrites flags cleanly when toggling ask <-> bypass', () => {
        expect(applyPermissionMode('claude', ['--model', 'opus'], 'bypass')).toEqual(['--dangerously-skip-permissions', '--model', 'opus']);
        expect(applyPermissionMode('claude', ['--dangerously-skip-permissions', '--model', 'opus', '--permission-mode', 'bypassPermissions'], 'ask')).toEqual([
            '--model',
            'opus',
        ]);
        expect(applyPermissionMode('codex', ['-m', 'gpt-5', '--full-auto', '-a', 'on-request', '-s', 'workspace-write'], 'bypass')).toEqual([
            '--dangerously-bypass-approvals-and-sandbox',
            '-m',
            'gpt-5',
        ]);
        expect(applyPermissionMode('codex', ['--dangerously-bypass-approvals-and-sandbox', '--yolo', '-a', 'never', '-m', 'gpt-5'], 'ask')).toEqual([
            '-m',
            'gpt-5',
        ]);
    });

    it('updates sleeping pane stored args in-place', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-perm-'));
        try {
            const sl = new HerdrSleep(path.join(dir, 'sleeping.json'));
            sl.add({
                pane_id: 'hc:t1',
                tab_id: 'hc:tab1',
                workspace_id: 'hc:ws1',
                agent: 'claude',
                agent_session: { agent: 'claude', kind: 'id', value: 's1' },
                args: ['--model', 'opus'],
                cwd: '/tmp',
                terminal_title: 'Test',
                slept_at: 1000,
                asleep: true,
            });
            expect(sl.permissionMode('hc:t1')).toBe('ask');
            expect(sl.setPermissionMode('hc:t1', 'bypass')).toBe(true);
            expect(sl.permissionMode('hc:t1')).toBe('bypass');
            expect(sl.get('hc:t1')?.args).toEqual(['--dangerously-skip-permissions', '--model', 'opus']);
            expect(sl.setPermissionMode('hc:t1', 'ask')).toBe(true);
            expect(sl.get('hc:t1')?.args).toEqual(['--model', 'opus']);
        } finally {
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });

    it('restarts live pane with updated permissionMode and handles fresh pane without session', async () => {
        const calls: { method: string; params: Record<string, unknown> }[] = [];
        const deps: RestartDeps = {
            async call(method, params) {
                calls.push({ method, params: params as Record<string, unknown> });
                if (method === 'pane.get') return { pane: { pane_id: 'hc:t2', agent: 'claude', foreground_cwd: '/tmp' } };
                if (method === 'pane.process_info') {
                    return {
                        process_info: {
                            shell_pid: 10,
                            foreground_process_group_id: 10,
                            foreground_processes: [{ pid: 10, argv: ['claude', '--model', 'opus'], cwd: '/tmp' }],
                        },
                    };
                }
                return { ok: true };
            },
            kill() {},
            async sleep() {},
        };
        await restartAgent(deps, 'hc:t2', undefined, { permissionMode: 'bypass' });
        const start = calls.find(c => c.method === 'agent.start');
        expect(start?.params).toMatchObject({ kind: 'claude', args: ['--dangerously-skip-permissions', '--model', 'opus'] });
    });

    it('applies explicit permission_mode override in launchRequest & HerdrLaunches', async () => {
        const req = launchRequest({ id: 'L1', workspace_id: 'w1', agent: 'claude', args: ['--model', 'opus'], permission_mode: 'ask', prompt: 'hi' });
        expect(typeof req).toBe('object');
        const started: Record<string, unknown>[] = [];
        const launches = new HerdrLaunches({
            async call(method, params) {
                if (method === 'tab.create') return { result: { pane_id: 'hc:t9' } };
                if (method === 'agent.start') started.push(params);
                return { result: { ok: true } };
            },
            notify() {},
            async sleep() {},
            randHex: () => 'abcd1234',
            now: () => 1000,
            // Even when global skipPermissions is ON, explicit permission_mode: 'ask' wins.
            skipPermissions: () => true,
        });
        await launches.ask(req as Exclude<typeof req, string>);
        expect(started[0]?.args).toEqual(['--model', 'opus']);
    });
});
