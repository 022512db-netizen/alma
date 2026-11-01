import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import { describeCommand, listAgentCommands } from './commands';

const base = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-commands-')));
const home = path.join(base, 'home');
const project = path.join(base, 'project');
const write = (file: string, text: string) => {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, text);
};

write(path.join(home, '.claude', 'commands', 'commit.md'), '---\ndescription: Commit staged work\nargument-hint: <message>\n---\nDo it.');
write(path.join(home, '.claude', 'commands', 'frontend', 'lint.md'), '# Lint\n\nRun the linter on the UI.');
write(path.join(home, '.claude', 'commands', 'review.md'), 'User-level review');
write(path.join(home, '.claude', 'skills', 'weather', 'SKILL.md'), '---\nname: weather\ndescription: "Look up the forecast"\n---\nbody');
fs.mkdirSync(path.join(home, '.claude', 'skills', 'no-skill-file'), { recursive: true });
write(path.join(project, '.claude', 'commands', 'review.md'), '---\ndescription: Project review\n---\n');
write(path.join(project, '.claude', 'skills', 'deploy', 'SKILL.md'), '---\ndescription: Ship it\n---\n');
write(path.join(home, '.codex', 'prompts', 'plan.md'), '---\ndescription: Make a plan\n---\n');
write(path.join(home, '.pi', 'agent', 'skills', 'brave-search', 'SKILL.md'), '---\nname: brave-search\ndescription: Search the web\n---\n');
write(path.join(home, '.pi', 'agent', 'prompts', 'fix.md'), 'Fix the bug');

afterAll(() => fs.rmSync(base, { recursive: true, force: true }));

describe('describeCommand', () => {
    it('reads the frontmatter', () => {
        expect(describeCommand('---\ndescription: A thing\nargument-hint: <x>\n---\nbody')).toEqual({ name: undefined, description: 'A thing', hint: '<x>' });
    });

    it('falls back to the first line of the body that is not a heading', () => {
        expect(describeCommand('# Title\n\nDoes the work.\nMore.').description).toBe('Does the work.');
    });
});

describe('listAgentCommands', () => {
    it("lists Claude Code's commands and skills, the project's first", () => {
        const list = listAgentCommands('claude', { home, cwd: project });
        const byName = Object.fromEntries(list.map(c => [c.name, c]));
        expect(byName.review.description).toBe('Project review');
        expect(byName.commit).toMatchObject({ description: 'Commit staged work', hint: '<message>', source: 'command' });
        expect(byName['frontend:lint'].description).toBe('Run the linter on the UI.');
        expect(byName.weather).toMatchObject({ description: 'Look up the forecast', source: 'skill' });
        expect(byName.deploy.source).toBe('skill');
        expect(byName['no-skill-file']).toBeUndefined();
        expect(list.filter(c => c.name === 'review')).toHaveLength(1);
    });

    it("lists Codex's saved prompts under prompts:", () => {
        expect(listAgentCommands('codex', { home, cwd: project }).map(c => c.name)).toEqual(['prompts:plan']);
    });

    it("lists pi's prompts and skills as it names them", () => {
        expect(
            listAgentCommands('pi', { home, cwd: project })
                .map(c => c.name)
                .sort()
        ).toEqual(['fix', 'skill:brave-search']);
    });

    it('has nothing for a shell, or a home with no agent folders', () => {
        expect(listAgentCommands('bash', { home, cwd: project })).toEqual([]);
        expect(listAgentCommands('claude', { home: path.join(base, 'empty'), cwd: null })).toEqual([]);
    });
});
