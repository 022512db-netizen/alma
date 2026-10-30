import { describe, expect, it } from 'vitest';
import { tailOfDailyNote } from './dailyNotes';

describe('tailOfDailyNote', () => {
    it('keeps a short note whole', () => {
        expect(tailOfDailyNote('- a\n- b', 100, '/m/d.md')).toBe('- a\n- b');
    });

    it('keeps the newest whole lines of a long note and says where the rest is', () => {
        const lines = Array.from({ length: 100 }, (_, i) => `- entry ${i}`);
        const out = tailOfDailyNote(lines.join('\n'), 60, '/m/d.md');
        expect(out.startsWith('[Earlier entries (')).toBe(true);
        expect(out).toContain('/m/d.md');
        const kept = out.split('\n').slice(1);
        expect(kept.at(-1)).toBe('- entry 99');
        expect(kept.every(l => lines.includes(l))).toBe(true);
        expect(kept.join('\n').length).toBeLessThanOrEqual(60);
    });
});
