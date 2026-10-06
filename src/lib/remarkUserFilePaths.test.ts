import { describe, expect, it } from 'vitest';
import { splitAbsoluteFilePaths } from './remarkUserFilePaths';

const paths = (s: string) =>
    splitAbsoluteFilePaths(s)
        .filter(p => p.path)
        .map(p => p.path);

describe('splitAbsoluteFilePaths', () => {
    it('finds a Windows path outside any project, CJK names included', () => {
        expect(paths('读读 C:\\Users\\deent\\OneDrive\\Documents\\书籍\\陈寅恪的最后二十年.pdf')).toEqual([
            'C:\\Users\\deent\\OneDrive\\Documents\\书籍\\陈寅恪的最后二十年.pdf',
        ]);
    });
    it('finds POSIX paths and drops trailing sentence punctuation', () => {
        expect(paths('看下 /Users/me/books/a.epub。还有 /tmp/x/report.md, 谢谢')).toEqual(['/Users/me/books/a.epub', '/tmp/x/report.md']);
    });
    it('leaves URLs, API routes and prose slashes alone', () => {
        expect(paths('https://example.com/a/b.pdf and/or /api/users and 1/2.5')).toEqual([]);
    });
    it('keeps the surrounding text intact', () => {
        const parts = splitAbsoluteFilePaths('open /a/b/c.txt now');
        expect(parts.map(p => p.text).join('')).toBe('open /a/b/c.txt now');
    });
});
