/**
 * A loop fires unattended and spends money each time it does, so its stopping
 * rules and its clock are tested rather than trusted.
 *
 * The dangerous direction is firing too often, or forever. Every bound below —
 * the minute floor, the seven-day expiry, the iteration ceiling, and skipping a
 * slot while the thread is busy — exists to make a forgotten loop cheap.
 */

import { describe, expect, it } from 'vitest';
import {
    createLoop,
    decideLoopTick,
    describeInterval,
    isLoopActive,
    LOOP_EXPIRY_MS,
    markFired,
    MAX_LOOP_ITERATIONS,
    MIN_INTERVAL_MS,
    DEFAULT_INTERVAL_MS,
    normalizeInterval,
    parseInterval,
    stopLoop,
} from './loop';

describe('parseInterval', () => {
    it('reads a leading token and strips it from the prompt', () => {
        // The interval must not survive into the prompt, or the model is told
        // "5m" every five minutes forever.
        expect(parseInterval('5m check the deploy')).toEqual({ intervalMs: 300_000, prompt: 'check the deploy' });
        expect(parseInterval('30s poll it')).toEqual({ intervalMs: 30_000, prompt: 'poll it' });
    });

    it('reads a trailing clause', () => {
        expect(parseInterval('check the deploy every 2 hours')).toEqual({ intervalMs: 7_200_000, prompt: 'check the deploy' });
        expect(parseInterval('tidy up every day')).toEqual({ intervalMs: 86_400_000, prompt: 'tidy up' });
    });

    it('leaves a prompt with no interval alone', () => {
        expect(parseInterval('check whether CI passed')).toEqual({ intervalMs: null, prompt: 'check whether CI passed' });
    });

    it('reads spelled-out, abbreviated and Chinese intervals (Discord: Lifesign)', () => {
        // Each of these used to read as "no interval", and a loop with none
        // ran at the one-minute floor: a push every minute.
        expect(parseInterval('10 minutes check')).toEqual({ intervalMs: 600_000, prompt: 'check' });
        expect(parseInterval('10min check')).toEqual({ intervalMs: 600_000, prompt: 'check' });
        expect(parseInterval('5mins check')).toEqual({ intervalMs: 300_000, prompt: 'check' });
        expect(parseInterval('every 10m check')).toEqual({ intervalMs: 600_000, prompt: 'check' });
        expect(parseInterval('check every 10 mins')).toEqual({ intervalMs: 600_000, prompt: 'check' });
        expect(parseInterval('每10分钟检查一下邮件')).toEqual({ intervalMs: 600_000, prompt: '检查一下邮件' });
        expect(parseInterval('每隔 2 小时 看下 CI')).toEqual({ intervalMs: 7_200_000, prompt: '看下 CI' });
        expect(parseInterval('10分钟一次，检查部署')).toEqual({ intervalMs: 600_000, prompt: '检查部署' });
        expect(parseInterval('每天整理收件箱')).toEqual({ intervalMs: 86_400_000, prompt: '整理收件箱' });
        expect(parseInterval('检查部署，每10分钟')).toEqual({ intervalMs: 600_000, prompt: '检查部署' });
        expect(parseInterval('检查部署 每2个小时一次。')).toEqual({ intervalMs: 7_200_000, prompt: '检查部署' });
        expect(parseInterval('5mx check').intervalMs).toBeNull();
        expect(parseInterval('check every 2 hourss').intervalMs).toBeNull();
    });

    it('does not mistake a number inside the prompt for an interval', () => {
        expect(parseInterval('review PR 1234').intervalMs).toBeNull();
        expect(parseInterval('summarise the last 5 commits').intervalMs).toBeNull();
    });
});

describe('DEFAULT_INTERVAL_MS', () => {
    it('is ten minutes, not the floor', () => {
        expect(DEFAULT_INTERVAL_MS).toBe(600_000);
    });
});

describe('normalizeInterval', () => {
    it('holds the one-minute floor', () => {
        // Anything faster is a busy-loop against a paid API.
        expect(normalizeInterval(1000)).toBe(MIN_INTERVAL_MS);
        expect(normalizeInterval(0)).toBe(MIN_INTERVAL_MS);
    });

    it('rounds to whole minutes and caps at a day', () => {
        expect(normalizeInterval(90_000)).toBe(120_000);
        expect(normalizeInterval(99 * 86_400_000)).toBe(86_400_000);
    });
});

describe('decideLoopTick', () => {
    const t0 = 1_000_000_000;
    const loop = createLoop('check the deploy', 300_000, t0);

    it('waits until the interval has elapsed', () => {
        const d = decideLoopTick(loop, { now: t0 + 100_000 });
        expect(d.action).toBe('wait');
        if (d.action !== 'wait') throw new Error('unreachable');
        expect(d.msRemaining).toBe(200_000);
    });

    it('fires once due', () => {
        expect(decideLoopTick(loop, { now: t0 + 300_000 }).action).toBe('fire');
    });

    it('skips a slot rather than stacking turns while the thread is busy', () => {
        // Ten missed polls should produce one check, not ten.
        expect(decideLoopTick(loop, { now: t0 + 900_000, busy: true }).action).toBe('wait');
    });

    it('does nothing for a loop that is not running', () => {
        expect(decideLoopTick(null, { now: t0 }).action).toBe('none');
        expect(decideLoopTick(stopLoop(loop, 'user stopped', t0), { now: t0 + 999_999 }).action).toBe('none');
    });

    it('expires after seven days', () => {
        // A forgotten terminal loop dies with the terminal; this one would not.
        const d = decideLoopTick(loop, { now: t0 + LOOP_EXPIRY_MS });
        expect(d.action).toBe('stop');
        if (d.action !== 'stop') throw new Error('unreachable');
        expect(d.reason).toContain('7 days');
    });

    it('stops at the iteration ceiling', () => {
        const busy = { ...loop, iterations: MAX_LOOP_ITERATIONS, lastFiredAt: t0 };
        const d = decideLoopTick(busy, { now: t0 + 999_999 });
        expect(d.action).toBe('stop');
        if (d.action !== 'stop') throw new Error('unreachable');
        expect(d.reason).toContain(String(MAX_LOOP_ITERATIONS));
    });

    it('measures the next fire from the last one, not from the start', () => {
        const fired = markFired(loop, t0 + 300_000);
        expect(decideLoopTick(fired, { now: t0 + 400_000 }).action).toBe('wait');
        expect(decideLoopTick(fired, { now: t0 + 600_000 }).action).toBe('fire');
    });
});

describe('lifecycle', () => {
    it('counts iterations and stops on demand', () => {
        let loop = createLoop('poll', 60_000, 0);
        expect(isLoopActive(loop)).toBe(true);
        loop = markFired(loop, 60_000);
        expect(loop.iterations).toBe(1);
        loop = stopLoop(loop, 'user stopped', 70_000);
        expect(isLoopActive(loop)).toBe(false);
        expect(loop.stoppedReason).toBe('user stopped');
    });

    it('refuses an empty prompt', () => {
        expect(() => createLoop('   ', 60_000)).toThrow();
    });
});

describe('describeInterval', () => {
    it('reads back the way it was typed', () => {
        expect(describeInterval(300_000)).toBe('5m');
        expect(describeInterval(7_200_000)).toBe('2h');
        expect(describeInterval(86_400_000)).toBe('1d');
    });
});
