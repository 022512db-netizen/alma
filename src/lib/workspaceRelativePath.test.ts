import { describe, expect, it } from 'vitest';
import { isAbsoluteFilePath, workspaceRelativePath } from './workspaceRelativePath';

describe('workspaceRelativePath', () => {
    it('relativizes POSIX paths inside the workspace, exactly', () => {
        expect(workspaceRelativePath('/Users/a/proj/src/x.ts', '/Users/a/proj')).toBe('src/x.ts');
        expect(workspaceRelativePath('/Users/a/proj/', '/Users/a/proj')).toBe('');
        expect(workspaceRelativePath('/Users/a/project2/x.ts', '/Users/a/proj')).toBeNull();
        expect(workspaceRelativePath('/Users/a/Proj/x.ts', '/Users/a/proj')).toBeNull();
    });

    it('treats a Windows file moved to the project root by the shell as a project file', () => {
        // Move-Item parkour\index.html -> D:\cutcut\index.html, reported with a lowercase drive.
        expect(workspaceRelativePath('d:\\cutcut\\index.html', 'D:\\cutcut')).toBe('index.html');
        expect(workspaceRelativePath('D:/CutCut/parkour/Index.html', 'D:\\cutcut\\')).toBe('parkour/Index.html');
        expect(workspaceRelativePath('D:\\cutcut2\\index.html', 'D:\\cutcut')).toBeNull();
        expect(workspaceRelativePath('\\\\nas\\share\\p\\a.md', '\\\\NAS\\share\\p')).toBe('a.md');
    });

    it('returns null without a workspace or for relative paths', () => {
        expect(workspaceRelativePath('/x/a.md', null)).toBeNull();
        expect(workspaceRelativePath('src/a.md', '/x')).toBeNull();
    });

    it('recognizes absolute paths', () => {
        expect(isAbsoluteFilePath('/a')).toBe(true);
        expect(isAbsoluteFilePath('D:\\a')).toBe(true);
        expect(isAbsoluteFilePath('\\\\nas\\a')).toBe(true);
        expect(isAbsoluteFilePath('src/a')).toBe(false);
    });
});
