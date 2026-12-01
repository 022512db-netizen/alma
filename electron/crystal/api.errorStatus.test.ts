import { describe, expect, it, vi } from 'vitest';

vi.mock('../database-sqlite', () => ({ databaseService: {} }));

import { crystalErrorStatus, recordedAt, timeSpan } from './api';

describe('crystalErrorStatus', () => {
    it('maps client mistakes to 4xx', () => {
        expect(crystalErrorStatus(new Error('crystal not found'))).toBe(404);
        for (const m of ['invalid slot', 'only seeds occupy slots', 'unknown crystal type', 'field not in this type checklist']) {
            expect(crystalErrorStatus(new Error(m))).toBe(400);
        }
        expect(crystalErrorStatus(Object.assign(new Error('slots_full'), { code: 'slots_full' }))).toBe(409);
        expect(crystalErrorStatus(Object.assign(new Error('checklist incomplete'), { code: 'not_ready' }))).toBe(409);
    });

    it('keeps everything else a 500', () => {
        expect(crystalErrorStatus(new Error('SQLITE_BUSY'))).toBe(500);
        expect(crystalErrorStatus('boom')).toBe(500);
    });
});

// An entity's 时间 is drawn from when its materials were said or written
// when the clerk leaves it empty (Discord: tangcuyu).
describe('prefill time', () => {
    it('tags each material with its local time and spans their days', () => {
        const at = (d: Date) => d.toISOString();
        const a = new Date(2026, 10, 28, 9, 5);
        const b = new Date(2026, 11, 1, 14, 3);
        expect(recordedAt(at(b))).toBe('（记录于 2026-12-01 14:03）');
        expect(recordedAt('')).toBe('');
        expect(timeSpan([{ at: at(b) }])).toBe('2026-12-01');
        expect(timeSpan([{ at: at(b) }, { at: at(a) }, { at: 'bad' }])).toBe('2026-11-28 至 2026-12-01');
        expect(timeSpan([{ at: '' }])).toBe('');
    });
});
