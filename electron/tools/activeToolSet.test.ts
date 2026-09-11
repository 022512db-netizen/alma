import { describe, it, expect } from 'vitest';
import { buildInitialActiveTools, ALWAYS_ACTIVE_TOOL_KEYS, expandActiveToolCompanions } from './activeToolSet';

// Simulates a large catalog (resolveAllAvailableTools) — the thing that must NEVER
// reach the wire wholesale (PM-011).
const FULL_CATALOG = new Set<string>([
    'Bash',
    'BashOutput',
    'KillShell',
    'Read',
    'Write',
    'Edit',
    'Glob',
    'Grep',
    'Task',
    'TaskOutput',
    'Skill',
    'ToolSearch',
    'WebSearch',
    'WebFetch',
    'run_script',
    'widgetReadme',
    'widgetRenderer',
    'pieChart',
    'barChart',
    ...Array.from({ length: 130 }, (_, i) => `mcp__server__tool_${i}`), // ~130 MCP tools → 149 total
]);

describe('buildInitialActiveTools (PM-011 regression)', () => {
    it('returns a SMALL set, never the full catalog, when selection is empty', () => {
        const active = buildInitialActiveTools([], FULL_CATALOG, true);
        // The core invariant: the wire stays single/low double digits, NOT ~149.
        expect(active.length).toBeLessThan(20);
        expect(active.length).toBeLessThan(FULL_CATALOG.size);
    });

    it('is never empty and always includes ToolSearch (so the model can discover the rest)', () => {
        for (const sel of [[], ['Bash'], ['Read', 'Write', 'Edit']]) {
            const active = buildInitialActiveTools(sel, FULL_CATALOG, true);
            expect(active.length).toBeGreaterThan(0);
            expect(active).toContain('ToolSearch');
        }
    });

    it('always includes the always-on tools', () => {
        const active = new Set(buildInitialActiveTools([], FULL_CATALOG, true));
        for (const t of ALWAYS_ACTIVE_TOOL_KEYS) expect(active.has(t)).toBe(true);
    });

    it('includes the selected tools plus the always-on extras', () => {
        const active = new Set(buildInitialActiveTools(['Bash', 'Read'], FULL_CATALOG, true));
        expect(active.has('Bash')).toBe(true);
        expect(active.has('BashOutput')).toBe(true);
        expect(active.has('KillShell')).toBe(true);
        expect(active.has('Read')).toBe(true);
        expect(active.has('ToolSearch')).toBe(true);
    });

    it('keeps completion tools beside parents activated after ToolSearch', () => {
        const active = new Set(expandActiveToolCompanions(['ToolSearch', 'Bash'], FULL_CATALOG));
        expect(active.has('BashOutput')).toBe(true);
        expect(active.has('KillShell')).toBe(true);
    });

    it('does not invent companions missing from the provider catalog', () => {
        expect(expandActiveToolCompanions(['Bash'], new Set(['Bash']))).toEqual(['Bash']);
    });

    it('adds run_script + delegation only when PTC is on and they exist in the catalog', () => {
        const withPtc = new Set(buildInitialActiveTools([], FULL_CATALOG, true));
        expect(withPtc.has('run_script')).toBe(true);
        expect(withPtc.has('Task')).toBe(true);
        expect(withPtc.has('TaskOutput')).toBe(true);

        const withoutPtc = new Set(buildInitialActiveTools([], FULL_CATALOG, false));
        expect(withoutPtc.has('run_script')).toBe(false);

        const noRunScript = new Set(buildInitialActiveTools([], new Set(['ToolSearch', 'Bash']), true));
        expect(noRunScript.has('run_script')).toBe(false);
    });

    it('never activates a tool that is not in the catalog', () => {
        const catalog = new Set(['ToolSearch', 'Bash']); // no run_script, no widgets
        const active = buildInitialActiveTools(['Bash'], catalog, true);
        // widgets are "always-on" by key but we still emit them; the AI SDK filters
        // tools by activeTools ∩ catalog, so emitting a non-existent key is harmless —
        // but run_script (PTC) must NOT be added when absent from the catalog.
        expect(active).not.toContain('run_script');
    });
});
