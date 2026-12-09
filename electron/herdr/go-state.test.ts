import { afterEach, describe, expect, it, vi } from 'vitest';
import { herdrAvailable, herdrWorkingAgents, setGoHerdrState } from './index';

// G144: with herdr on the Go server no service runs here; the readers that
// answer at once read what Go last said.
describe('setGoHerdrState', () => {
    afterEach(() => {
        setGoHerdrState(null);
        vi.useRealTimers();
    });

    it("reads Go's state, asked every five seconds", async () => {
        vi.useFakeTimers();
        expect(herdrAvailable()).toBe(false);
        expect(herdrWorkingAgents()).toBe(0);
        let answer: unknown = { available: true, working: 2 };
        const ask = vi.fn(async () => answer);
        setGoHerdrState(ask);
        expect(ask).toHaveBeenCalledTimes(1);
        // Before Go's first answer: not available, none at work.
        expect(herdrAvailable()).toBe(false);
        await vi.advanceTimersByTimeAsync(0);
        expect(herdrAvailable()).toBe(true);
        expect(herdrWorkingAgents()).toBe(2);
        expect(ask).toHaveBeenCalledTimes(1);

        answer = { available: false, working: 0 };
        await vi.advanceTimersByTimeAsync(5_000);
        expect(ask).toHaveBeenCalledTimes(2);
        expect(herdrAvailable()).toBe(false);
        expect(herdrWorkingAgents()).toBe(0);

        // An answer that isn't the state, or no answer: the last one stays.
        answer = 'x';
        await vi.advanceTimersByTimeAsync(5_000);
        ask.mockRejectedValueOnce(new Error('Go bridge: HTTP 500'));
        await vi.advanceTimersByTimeAsync(5_000);
        expect(ask).toHaveBeenCalledTimes(4);
        // The copy is now old: the read gives it and asks again.
        expect(herdrWorkingAgents()).toBe(0);
        expect(ask).toHaveBeenCalledTimes(5);
        answer = { available: true, working: 1 };
        await vi.advanceTimersByTimeAsync(5_000);
        expect(herdrWorkingAgents()).toBe(1);

        // Stopped: no more asks, nothing read.
        setGoHerdrState(null);
        await vi.advanceTimersByTimeAsync(20_000);
        expect(ask).toHaveBeenCalledTimes(6);
        expect(herdrAvailable()).toBe(false);
        expect(herdrWorkingAgents()).toBe(0);
    });

    it('asks again when a read finds its copy old, one ask at a time', async () => {
        vi.useFakeTimers();
        let release: (v: unknown) => void = () => {};
        const ask = vi.fn(() => new Promise<unknown>(r => (release = r)));
        setGoHerdrState(ask);
        // Still asking: neither the timer nor a read asks again.
        await vi.advanceTimersByTimeAsync(12_000);
        expect(herdrAvailable()).toBe(false);
        expect(ask).toHaveBeenCalledTimes(1);
        release({ available: true, working: 0 });
        await vi.advanceTimersByTimeAsync(0);
        expect(herdrAvailable()).toBe(true);
        expect(ask).toHaveBeenCalledTimes(1);
        // Old (the clock moved past the timer): a read asks.
        vi.setSystemTime(Date.now() + 6_000);
        expect(herdrAvailable()).toBe(true);
        expect(ask).toHaveBeenCalledTimes(2);
    });
});
