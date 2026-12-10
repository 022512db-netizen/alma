import { describe, expect, it } from 'vitest';
import { NotifyingMap, logPluginGate, pluginsInTurn } from './go-turn-entry';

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
            '[PluginGate] thread t1 (p:m): Go says no plugin takes part — DISAGREES: Node has plugin(s) that may take part: a, b',
        ]);
    });
});

describe('pluginsInTurn', () => {
    // G46: a dormant plugin (an auth plugin registering only a provider)
    // takes part only through a plugin: model.
    const live: Record<string, string[]> = { hooks: ['events.on'], auth: [] };
    const of = (id: string) => live[id] ?? [];
    it('counts the live plugins on a provider model', () => {
        expect(pluginsInTurn('openai:gpt', ['auth', 'hooks', 'gone'], of)).toEqual(['hooks']);
        expect(pluginsInTurn('openai:gpt', ['auth'], of)).toEqual([]);
    });
    it('counts every enabled plugin on a plugin model', () => {
        expect(pluginsInTurn('plugin:auth:m', ['auth', 'hooks'], of)).toEqual(['auth', 'hooks']);
    });
});
