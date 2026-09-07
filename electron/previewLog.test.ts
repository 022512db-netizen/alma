import { describe, expect, it } from 'vitest';
import { appendPreviewLog } from './previewLog';

describe('appendPreviewLog', () => {
    it('keeps small output intact', () => {
        expect(appendPreviewLog('one\n', 'two\n', 100)).toBe('one\ntwo\n');
    });

    it('retains a bounded tail instead of growing every WebSocket payload forever', () => {
        const value = appendPreviewLog('a'.repeat(80), 'LATEST', 64);
        expect(value.length).toBeLessThanOrEqual(64);
        expect(value).toContain('truncated');
        expect(value.endsWith('LATEST')).toBe(true);
    });
});
