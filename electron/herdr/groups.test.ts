import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { cleanThreadGroup, cleanThreadGroupName, HerdrGroups } from './groups';

describe('HerdrGroups', () => {
    it('normalizes group names and validates ids', () => {
        expect(cleanThreadGroupName('  Mu\n编辑\t组件  ')).toBe('Mu 编辑 组件');
        expect(cleanThreadGroupName('   ')).toBe('');
        expect(cleanThreadGroup({ id: 'grp_1-a', name: 'Release checks' })).toEqual({ id: 'grp_1-a', name: 'Release checks' });
        expect(cleanThreadGroup({ id: 'bad id', name: 'x' })).toBeNull();
        expect(cleanThreadGroup({ id: 'g1', name: '' })).toBeNull();
    });

    it('persists set, batch setMany, rename, dissolve, and ungroup', () => {
        const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-herdr-groups-'));
        const file = path.join(dir, 'thread-groups.json');
        try {
            const g = new HerdrGroups(file);
            expect(g.list()).toEqual({});

            g.set('t1', { id: 'g1', name: 'Mu 编辑与文档组件' });
            g.setMany(['t2', 't3'], { id: 'g1', name: 'Mu 编辑与文档组件' });
            expect(Object.keys(g.list())).toEqual(['t1', 't2', 't3']);

            g.rename('g1', 'Mu Docs');
            expect(g.get('t1')).toEqual({ id: 'g1', name: 'Mu Docs' });
            expect(g.get('t3')).toEqual({ id: 'g1', name: 'Mu Docs' });

            g.set('t2', null);
            expect(g.get('t2')).toBeNull();

            g.set('t4', { id: 'g2', name: 'Other' });
            g.dissolve('g1');
            expect(g.list()).toEqual({ t4: { id: 'g2', name: 'Other' } });

            const reloaded = new HerdrGroups(file);
            expect(reloaded.list()).toEqual({ t4: { id: 'g2', name: 'Other' } });
        } finally {
            fs.rmSync(dir, { recursive: true, force: true });
        }
    });
});
