import { afterEach, describe, expect, it } from 'vitest';
import * as path from 'node:path';
import { clearShellCache, configureWindowsShellPreference, getInteractiveShell, getShellInfo, getWindowsPowerShellPath, isPwsh } from './shellDetector';

// Windows path semantics on any host: the resolver joins with the host's
// `path`, so the fixtures are built the same way and compared by string.
// PATH entries are kept drive-less because on POSIX hosts `path.delimiter`
// is ':' and a `C:` drive prefix would be split as a separator.
const j = (...parts: string[]) => path.join(...parts);
const existsIn = (files: string[]) => (file: string) => files.includes(file);

describe('getWindowsPowerShellPath', () => {
    it('falls back to Windows PowerShell 5.1 when pwsh is installed nowhere', () => {
        expect(getWindowsPowerShellPath({ PATH: j('Windows', 'System32') }, () => false)).toBe('powershell.exe');
    });

    it('prefers pwsh.exe found on PATH over every default install location', () => {
        const onPath = j('tools', 'pwsh', 'pwsh.exe');
        const msi = j('C:', 'Program Files', 'PowerShell', '7', 'pwsh.exe');
        const env = { PATH: [j('Windows', 'System32'), j('tools', 'pwsh')].join(path.delimiter), ProgramFiles: j('C:', 'Program Files') };
        expect(getWindowsPowerShellPath(env, existsIn([onPath, msi]))).toBe(onPath);
    });

    it('finds the MSI/winget install when pwsh is not on PATH', () => {
        const msi = j('C:', 'Program Files', 'PowerShell', '7', 'pwsh.exe');
        const env = { PATH: j('Windows', 'System32'), ProgramFiles: j('C:', 'Program Files') };
        expect(getWindowsPowerShellPath(env, existsIn([msi]))).toBe(msi);
    });

    it('finds the Store/MSIX alias under LOCALAPPDATA\\Microsoft\\WindowsApps', () => {
        const store = j('C:', 'Users', 'u', 'AppData', 'Local', 'Microsoft', 'WindowsApps', 'pwsh.exe');
        const env = { PATH: '', LOCALAPPDATA: j('C:', 'Users', 'u', 'AppData', 'Local') };
        expect(getWindowsPowerShellPath(env, existsIn([store]))).toBe(store);
    });

    it('never picks powershell.exe from PATH as a pwsh hit', () => {
        const legacy = j('Windows', 'System32', 'WindowsPowerShell', 'v1.0', 'powershell.exe');
        const env = { PATH: path.dirname(legacy) };
        expect(getWindowsPowerShellPath(env, existsIn([legacy]))).toBe('powershell.exe');
    });
});

describe('isPwsh', () => {
    it('recognises pwsh by basename regardless of case or location', () => {
        expect(isPwsh(j('C:', 'Program Files', 'PowerShell', '7', 'pwsh.exe'))).toBe(true);
        expect(isPwsh('PWSH.EXE')).toBe(true);
        expect(isPwsh('powershell.exe')).toBe(false);
        expect(isPwsh(j('C:', 'Program Files', 'Git', 'bin', 'bash.exe'))).toBe(false);
    });
});

describe('Windows shell preference', () => {
    const realPlatform = process.platform;
    afterEach(() => {
        Object.defineProperty(process, 'platform', { value: realPlatform });
        configureWindowsShellPreference('auto');
        clearShellCache();
    });

    it('the built-in terminal uses the same shell as tool commands', () => {
        Object.defineProperty(process, 'platform', { value: 'win32' });
        configureWindowsShellPreference('powershell');
        expect(getShellInfo().type).toBe('powershell');
        expect(getInteractiveShell()).toBe(getShellInfo().path);
    });

    it('PowerShell loads the user profile, as Git Bash runs as a login shell', () => {
        Object.defineProperty(process, 'platform', { value: 'win32' });
        configureWindowsShellPreference('powershell');
        expect(getShellInfo().args).toEqual(['-Command']);
    });
});
