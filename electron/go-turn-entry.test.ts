import { describe, expect, it } from 'vitest';
import { NotifyingMap, logPluginGate } from './go-turn-entry';

describe('NotifyingMap', () => {
    it('reports a key once when it arrives and once when it leaves', () => {
        const seen: string[] = [];
        const m = new NotifyingMap<string, number>(k => seen.push(`${k}:${m.has(k)}`));
        m.set('a', 1);
        m.set('a', 2); // a value change is no hold change
        m.set('b', 3);
        expect(m.delete('a')).toBe(true);
        expect(m.delete('a')).toBe(false);
        m.clear();
        expect(seen).toEqual(['a:true', 'b:true', 'a:false', 'b:false']);
        expect(m.size).toBe(0);
        expect(m.get('a')).toBeUndefined();
    });
});

describe('logPluginGate', () => {
    it('logs Go’s answer and flags a "no plugin" Node contradicts', () => {
        const lines: string[] = [];
        const log = (l: string) => lines.push(l);
        logPluginGate('t1', 'p:m', false, [], log);
        logPluginGate('t1', 'p:m', true, ['a'], log);
        logPluginGate('t1', 'p:m', false, ['a', 'b'], log);
        expect(lines).toEqual([
            '[PluginGate] thread t1 (p:m): Go says no plugin takes part',
            '[PluginGate] thread t1 (p:m): Go says plugins may take part',
            '[PluginGate] thread t1 (p:m): Go says no plugin takes part — DISAGREES: Node has enabled plugin(s) a, b',
        ]);
    });
});
