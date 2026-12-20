import { describe, expect, it } from 'vitest';
import { READ_ONLY_TOOL_KEYS, readOnlyToolGate } from './readOnlyTurn';

describe('readOnlyToolGate', () => {
    const tools = { Bash: 1, Read: 2, Grep: 3, Edit: 4, Write: 5, Task: 6, Skill: 7, github__create_issue: 8, Glob: 9, pieChart: 10 };
    const keys = { effectiveToolKeys: Object.keys(tools), initialActiveTools: ['Bash', 'Read', 'Edit'] };

    it('keeps only the reading tools on a read-only turn', () => {
        const out = readOnlyToolGate(true, tools, keys);
        expect(Object.keys(out.tools!).sort()).toEqual(['Glob', 'Grep', 'Read', 'pieChart']);
        expect(out.effectiveToolKeys).toEqual(['Read', 'Grep', 'Glob', 'pieChart']);
        expect(out.initialActiveTools).toEqual(['Read']);
    });

    it('leaves any other turn alone', () => {
        const out = readOnlyToolGate(undefined, tools, keys);
        expect(out.tools).toBe(tools);
        expect(out.effectiveToolKeys).toBe(keys.effectiveToolKeys);
    });

    it('asks only for reading tools', () => {
        expect([...READ_ONLY_TOOL_KEYS]).toEqual(['Read', 'Grep', 'Glob']);
    });
});
