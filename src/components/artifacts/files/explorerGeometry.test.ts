import { describe, expect, it } from 'vitest';
import { clampExplorerWidth, EXPLORER_DEFAULT_WIDTH, EXPLORER_MAX_WIDTH, EXPLORER_MIN_WIDTH } from './explorerGeometry';

describe('explorer geometry', () => {
    it('protects the horizontal header from being resized below its content boundary', () => {
        expect(clampExplorerWidth(120)).toBe(EXPLORER_MIN_WIDTH);
        expect(EXPLORER_DEFAULT_WIDTH).toBeGreaterThanOrEqual(EXPLORER_MIN_WIDTH);
    });

    it('preserves widths inside the supported range and caps oversized panels', () => {
        expect(clampExplorerWidth(300)).toBe(300);
        expect(clampExplorerWidth(480)).toBe(EXPLORER_MAX_WIDTH);
    });
});
