import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import { CLAUDE_BUILTIN_AGENTS, describeCommand, listAgentCommands, listClaudeAgents, listCodexSkills, wslCommandRoots } from './commands';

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
write(path.join(project, '.omp', 'commands', 'ship.md'), '---\ndescription: Ship it\n---\n');
write(path.join(home, '.omp', 'agent', 'prompts', 'tidy.md'), 'Tidy up');
write(path.join(home, '.omp', 'agent', 'skills', 'grep-it', 'SKILL.md'), '---\nname: grep-it\ndescription: Grep\n---\n');
write(path.join(home, '.agents', 'skills', 'shared', 'SKILL.md'), '---\ndescription: Shared\n---\n');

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

    it("lists Codex's skills for the $ list, the project's first, and keeps them out of the / list", () => {
        const codexHome = path.join(base, 'codex-home');
        const repo = path.join(base, 'codex-repo');
        write(path.join(codexHome, 'skills', 'review', 'SKILL.md'), '---\nname: review\ndescription: User review\n---\n');
        write(path.join(codexHome, 'skills', '.system', 'skill-creator', 'SKILL.md'), '---\nname: skill-creator\ndescription: Make a skill\n---\n');
        write(path.join(repo, '.agents', 'skills', 'review', 'SKILL.md'), '---\nname: review\ndescription: Project review\n---\n');
        write(path.join(repo, '.codex', 'skills', 'lint-it', 'SKILL.md'), '---\nname: lint-it\ndescription: Lint\n---\n');
        fs.mkdirSync(path.join(repo, '.git', 'x'), { recursive: true });
        fs.mkdirSync(path.join(repo, 'src'), { recursive: true });
        const list = listCodexSkills({ home, cwd: path.join(repo, 'src'), codexHome });
        expect(list.map(c => c.name)).toEqual(['lint-it', 'review', 'shared', 'skill-creator']);
        expect(list.find(c => c.name === 'review')).toEqual({ name: 'review', description: 'Project review', source: 'skill' });
        expect(listAgentCommands('codex', { home, cwd: repo, codexHome }).map(c => c.name)).toEqual([]);
    });

    it("lists pi's prompts and skills as it names them", () => {
        expect(
            listAgentCommands('pi', { home, cwd: project })
                .map(c => c.name)
                .sort()
        ).toEqual(['fix', 'skill:brave-search', 'skill:shared']);
    });

    it("lists omp's own commands, prompts and skills, then .agents' and Claude Code's, as omp names them", () => {
        const list = listAgentCommands('omp', { home, cwd: project });
        expect(list.map(c => c.name)).toEqual([
            'ship',
            'tidy',
            'skill:grep-it',
            'skill:shared',
            'review',
            'skill:deploy',
            'commit',
            'frontend:lint',
            'skill:weather',
        ]);
        expect(list[0]).toMatchObject({ description: 'Ship it', source: 'command' });
        expect(list[1].source).toBe('prompt');
        // pi's own folders are not omp's.
        expect(list.some(c => c.name === 'fix' || c.name === 'skill:brave-search')).toBe(false);
    });

    it('has nothing for a shell, or a home with no agent folders', () => {
        expect(listAgentCommands('bash', { home, cwd: project })).toEqual([]);
        expect(listAgentCommands('claude', { home: path.join(base, 'empty'), cwd: null })).toEqual([]);
    });
});

describe("Claude Code's plugins", () => {
    const pbase = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-plugins-')));
    const phome = path.join(pbase, 'home');
    const config = path.join(phome, '.claude');
    const cache = path.join(config, 'plugins', 'cache', 'mkt');
    write(path.join(cache, 'skills-pack', '1.0', '.claude-plugin', 'plugin.json'), JSON.stringify({ name: 'mattpocock-skills' }));
    write(path.join(cache, 'skills-pack', '1.0', 'skills', 'grill-me', 'SKILL.md'), '---\nname: grill-me\ndescription: Grill me on the plan\n---\n');
    write(path.join(cache, 'skills-pack', '1.0', 'commands', 'tidy.md'), '---\ndescription: Tidy\n---\n');
    write(path.join(cache, 'off', '1.0', 'skills', 'nope', 'SKILL.md'), '---\ndescription: Off\n---\n');
    write(path.join(cache, 'mine', '1.0', 'skills', 'local', 'SKILL.md'), '---\ndescription: Here only\n---\n');
    write(
        path.join(config, 'plugins', 'installed_plugins.json'),
        JSON.stringify({
            version: 2,
            plugins: {
                'skills-pack@mkt': [{ scope: 'user', installPath: path.join(cache, 'skills-pack', '1.0') }],
                'off@mkt': [{ scope: 'user', installPath: path.join(cache, 'off', '1.0') }],
                'mine@mkt': [{ scope: 'project', projectPath: path.join(pbase, 'proj'), installPath: path.join(cache, 'mine', '1.0') }],
            },
        })
    );
    write(path.join(config, 'settings.json'), JSON.stringify({ enabledPlugins: { 'skills-pack@mkt': true, 'off@mkt': false } }));
    afterAll(() => fs.rmSync(pbase, { recursive: true, force: true }));

    it("lists an installed plugin's skills and commands under its name (Discord: edc)", () => {
        const names = listAgentCommands('claude', { home: phome, cwd: path.join(pbase, 'elsewhere') }).map(c => c.name);
        expect(names).toContain('mattpocock-skills:grill-me');
        expect(names).toContain('mattpocock-skills:tidy');
        expect(names.some(n => n.startsWith('off:'))).toBe(false);
        expect(names).not.toContain('mine:local');
    });

    it("lists a project's plugin in that project", () => {
        const names = listAgentCommands('claude', { home: phome, cwd: path.join(pbase, 'proj', 'src') }).map(c => c.name);
        expect(names).toContain('mine:local');
    });
});

describe("pi's shared .agents skills", () => {
    it('lists the user\'s .agents skills and the project\'s up to the repository top', () => {
        const repo = path.join(base, 'repo');
        const sub = path.join(repo, 'pkg', 'app');
        fs.mkdirSync(path.join(repo, '.git'), { recursive: true });
        write(path.join(repo, '.agents', 'skills', 'repo-wide', 'SKILL.md'), '---\ndescription: Repo\n---\n');
        write(path.join(sub, '.agents', 'skills', 'local', 'SKILL.md'), '---\ndescription: Local\n---\n');
        // Above the repository: not pi's.
        write(path.join(base, '.agents', 'skills', 'outside', 'SKILL.md'), '---\ndescription: Outside\n---\n');
        const names = listAgentCommands('pi', { home, cwd: sub }).map(c => c.name);
        expect(names).toEqual(['fix', 'skill:brave-search', 'skill:local', 'skill:repo-wide', 'skill:shared']);
    });
});

describe("Claude Code's subagents, the @ list (X: @Michael25651150)", () => {
    const abase = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-agents-')));
    const ahome = path.join(abase, 'home');
    const config = path.join(abase, 'config');
    const top = path.join(abase, 'repo');
    const proj = path.join(top, 'pkg', 'app');
    fs.mkdirSync(path.join(top, '.git'), { recursive: true });
    write(path.join(proj, '.claude', 'agents', 'reviewer.md'), '---\nname: code-reviewer\ndescription: Reviews code for bugs\ntools: Read, Grep\n---\nYou review code.');
    write(path.join(proj, '.claude', 'agents', 'nested', 'db.md'), '---\nname: db-expert\ndescription: "Knows the schema\\n\\nExamples: <example>…</example>"\n---\n');
    write(path.join(proj, '.claude', 'agents', 'noname.md'), '---\ndescription: No name, not an agent\n---\n');
    write(path.join(proj, '.claude', 'agents', 'nodesc.md'), '---\nname: no-desc\n---\nNo description, not an agent');
    write(path.join(proj, '.claude', 'agents', 'plain.md'), 'Not an agent at all');
    write(path.join(proj, '.claude', 'agents', 'odd.md'), '---\nname: odd name\ndescription: Odd\n---\n');
    write(path.join(top, '.claude', 'agents', 'top.md'), '---\nname: top-agent\ndescription: From the top\n---\n');
    write(path.join(abase, '.claude', 'agents', 'above.md'), '---\nname: above\ndescription: Above the repository\n---\n');
    write(path.join(config, 'agents', 'reviewer.md'), "---\nname: code-reviewer\ndescription: The user's reviewer\n---\n");
    write(path.join(config, 'agents', 'writer.md'), '---\nname: writer\ndescription: |\n  Writes docs\n---\nYou write docs.');
    write(path.join(ahome, '.claude', 'agents', 'explore.md'), '---\nname: Explore\ndescription: My own Explore\n---\n');
    const plugin = path.join(ahome, 'plugins', 'cache', 'tools');
    write(
        path.join(ahome, '.claude', 'plugins', 'installed_plugins.json'),
        JSON.stringify({
            version: 2,
            plugins: {
                'tools@market': [{ scope: 'user', installPath: plugin }],
                'off@market': [{ scope: 'user', installPath: `${plugin}-off` }],
            },
        })
    );
    write(path.join(ahome, '.claude', 'settings.json'), JSON.stringify({ enabledPlugins: { 'off@market': false } }));
    write(path.join(plugin, '.claude-plugin', 'plugin.json'), JSON.stringify({ name: 'tools' }));
    write(path.join(plugin, 'agents', 'tester.md'), '---\nname: tester\ndescription: Writes tests\n---\n');
    write(path.join(`${plugin}-off`, 'agents', 'hidden.md'), '---\nname: hidden\ndescription: Switched off\n---\n');
    afterAll(() => fs.rmSync(abase, { recursive: true, force: true }));
    const builtins = CLAUDE_BUILTIN_AGENTS.filter(a => a.name !== 'Explore');

    it("lists the project's up to the repository's top, the user's, the plugins' and the built-in ones, the first of a name winning", () => {
        expect(listClaudeAgents({ home: ahome, cwd: proj, claudeConfigDir: config })).toEqual([
            { name: 'db-expert', description: 'Knows the schema', source: 'agent' },
            { name: 'code-reviewer', description: 'Reviews code for bugs', source: 'agent' },
            { name: 'top-agent', description: 'From the top', source: 'agent' },
            { name: 'writer', description: 'You write docs.', source: 'agent' },
            { name: 'Explore', description: 'My own Explore', source: 'agent' },
            { name: 'tools:tester', description: 'Writes tests', source: 'agent' },
            ...builtins,
        ]);
    });

    it('lists the user\'s, the plugins\' and the built-in ones with no pane', () => {
        expect(listClaudeAgents({ home: ahome, cwd: null, claudeConfigDir: config }).map(a => a.name)).toEqual([
            'code-reviewer',
            'writer',
            'Explore',
            'tools:tester',
            ...builtins.map(a => a.name),
        ]);
    });

    it('stops at the home folder, which holds the user\'s', () => {
        const inHome = path.join(ahome, 'scratch');
        fs.mkdirSync(inHome, { recursive: true });
        expect(listClaudeAgents({ home: ahome, cwd: inHome }).map(a => a.name)).toEqual(['Explore', 'tools:tester', ...builtins.map(a => a.name)]);
    });

    it('keeps them out of the / list', () => {
        expect(listAgentCommands('claude', { home: ahome, cwd: proj, claudeConfigDir: config })).toEqual([]);
    });
});

describe('wslCommandRoots', () => {
    const toHost = (posix: string) => `\\\\wsl.localhost\\Ubuntu${posix.replace(/\//g, '\\')}`;

    it("reads a WSL pane's commands from the distro's home", () => {
        expect(wslCommandRoots('/home/u/app', toHost)).toEqual({ home: '\\\\wsl.localhost\\Ubuntu\\home\\u', cwd: '\\\\wsl.localhost\\Ubuntu\\home\\u\\app' });
        expect(wslCommandRoots('\\\\wsl$\\Debian\\root\\x', toHost)).toEqual({ home: '\\\\wsl$\\Debian\\root', cwd: '\\\\wsl$\\Debian\\root\\x' });
    });

    it('asks the distro for its home when the folder is not under it', () => {
        expect(wslCommandRoots('/mnt/c/src', toHost, d => (d === 'Ubuntu' ? '/home/me' : null))?.home).toBe('\\\\wsl.localhost\\Ubuntu\\home\\me');
        expect(wslCommandRoots('/mnt/c/src', toHost)).toBeNull();
    });

    it('leaves a Windows folder, or one no distro has, alone', () => {
        expect(wslCommandRoots('C:\\Users\\u\\app', toHost)).toBeNull();
        expect(wslCommandRoots('/home/u/app', () => null)).toBeNull();
        expect(wslCommandRoots(null, toHost)).toBeNull();
    });
});
