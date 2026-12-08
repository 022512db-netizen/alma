import { describe, expect, it, vi } from 'vitest';

const skills = [
    { id: 'img', name: 'image-gen', path: '/s/image-gen', enabled: true, content: 'IMAGE BODY', source: 'bundled' },
    { id: 'ai', name: 'always', path: '/s/always', enabled: true, content: 'ALWAYS BODY', source: 'agents' },
    { id: 'rex', name: 'rex', path: '/Users/me/.agents/skills/rex', enabled: true, content: 'Run `rex __internal skill`', source: 'agents' },
    { id: 'deploy', name: 'deploy', path: '/srv/app/.agents/skills/deploy', enabled: true, content: 'DEPLOY BODY', source: 'project' },
];
vi.mock('../skills/skillsManager', () => ({
    skillsManager: {
        getSkillByName: (n: string) => skills.find(s => s.name === n),
        getSkillById: (id: string) => skills.find(s => s.id === id),
        getEnabledSkills: () => skills,
    },
}));
vi.mock('../projectCard', () => ({ checkSkillAgainstBoundary: () => null }));
vi.mock('../remote/remoteHostService', () => ({
    getRemoteHost: (id: string) => {
        if (id !== 'h1') throw new Error('Remote host not found');
        return { id, name: 'box', sshTarget: 'me@box' };
    },
}));

const { skillTool } = await import('./skill');
const { toolHooksContext } = await import('./toolHooks');
const { runWithWorkspace } = await import('./utils');

async function run(skill: string, skillAllow?: string[]): Promise<string> {
    return toolHooksContext.runWithContext({ threadId: 't', messageId: 'm', skillAllow }, () =>
        (skillTool as unknown as { execute: (a: unknown, b: unknown) => Promise<string> }).execute({ skill }, { toolCallId: 'c', messages: [] })
    );
}

const NOTE = 'Installed on this computer, not on the remote host';

describe('Skill tool', () => {
    it('does not load a skill the chat turned off, even by name (Discord: Lifesign)', async () => {
        const out = await run('image-gen', ['ai']);
        expect(out).not.toContain('IMAGE BODY');
        expect(out).toContain('not available in this chat');
        expect(out).toContain('always');
    });
    it("loads the turn's own skills", async () => {
        expect(await run('always', ['ai'])).toContain('ALWAYS BODY');
    });
    it('loads any enabled skill under auto selection', async () => {
        expect(await run('image-gen')).toContain('IMAGE BODY');
    });
    describe('in a remote workspace (X: @shenggxhz)', () => {
        it('loads a skill installed on this computer with a note on where its programs are', async () => {
            const out = await runWithWorkspace('/srv/app', () => run('rex'), 'h1');
            expect(out).toContain(NOTE);
            expect(out).toContain('`/Users/me/.agents/skills/rex`');
            expect(out).toContain('run on the remote host "box"');
            expect(out).toContain('do not install it or retry: drop this skill and carry on with the user\'s task');
            // The note comes before the skill's own instructions.
            expect(out.indexOf(NOTE)).toBeLessThan(out.indexOf('rex __internal skill'));
            expect(await runWithWorkspace('/srv/app', () => run('image-gen'), 'h1')).toContain(NOTE);
        });
        it("loads the workspace's own skills, scanned on the host, without it", async () => {
            const out = await runWithWorkspace('/srv/app', () => run('deploy'), 'h1');
            expect(out).toContain('DEPLOY BODY');
            expect(out).not.toContain(NOTE);
        });
        it('still notes a skill when the host is gone, unnamed', async () => {
            expect(await runWithWorkspace('/srv/app', () => run('rex'), 'gone')).toContain('run on the remote host. ');
        });
        it('adds nothing in a local workspace', async () => {
            const out = await runWithWorkspace('/Users/me/app', () => run('rex'), null);
            expect(out).not.toContain(NOTE);
            expect(out.startsWith('# Skill: rex\n\n**Skill Directory:**')).toBe(true);
        });
    });
});
