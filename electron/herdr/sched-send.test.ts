import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { HerdrSendScheduler, parseSchedSendAt, SCHED_SEND_BOOT_DELAY_MS, SCHED_SEND_HOLD_MS, SCHED_SEND_MAX_TRIES, SCHED_SEND_RETRY_MS } from './sched-send';

const T0 = 1_800_000_000_000;

describe('HerdrSendScheduler', () => {
    beforeEach(() => {
        vi.useFakeTimers();
        vi.setSystemTime(T0);
    });
    afterEach(() => vi.useRealTimers());

    it('holds a due send while the agent is busy, then sends it once', async () => {
        let busy = true;
        const sent: string[] = [];
        const s = new HerdrSendScheduler({ send: async (p, t) => sent.push(`${p}:${t}`), hold: () => busy, redecorate: () => {}, file: null });
        const r = s.set('hc:p1', '  run the tests  ', T0 + 10 * 60_000);
        expect(r).toEqual({ send: { text: 'run the tests', at: T0 + 10 * 60_000, created_at: T0 } });
        await vi.advanceTimersByTimeAsync(10 * 60_000);
        expect(sent).toEqual([]);
        expect(s.get('hc:p1')).not.toBeNull();
        await vi.advanceTimersByTimeAsync(SCHED_SEND_HOLD_MS * 3);
        expect(sent).toEqual([]);
        busy = false;
        await vi.advanceTimersByTimeAsync(SCHED_SEND_HOLD_MS);
        expect(sent).toEqual(['hc:p1:run the tests']);
        expect(s.get('hc:p1')).toBeNull();
    });

    it('validates, treats a past time as now, replaces and cancels', async () => {
        const sent: string[] = [];
        const s = new HerdrSendScheduler({ send: async (_p, t) => sent.push(t), hold: () => false, redecorate: () => {}, file: null });
        expect(s.set('hc:p1', '  ', T0)).toHaveProperty('error');
        expect(s.set('hc:p1', 'x', T0 + 31 * 86_400_000)).toHaveProperty('error');
        expect(s.set('hc:p1', '字'.repeat(4001), T0)).toHaveProperty('error');
        expect(s.set('hc:p1', 'first', T0 - 3_600_000)).toEqual({ send: { text: 'first', at: T0, created_at: T0 } });
        s.set('hc:p1', 'second', T0 + 3_600_000);
        s.set('hc:p2', 'third', T0 + 3_600_000);
        expect(s.cancel('hc:p2')).toBe(true);
        expect(s.cancel('hc:p2')).toBe(false);
        await vi.advanceTimersByTimeAsync(3_600_000);
        expect(sent).toEqual(['second']);
    });

    it('a send 30 days out survives setTimeout’s 24.8-day ceiling', async () => {
        const sent: string[] = [];
        const s = new HerdrSendScheduler({ send: async (_p, t) => sent.push(t), hold: () => false, redecorate: () => {}, file: null });
        const at = T0 + 29 * 86_400_000;
        s.set('hc:p1', 'later', at);
        await vi.advanceTimersByTimeAsync(25 * 86_400_000);
        expect(sent).toEqual([]);
        await vi.advanceTimersByTimeAsync(4 * 86_400_000);
        expect(sent).toEqual(['later']);
    });

    it('retries a failed send, then gives up', async () => {
        let tries = 0;
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
        const s = new HerdrSendScheduler({
            send: async () => {
                tries++;
                throw new Error('pane not found');
            },
            hold: () => false,
            redecorate: () => {},
            file: null,
        });
        s.set('hc:p1', 'hello', T0);
        await vi.advanceTimersByTimeAsync(0);
        expect(tries).toBe(1);
        expect(s.get('hc:p1')).not.toBeNull();
        await vi.advanceTimersByTimeAsync(SCHED_SEND_RETRY_MS * (SCHED_SEND_MAX_TRIES + 5));
        expect(tries).toBe(SCHED_SEND_MAX_TRIES);
        expect(s.get('hc:p1')).toBeNull();
        warn.mockRestore();
    });

    it('persists and restores; a send due while Alma was off goes out after boot', async () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-ss-')), 'scheduled-sends.json');
        const a = new HerdrSendScheduler({ send: async () => {}, hold: () => false, redecorate: () => {}, file });
        a.set('hc:due', 'due while off', T0 + 60_000);
        a.set('hc:later', 'later', T0 + 2 * 3_600_000);
        a.stopAll();

        vi.setSystemTime(T0 + 3_600_000);
        const sent: string[] = [];
        const b = new HerdrSendScheduler({ send: async p => sent.push(p), hold: () => false, redecorate: () => {}, file });
        b.load();
        expect(b.get('hc:later')).toEqual({ text: 'later', at: T0 + 2 * 3_600_000, created_at: T0 });
        await vi.advanceTimersByTimeAsync(SCHED_SEND_BOOT_DELAY_MS);
        expect(sent).toEqual(['hc:due']);
        await vi.advanceTimersByTimeAsync(3_600_000);
        expect(sent).toEqual(['hc:due', 'hc:later']);
    });
});

describe('parseSchedSendAt', () => {
    it('reads ms epochs and ISO times', () => {
        expect(parseSchedSendAt(T0)).toBe(T0);
        expect(parseSchedSendAt(String(T0))).toBe(T0);
        expect(parseSchedSendAt('2027-01-01T00:00:00Z')).toBe(Date.parse('2027-01-01T00:00:00Z'));
        expect(parseSchedSendAt(0)).toBeNull();
        expect(parseSchedSendAt('soon')).toBeNull();
        expect(parseSchedSendAt(undefined)).toBeNull();
    });
});
