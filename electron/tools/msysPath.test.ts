import { describe, expect, it } from 'vitest';
import { msysPathToWindows } from './utils';

// Margma (Windows, Git Bash): a subagent's first Read after `pwd` failed with
// "File does not exist." because `/d/Programs/x` resolved to `<cwd drive>:\d\Programs\x`.
describe('msysPathToWindows', () => {
    it('turns a Git Bash drive path into the native spelling on win32', () => {
        expect(msysPathToWindows('/d/Programs/Alma/src/index.ts', 'win32')).toBe('D:\\Programs\\Alma\\src\\index.ts');
        expect(msysPathToWindows('/c/Users/me', 'win32')).toBe('C:\\Users\\me');
        expect(msysPathToWindows('/c', 'win32')).toBe('C:\\');
    });

    it('leaves everything that is not a drive path alone', () => {
        expect(msysPathToWindows('/dev/null', 'win32')).toBe('/dev/null');
        expect(msysPathToWindows('/tmp/x', 'win32')).toBe('/tmp/x');
        expect(msysPathToWindows('D:\\already\\native', 'win32')).toBe('D:\\already\\native');
        expect(msysPathToWindows('src/index.ts', 'win32')).toBe('src/index.ts');
        expect(msysPathToWindows('', 'win32')).toBe('');
    });

    it('is a no-op off Windows, where /d/... is a real POSIX directory', () => {
        expect(msysPathToWindows('/d/Programs/x', 'darwin')).toBe('/d/Programs/x');
        expect(msysPathToWindows('/c/Users/me', 'linux')).toBe('/c/Users/me');
    });
});
