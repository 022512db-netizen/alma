import { describe, expect, it } from 'vitest';
import type { HerdrStatusChange } from './hub';
import { PhoneAlertGate } from './phone-alert-gate';

const change = (pane: string, from: string, to: string): HerdrStatusChange => ({
    pane_id: pane,
    tab_id: 't',
    workspace_id: 'w',
    agent: 'claude',
    title: '',
    from,
    to,
    at: 0,
});

// Discord: xiangri1124 — a push as a pane opened, Needs your input from idle
// panes, and one turn finishing twice.
describe('PhoneAlertGate', () => {
    it('pushes a turn that finishes, and a question asked while working', () => {
        const g = new PhoneAlertGate();
        g.seen(['p1'], 0);
        expect(g.allow(change('p1', 'idle', 'working'), 100_000)).toBe(false);
        expect(g.allow(change('p1', 'working', 'blocked'), 130_000)).toBe(true);
        expect(g.allow(change('p1', 'blocked', 'working'), 140_000)).toBe(false);
        expect(g.allow(change('p1', 'working', 'done'), 200_000)).toBe(true);
    });

    it('stays quiet while a new pane starts its agent', () => {
        const g = new PhoneAlertGate();
        g.seen(['old'], 0);
        g.seen(['old', 'new'], 50_000);
        g.allow(change('new', 'unknown', 'working'), 51_000);
        expect(g.allow(change('new', 'working', 'done'), 55_000)).toBe(false);
        g.allow(change('new', 'done', 'working'), 80_000);
        expect(g.allow(change('new', 'working', 'done'), 120_000)).toBe(true);
    });

    it('does not push Needs your input from a pane that has not worked lately', () => {
        const g = new PhoneAlertGate();
        g.seen(['p1'], 0);
        expect(g.allow(change('p1', 'idle', 'blocked'), 500_000)).toBe(false);
        g.allow(change('p1', 'idle', 'working'), 600_000);
        g.allow(change('p1', 'working', 'unknown'), 610_000);
        expect(g.allow(change('p1', 'unknown', 'blocked'), 620_000)).toBe(true);
    });

    it('pushes one Finished for a turn that settles twice', () => {
        const g = new PhoneAlertGate();
        g.seen(['p1'], 0);
        g.allow(change('p1', 'idle', 'working'), 100_000);
        expect(g.allow(change('p1', 'working', 'done'), 200_000)).toBe(true);
        g.allow(change('p1', 'done', 'working'), 201_000);
        expect(g.allow(change('p1', 'working', 'done'), 210_000)).toBe(false);
        g.allow(change('p1', 'done', 'working'), 400_000);
        expect(g.allow(change('p1', 'working', 'done'), 500_000)).toBe(true);
    });
});
