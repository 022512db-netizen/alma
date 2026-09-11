import { describe, expect, it } from 'vitest';
import { MODEL_OUTPUT_BUDGET, bufferOverflowNotice, clipOutputForModel } from './outputBudget';

describe('clipOutputForModel', () => {
    it('hands output that fits through untouched and calls it complete', () => {
        const text = 'ok\n'.repeat(100);
        const result = clipOutputForModel(text);
        expect(result.text).toBe(text);
        expect(result.elided).toBe(0);
    });

    it('keeps both ends of an oversized log', () => {
        const lines = Array.from({ length: 200_000 }, (_, i) => `line ${i}`);
        const text = lines.join('\n');
        const result = clipOutputForModel(text);

        expect(result.elided).toBeGreaterThan(0);
        // The command's own echo and the first error live at the top; the
        // verdict lives at the bottom. Both survive.
        expect(result.text.startsWith('line 0\n')).toBe(true);
        expect(result.text.endsWith('line 199999')).toBe(true);
        expect(result.text).not.toContain('line 100000\n');
    });

    it('bounds what the model reads, not merely what the shell kept', () => {
        // 200k chars is exactly what one background stream may hold, and what
        // BashOutput used to return in full -- ~50k tokens from a single call.
        const result = clipOutputForModel('x'.repeat(200_000));
        expect(result.text.length).toBeLessThan(MODEL_OUTPUT_BUDGET + 500);
    });

    it('says how much is missing and what to do about it', () => {
        const result = clipOutputForModel('y'.repeat(100_000));
        expect(result.text).toContain('elided from the middle');
        expect(result.text).toContain(String(result.elided));
        expect(result.text).toMatch(/grep|head|tail/);
    });

    it('never silently drops anything: elided is zero exactly when nothing was cut', () => {
        const exact = 'z'.repeat(MODEL_OUTPUT_BUDGET);
        expect(clipOutputForModel(exact).elided).toBe(0);
        expect(clipOutputForModel(exact + 'z').elided).toBeGreaterThan(0);
    });

    it('honours a caller-supplied budget', () => {
        const result = clipOutputForModel('q'.repeat(5_000), 1_000);
        expect(result.elided).toBe(4_000);
        expect(result.text).toContain('q'.repeat(300));
    });
});

describe('bufferOverflowNotice', () => {
    it('distinguishes the unrecoverable head loss from a clip', () => {
        const notice = bufferOverflowNotice('stdout', 200_000);
        expect(notice).toContain('200000');
        expect(notice).toContain('stdout');
        expect(notice).toContain('cannot be recovered');
        // The remedy differs from the clip's: re-running with a filter would
        // not bring back output the shell already threw away.
        expect(notice).toContain('redirecting output to a file');
    });
});
