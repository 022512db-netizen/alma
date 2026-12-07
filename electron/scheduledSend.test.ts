import { describe, expect, it } from 'vitest';
import { createScheduledSend, decideScheduledSend, MAX_AHEAD_MS, nextCheckDelay, readScheduledSend } from './scheduledSend';

const NOW = 1_800_000_000_000;

describe('scheduled send', () => {
    it('reads a send out of metadata, and nothing out of anything else', () => {
        expect(readScheduledSend({ scheduledSend: { text: '继续', at: NOW, createdAt: NOW - 5 } })).toEqual({ text: '继续', at: NOW, createdAt: NOW - 5 });
        expect(readScheduledSend({ scheduledSend: { text: '继续', at: NOW } })).toEqual({ text: '继续', at: NOW, createdAt: NOW });
        for (const m of [null, undefined, [], 'x', {}, { scheduledSend: null }, { scheduledSend: { text: '', at: NOW } }, { scheduledSend: { text: 'x', at: 'soon' } }]) {
            expect(readScheduledSend(m)).toBeNull();
        }
    });

    it('takes a time as ms epoch or ISO, and a past time as now', () => {
        expect(createScheduledSend({ text: ' 继续 ', at: NOW + 60_000 }, NOW)).toEqual({ send: { text: '继续', at: NOW + 60_000, createdAt: NOW } });
        expect(createScheduledSend({ text: 'go on', at: new Date(NOW + 1000).toISOString() }, NOW)).toEqual({ send: { text: 'go on', at: NOW + 1000, createdAt: NOW } });
        expect(createScheduledSend({ text: 'go on', at: String(NOW + 1000) }, NOW)).toEqual({ send: { text: 'go on', at: NOW + 1000, createdAt: NOW } });
        expect(createScheduledSend({ text: '继续', at: NOW - 3_600_000 }, NOW)).toEqual({ send: { text: '继续', at: NOW, createdAt: NOW } });
    });

    it('refuses no text, no time, and a time too far ahead', () => {
        expect(createScheduledSend({ text: '  ', at: NOW }, NOW)).toEqual({ error: 'text is required' });
        expect(createScheduledSend({ text: 'x' }, NOW)).toHaveProperty('error');
        expect(createScheduledSend({ text: 'x', at: 'tomorrow-ish' }, NOW)).toHaveProperty('error');
        expect(createScheduledSend({ text: 'x', at: NOW + MAX_AHEAD_MS + 1 }, NOW)).toHaveProperty('error');
        expect(createScheduledSend({ text: 'x'.repeat(4001), at: NOW }, NOW)).toHaveProperty('error');
        expect(createScheduledSend(null, NOW)).toHaveProperty('error');
    });

    it('sends when due and idle, holds while the thread is busy', () => {
        const s = { text: '继续', at: NOW, createdAt: NOW - 1 };
        expect(decideScheduledSend(s, NOW - 1, { busy: false })).toBe('wait');
        expect(decideScheduledSend(s, NOW, { busy: false })).toBe('send');
        expect(decideScheduledSend(s, NOW + 5, { busy: true })).toBe('hold');
    });

    it('sleeps until the soonest send, within a second and a minute', () => {
        const s = (at: number) => ({ text: 'x', at, createdAt: 0 });
        expect(nextCheckDelay([], NOW, { holding: false })).toBeNull();
        expect(nextCheckDelay([s(NOW + 10_000), s(NOW + 5_000)], NOW, { holding: false })).toBe(5_000);
        expect(nextCheckDelay([s(NOW + 3_600_000)], NOW, { holding: false })).toBe(60_000);
        expect(nextCheckDelay([s(NOW - 10)], NOW, { holding: false })).toBe(1_000);
        expect(nextCheckDelay([s(NOW + 3_600_000)], NOW, { holding: true })).toBe(3_000);
    });
});
