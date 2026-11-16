import { describe, expect, it } from 'vitest';
import { unquoteTitle } from './title-quotes';

describe('unquoteTitle', () => {
    it('drops quotes around the whole title', () => {
        expect(unquoteTitle('"Fix sidebar flicker"')).toBe('Fix sidebar flicker');
        expect(unquoteTitle("'Fix sidebar flicker'")).toBe('Fix sidebar flicker');
        expect(unquoteTitle('“修复侧边栏闪烁”')).toBe('修复侧边栏闪烁');
        expect(unquoteTitle('  "Padded"  ')).toBe('Padded');
    });
    it('keeps a quoted term inside the title', () => {
        expect(unquoteTitle('Fix "reset" broadcast')).toBe('Fix "reset" broadcast');
        expect(unquoteTitle('Rename to "Done"')).toBe('Rename to "Done"');
        expect(unquoteTitle('"Done" vs "Settled"')).toBe('"Done" vs "Settled"');
        expect(unquoteTitle("Fix the users'")).toBe("Fix the users'");
        expect(unquoteTitle("'Til tomorrow")).toBe("'Til tomorrow");
    });
});
