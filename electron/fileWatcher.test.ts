import { describe, expect, it } from 'vitest';
import { shouldIgnore } from './fileWatcher';

describe('file watcher ignore rules', () => {
    it('ignores build and VCS directories by whole segment', () => {
        expect(shouldIgnore('node_modules/x/index.js')).toBe(true);
        expect(shouldIgnore('.git/HEAD')).toBe(true);
        expect(shouldIgnore('src/.cache/a')).toBe(true);
        expect(shouldIgnore('out/main.js')).toBe(true);
        expect(shouldIgnore('packages\\app\\dist\\bundle.js')).toBe(true);
        expect(shouldIgnore('.env')).toBe(true);
    });

    it('does not drop changes whose path merely contains an ignored word', () => {
        // Each of these was silently ignored by the old substring patterns, so a
        // reply's `outputs/report.pdf` pointed at a file the tree never learned about.
        expect(shouldIgnore('outputs/report.pdf')).toBe(false);
        expect(shouldIgnore('src/about/page.tsx')).toBe(false);
        expect(shouldIgnore('src/layout/index.tsx')).toBe(false);
        expect(shouldIgnore('builder/config.ts')).toBe(false);
        expect(shouldIgnore('16.银行对账单[打印]及银行流水/2025年银行对账单（全年12个月合并版）.pdf')).toBe(false);
    });
});
