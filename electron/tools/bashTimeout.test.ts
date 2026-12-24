import { describe, expect, it } from 'vitest';
import { bashTimeoutMs } from './bash';

// The same values as Go's TestNativeBashTimeoutInSeconds.
describe('bashTimeoutMs', () => {
    it.each([
        [1, 1_000],
        [60, 60_000],
        [600, 600_000],
        [601, 601],
        [120_000, 120_000],
    ])('%d is %d ms', (timeout, ms) => expect(bashTimeoutMs(timeout)).toBe(ms));
});
