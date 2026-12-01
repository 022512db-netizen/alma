import { describe, expect, it } from 'vitest';
import { ALL_BUILT_IN_TOOL_KEYS, isPickerlessSend, resolveClientToolSelection } from './clientToolSelection';

const mcpTools = [
    { id: 'files__read_file', serverName: 'files' },
    { id: 'files__list_dir', serverName: 'files' },
    { id: 'notion__search', serverName: 'notion' },
];

// The iOS / Android send (ThreadSocket.swift / ThreadSocket.kt).
const phone = { tools: ['__auto__'], enabledMCPServerIds: [] };

describe('resolveClientToolSelection (Discord: emmm)', () => {
    it('a phone send on a new chat gets every tool when the desktop default is "all"', () => {
        const r = resolveClientToolSelection({ ...phone, threadTools: null, defaultToolSelection: 'all', mcpTools });
        expect(r.resolved).toBe('default-all');
        expect(r.tools).toEqual([...ALL_BUILT_IN_TOOL_KEYS, 'files__read_file', 'files__list_dir', 'notion__search']);
        expect(r.tools).toContain('Skill');
        expect(r.tools).toContain('Read');
        expect(r.enabledMCPServerIds).toEqual(['files', 'notion']);
    });

    it('a phone send follows the tools picked for the thread on the desktop', () => {
        const r = resolveClientToolSelection({ ...phone, threadTools: ['Read', 'Bash', 'notion__search'], defaultToolSelection: 'all', mcpTools });
        expect(r).toEqual({ tools: ['Read', 'Bash', 'notion__search'], enabledMCPServerIds: ['notion'], resolved: 'thread' });
    });

    it('auto stays auto, with the enabled MCP servers the desktop would send', () => {
        expect(resolveClientToolSelection({ ...phone, threadTools: '__auto__', defaultToolSelection: 'all', mcpTools })).toEqual({
            tools: ['__auto__'],
            enabledMCPServerIds: ['files', 'notion'],
            resolved: 'thread-auto',
        });
        expect(resolveClientToolSelection({ ...phone, threadTools: undefined, defaultToolSelection: undefined, mcpTools }).tools).toEqual(['__auto__']);
    });

    it('"none" stays none', () => {
        expect(resolveClientToolSelection({ ...phone, threadTools: null, defaultToolSelection: 'none', mcpTools })).toMatchObject({
            tools: [],
            enabledMCPServerIds: [],
        });
    });

    it('a desktop send with its own picks is left alone', () => {
        const picked = { tools: ['Read'], enabledMCPServerIds: [] };
        expect(resolveClientToolSelection({ ...picked, threadTools: null, defaultToolSelection: 'all', mcpTools })).toEqual({ ...picked, resolved: false });
        const autoWithMcp = { tools: ['__auto__'], enabledMCPServerIds: ['files'] };
        expect(resolveClientToolSelection({ ...autoWithMcp, threadTools: null, defaultToolSelection: 'all', mcpTools }).resolved).toBe(false);
        expect(isPickerlessSend(['__auto__'], undefined)).toBe(true);
        expect(isPickerlessSend([], [])).toBe(false);
    });
});
