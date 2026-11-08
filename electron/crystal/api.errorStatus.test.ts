import { describe, expect, it, vi } from 'vitest';

vi.mock('../database-sqlite', () => ({ databaseService: {} }));

import { crystalErrorStatus } from './api';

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
