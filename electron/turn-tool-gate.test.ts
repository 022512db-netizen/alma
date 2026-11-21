import { describe, expect, it } from 'vitest';
import { gateChosenTools, toolsChosen } from './turn-tool-gate';

const catalog = Object.fromEntries(
    ['ToolSearch', 'AskUserQuestion', 'widgetRenderer', 'widgetReadme', 'pieChart', 'barChart', 'Write', 'Read', 'Bash', 'BashOutput', 'KillShell', 'WebSearch', 'Skill'].map(n => [n, n])
);

describe('turn tool gate', () => {
    it('reads Auto and an absent list as not chosen', () => {
        expect(toolsChosen(['__auto__'])).toBe(false);
        expect(toolsChosen(undefined)).toBe(false);
        expect(toolsChosen([])).toBe(true);
        expect(toolsChosen(['WebSearch'])).toBe(true);
    });

    it('leaves nothing callable but the display tools when every box is cleared', () => {
        const r = gateChosenTools(catalog, ['ToolSearch', 'AskUserQuestion', 'Write'], { toolKeys: [], skillRequiredTools: [], artifacts: false });
        expect(Object.keys(r.catalog).sort()).toEqual(['AskUserQuestion', 'barChart', 'pieChart', 'widgetReadme', 'widgetRenderer']);
        expect(r.activeTools).not.toContain('ToolSearch');
        expect(r.activeTools).not.toContain('Write');
    });

    it('keeps the picked tools, the skills’ tools and their companions', () => {
        const r = gateChosenTools(catalog, [], { toolKeys: ['WebSearch'], skillRequiredTools: ['Bash', 'Skill'], artifacts: false });
        for (const t of ['WebSearch', 'Bash', 'BashOutput', 'KillShell', 'Skill']) expect(r.catalog).toHaveProperty(t);
        expect(r.catalog).not.toHaveProperty('Write');
        expect(r.activeTools).toContain('WebSearch');
    });

    it('keeps the artifact tools in artifact mode', () => {
        const r = gateChosenTools(catalog, [], { toolKeys: [], skillRequiredTools: [], artifacts: true });
        expect(r.catalog).toHaveProperty('Write');
        expect(r.catalog).not.toHaveProperty('ToolSearch');
    });
});
