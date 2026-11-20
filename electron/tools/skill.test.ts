import { describe, expect, it, vi } from 'vitest';

const skills = [
    { id: 'img', name: 'image-gen', path: '/s/image-gen', enabled: true, content: 'IMAGE BODY' },
    { id: 'ai', name: 'always', path: '/s/always', enabled: true, content: 'ALWAYS BODY' },
];
vi.mock('../skills/skillsManager', () => ({
    skillsManager: {
        getSkillByName: (n: string) => skills.find(s => s.name === n),
        getSkillById: (id: string) => skills.find(s => s.id === id),
        getEnabledSkills: () => skills,
    },
}));
vi.mock('../projectCard', () => ({ checkSkillAgainstBoundary: () => null }));

const { skillTool } = await import('./skill');
const { toolHooksContext } = await import('./toolHooks');

async function run(skill: string, skillAllow?: string[]): Promise<string> {
    return toolHooksContext.runWithContext({ threadId: 't', messageId: 'm', skillAllow }, () =>
        (skillTool as unknown as { execute: (a: unknown, b: unknown) => Promise<string> }).execute({ skill }, { toolCallId: 'c', messages: [] })
    );
}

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
});
