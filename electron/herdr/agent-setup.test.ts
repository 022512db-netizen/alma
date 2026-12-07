import { describe, expect, it, vi } from 'vitest';
import { HerdrAgentSetup, installableKinds } from './agent-setup';
import { InstallError, type Installer } from './installer';

function setup(opts: { installer?: Installer; installed?: string[][]; platform?: NodeJS.Platform } = {}) {
    const answers = [...(opts.installed ?? [])];
    const installed = vi.fn(async () => (answers.length > 1 ? answers.shift()! : (answers[0] ?? null)));
    const installer = vi.fn(opts.installer ?? (async () => ({ log: '' })));
    const onChange = vi.fn();
    const onInstalled = vi.fn();
    const s = new HerdrAgentSetup({ platform: opts.platform ?? 'darwin', arch: 'arm64', home: '/Users/u', env: {}, installer, installed, onChange, onInstalled });
    return { s, installer, installed, onChange, onInstalled };
}

describe('installing coding agents', () => {
    it('offers only agents with an installer of their own for the computer', () => {
        expect(installableKinds('darwin')).toEqual(['claude', 'codex', 'opencode', 'amp', 'agy']);
        expect(installableKinds('win32')).toEqual(['claude', 'codex']);
    });

    it("runs the vendor's installer, then finds the agent", async () => {
        const { s, installer, onInstalled } = setup({ installed: [[], ['claude']] });
        expect(await s.install('claude')).toBe(true);
        expect(installer.mock.calls[0][0]).toMatchObject({ name: 'Claude Code', script: 'https://claude.ai/install.sh', shell: 'bash', watch: ['/Users/u/.claude/downloads'] });
        expect(s.states()).toEqual([{ kind: 'claude', name: 'Claude Code', phase: 'installed' }]);
        expect(onInstalled).toHaveBeenCalledWith('claude');
    });

    it('uses the PowerShell installer on Windows', async () => {
        const { s, installer } = setup({ platform: 'win32', installed: [[], ['codex']] });
        expect(await s.install('codex')).toBe(true);
        expect(installer.mock.calls[0][0]).toMatchObject({ script: 'https://chatgpt.com/codex/install.ps1', shell: 'ps1' });
    });

    it("doesn't install one that is already there", async () => {
        const { s, installer } = setup({ installed: [['claude']] });
        expect(await s.install('claude')).toBe(true);
        expect(installer).not.toHaveBeenCalled();
        expect(s.states()[0].phase).toBe('installed');
    });

    it('shows the progress while it downloads', async () => {
        let release: () => void = () => {};
        const { s } = setup({
            installed: [[], ['codex']],
            installer: (_spec, onProgress) =>
                new Promise(resolve => {
                    onProgress({ step: 'download', progress: 0.25 });
                    release = () => resolve({ log: '' });
                }),
        });
        const p = s.install('codex');
        await vi.waitFor(() => expect(s.states()[0]).toMatchObject({ phase: 'installing', step: 'download', progress: 0.25 }));
        expect(s.busy()).toBe(true);
        expect(s.install('codex')).toBe(p); // one at a time
        release();
        expect(await p).toBe(true);
        expect(s.busy()).toBe(false);
    });

    it('keeps the failure, its kind and the output for the report', async () => {
        const { s } = setup({
            installed: [[]],
            installer: async () => {
                throw new InstallError('Failed to get a valid version from downloads.claude.ai', 'region', 'line 1\nline 2');
            },
        });
        expect(await s.install('claude')).toBe(false);
        expect(s.states()).toEqual([
            { kind: 'claude', name: 'Claude Code', phase: 'failed', error: 'Failed to get a valid version from downloads.claude.ai', code: 'region', log: 'line 1\nline 2' },
        ]);
        s.dismiss('claude');
        expect(s.states()).toEqual([]);
    });

    it("fails when a terminal still can't find the agent after its installer", async () => {
        const { s } = setup({ installed: [['codex'], ['codex']] });
        expect(await s.install('claude')).toBe(false);
        expect(s.states()[0]).toMatchObject({ phase: 'failed', code: 'failed' });
    });

    it('lists queued agents until their turn, and drops them when the setup fails', () => {
        const { s } = setup();
        s.queue(['claude', 'nope', 'codex']);
        expect(s.states().map(j => [j.kind, j.phase])).toEqual([
            ['claude', 'queued'],
            ['codex', 'queued'],
        ]);
        expect(s.busy()).toBe(true);
        s.unqueue();
        expect(s.states()).toEqual([]);
    });

    it("refuses an agent it can't install", async () => {
        const { s } = setup({ platform: 'win32' });
        await expect(s.install('amp')).rejects.toThrow(/can't install/);
    });
});
