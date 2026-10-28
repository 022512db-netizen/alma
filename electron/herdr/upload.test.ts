import { describe, expect, it } from 'vitest';
import { uploadName } from './index';

describe('uploadName', () => {
    it('keeps a plain name', () => {
        expect(uploadName('report 2026.pdf')).toBe('report 2026.pdf');
        expect(uploadName('笔记.md')).toBe('笔记.md');
    });

    it('drops folders and leading dots', () => {
        expect(uploadName('../../etc/passwd')).toBe('passwd');
        expect(uploadName('a\\b\\c.txt')).toBe('c.txt');
        expect(uploadName('.env')).toBe('env');
        expect(uploadName('..')).toBeUndefined();
    });

    it('refuses what is not a name', () => {
        expect(uploadName(undefined)).toBeUndefined();
        expect(uploadName(['a.txt'])).toBeUndefined();
        expect(uploadName('   ')).toBeUndefined();
    });
});
