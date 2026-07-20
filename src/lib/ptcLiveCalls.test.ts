import { afterEach, describe, expect, it } from 'vitest';
import { ptcLiveCalls } from './ptcLiveCalls';

const PARENT = 'run_script-test-parent';

afterEach(() => {
    ptcLiveCalls.clear(PARENT);
    ptcLiveCalls.clear('other');
});

describe('ptcLiveCalls store', () => {
    it('returns a stable empty array for unknown parents', () => {
        expect(ptcLiveCalls.get('nope')).toEqual([]);
        expect(ptcLiveCalls.get('nope')).toBe(ptcLiveCalls.get('still-nope')); // shared EMPTY ref
    });

    it('appends new calls in order', () => {
        ptcLiveCalls.push(PARENT, { id: 'a', name: 'Read', status: 'running' });
        ptcLiveCalls.push(PARENT, { id: 'b', name: 'Bash', status: 'running' });
        const calls = ptcLiveCalls.get(PARENT);
        expect(calls.map(c => c.id)).toEqual(['a', 'b']);
        expect(calls.map(c => c.name)).toEqual(['Read', 'Bash']);
    });

    it('upserts by id: a running call is replaced by its completed event (not duplicated)', () => {
        ptcLiveCalls.push(PARENT, { id: 'a', name: 'Read', status: 'running' });
        ptcLiveCalls.push(PARENT, { id: 'a', name: 'Read', status: 'completed', durationMs: 12, resultPreview: 'file body', resultTokens: 300 });

        const calls = ptcLiveCalls.get(PARENT);
        expect(calls).toHaveLength(1);
        expect(calls[0]).toMatchObject({ id: 'a', status: 'completed', durationMs: 12, resultPreview: 'file body' });
    });

    it('returns a new array reference after a change (so useSyncExternalStore re-renders)', () => {
        ptcLiveCalls.push(PARENT, { id: 'a', name: 'Read' });
        const before = ptcLiveCalls.get(PARENT);
        ptcLiveCalls.push(PARENT, { id: 'b', name: 'Bash' });
        const after = ptcLiveCalls.get(PARENT);
        expect(after).not.toBe(before);
        expect(after).toHaveLength(2);
    });

    it('ignores calls without an id (cannot correlate start/finish)', () => {
        ptcLiveCalls.push(PARENT, { name: 'NoId' });
        expect(ptcLiveCalls.get(PARENT)).toEqual([]);
    });

    it('keeps parents isolated', () => {
        ptcLiveCalls.push(PARENT, { id: 'a', name: 'Read' });
        ptcLiveCalls.push('other', { id: 'x', name: 'Bash' });
        expect(ptcLiveCalls.get(PARENT).map(c => c.id)).toEqual(['a']);
        expect(ptcLiveCalls.get('other').map(c => c.id)).toEqual(['x']);
    });

    it('evicts old parents instead of growing without bound', () => {
        for (let i = 0; i < 65; i++) {
            ptcLiveCalls.push(`parent-${i}`, { id: `call-${i}`, name: 'Read', status: 'completed' });
        }

        expect(ptcLiveCalls.get('parent-0')).toEqual([]);
        expect(ptcLiveCalls.get('parent-64')).toHaveLength(1);
    });
});
