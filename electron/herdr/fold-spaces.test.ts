import { describe, expect, it } from 'vitest';
import { foldSameNamed } from './core-source';

const tab = (id: string) => ({ id, name: id, root: { id: 'r' + id, type: 'row' as const, children: [] } });

describe('foldSameNamed', () => {
    it('puts the tabs of workspaces sharing a name into the fullest, where it stood', () => {
        const spaces = [
            { id: 'a1', name: 'alma', tabs: [tab('t1')] },
            { id: 'm', name: 'magpie', tabs: [tab('t2')] },
            { id: 'a2', name: 'alma', tabs: [tab('t3'), tab('t4')] },
            { id: 'u1', name: '', tabs: [tab('t5')] },
            { id: 'u2', name: '', tabs: [tab('t6')] },
            { id: 'a3', name: 'alma', tabs: [tab('t7')] },
        ];
        const out = foldSameNamed(spaces as never)!;
        expect(out.map(s => [s.id, (s.tabs ?? []).map(t => t.id)])).toEqual([
            ['m', ['t2']],
            ['a2', ['t3', 't4', 't1', 't7']],
            ['u1', ['t5']],
            ['u2', ['t6']],
        ]);
        expect(spaces[2].tabs.length).toBe(2); // the input is left as it was
    });

    it('leaves a layout whose names are all different alone', () => {
        expect(foldSameNamed([{ id: 'a', name: 'alma', tabs: [] }] as never)).toBeNull();
    });
});
