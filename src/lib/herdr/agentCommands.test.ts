import { describe, expect, it } from 'vitest';
import { builtinSlashCommands, matchSlashCommands, mergeSlashCommands, parseSlashCommands, slashQuery } from './agentCommands';

describe('slashQuery', () => {
    it('reads a command name being typed', () => {
        expect(slashQuery('/')).toBe('');
        expect(slashQuery('/rev')).toBe('rev');
        expect(slashQuery('/skill:br')).toBe('skill:br');
    });

    it('is null for a path, a finished command, or other text', () => {
        expect(slashQuery('/Users/me/shot.png')).toBeNull();
        expect(slashQuery('/review ')).toBeNull();
        expect(slashQuery('run /model')).toBeNull();
        expect(slashQuery('')).toBeNull();
    });
});

describe('builtinSlashCommands', () => {
    it('has commands for the agents herdr knows, none for a shell', () => {
        expect(builtinSlashCommands('claude').some(c => c.name === 'compact')).toBe(true);
        expect(builtinSlashCommands('codex').some(c => c.name === 'review')).toBe(true);
        expect(builtinSlashCommands('pi').some(c => c.name === 'model')).toBe(true);
        expect(builtinSlashCommands(null)).toEqual([]);
        expect(builtinSlashCommands('zsh')).toEqual([]);
    });

    it("leaves out Claude's commands that only open a picker on the terminal", () => {
        const names = builtinSlashCommands('claude').map(c => c.name);
        for (const picker of ['config', 'resume', 'agents', 'permissions']) expect(names).not.toContain(picker);
    });
});

describe('parseSlashCommands', () => {
    it('keeps well-formed entries and drops the rest', () => {
        const json = {
            commands: [
                { name: 'deploy', description: 'Ship it', source: 'skill' },
                { name: 'frontend:lint', description: 'Lint', hint: '<dir>', source: 'command' },
                { name: 'bad name', description: 'x' },
                { description: 'no name' },
                null,
            ],
        };
        expect(parseSlashCommands(json)).toEqual([
            { name: 'deploy', description: 'Ship it', hint: undefined, source: 'skill' },
            { name: 'frontend:lint', description: 'Lint', hint: '<dir>', source: 'command' },
        ]);
    });

    it('is empty for an older Alma that answers with something else', () => {
        expect(parseSlashCommands(null)).toEqual([]);
        expect(parseSlashCommands({ error: 'x' })).toEqual([]);
    });
});

describe('mergeSlashCommands and matchSlashCommands', () => {
    const builtins = builtinSlashCommands('claude');
    const own = parseSlashCommands({
        commands: [
            { name: 'review', description: 'My own review', source: 'command' },
            { name: 'weather', description: 'Look up the forecast', source: 'skill' },
        ],
    });
    const all = mergeSlashCommands(builtins, own);

    it("lets the user's command replace a built-in of the same name", () => {
        expect(all.filter(c => c.name === 'review')).toEqual([own[0]]);
        expect(all.some(c => c.name === 'weather')).toBe(true);
    });

    it('lists everything for a bare slash, name prefixes first', () => {
        expect(matchSlashCommands(all, '')).toBe(all);
        const co = matchSlashCommands(all, 'co').map(c => c.name);
        expect(co.slice(0, 2)).toEqual(['compact', 'context']);
        expect(matchSlashCommands(all, 'forecast').map(c => c.name)).toEqual(['weather']);
        expect(matchSlashCommands(all, 'zzz')).toEqual([]);
    });

    it('matches a namespaced name by its last part', () => {
        const pi = mergeSlashCommands(builtinSlashCommands('pi'), [{ name: 'skill:brave-search', description: '', source: 'skill' }]);
        expect(matchSlashCommands(pi, 'brave').map(c => c.name)).toEqual(['skill:brave-search']);
    });
});
