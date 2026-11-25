import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import {
    installedRendererCandidates,
    isRendererTreeComplete,
    msiAdministrativeInstallArgs,
    presentationRendererArtifact,
    rendererVersionStamp,
    pathRendererCandidates,
    systemRendererCandidates,
} from './rendererArtifacts';

const temporaryRoots: string[] = [];

function temporaryRoot(): string {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-renderer-artifacts-'));
    temporaryRoots.push(root);
    return root;
}

afterEach(() => {
    for (const root of temporaryRoots.splice(0)) fs.rmSync(root, { recursive: true, force: true });
});

describe('renderer install tree completeness', () => {
    const artifact = presentationRendererArtifact('win32', 'x64');

    function stageTree(root: string, stamp: string | null): void {
        const executable = path.join(root, artifact.executablePath);
        fs.mkdirSync(path.dirname(executable), { recursive: true });
        fs.writeFileSync(executable, 'soffice');
        if (stamp !== null) fs.writeFileSync(path.join(root, '.version'), stamp);
    }

    it('accepts a tree whose executable and release stamp both match', () => {
        const root = temporaryRoot();
        stageTree(root, rendererVersionStamp(artifact));
        expect(isRendererTreeComplete(root, artifact)).toBe(true);
    });

    it('rejects an interrupted extraction that has the executable but no stamp', () => {
        // The stamp is written last on purpose: a half-extracted LibreOffice has
        // soffice.exe long before it has its shared libraries, and using it
        // would fail at render time with an unexplainable crash instead of
        // re-downloading.
        const root = temporaryRoot();
        stageTree(root, null);
        expect(isRendererTreeComplete(root, artifact)).toBe(false);
    });

    it('rejects a tree staged from a different release', () => {
        const root = temporaryRoot();
        stageTree(root, '26.2.5\ndeadbeef\n');
        expect(isRendererTreeComplete(root, artifact)).toBe(false);
    });

    it('rejects a stamped tree whose executable is missing', () => {
        const root = temporaryRoot();
        fs.writeFileSync(path.join(root, '.version'), rendererVersionStamp(artifact));
        expect(isRendererTreeComplete(root, artifact)).toBe(false);
    });
});

describe('renderer locations', () => {
    it('keeps every managed install under <root>/<platform>-<arch>', () => {
        const candidates = installedRendererCandidates('/data/Alma/libreoffice', 'darwin', 'arm64');
        expect(candidates.every(candidate => candidate.startsWith('/data/Alma/libreoffice/darwin-arm64/'))).toBe(true);
        // macOS ships LibreOffice as an .app bundle, but an extracted tree can
        // also expose program/soffice — both layouts must be searched.
        expect(candidates).toEqual([
            '/data/Alma/libreoffice/darwin-arm64/LibreOffice.app/Contents/MacOS/soffice',
            '/data/Alma/libreoffice/darwin-arm64/program/soffice',
        ]);
    });

    it('looks for an already-installed LibreOffice before downloading one', () => {
        expect(systemRendererCandidates('darwin', { HOME: '/Users/me' })).toContain('/Applications/LibreOffice.app/Contents/MacOS/soffice');
        expect(systemRendererCandidates('win32', { ProgramFiles: 'D:\\Apps' })).toContain('D:\\Apps\\LibreOffice\\program\\soffice.exe');
        expect(systemRendererCandidates('linux', {})).toContain('/usr/bin/soffice');
        expect(systemRendererCandidates('linux', {})).toContain('/usr/lib64/libreoffice/program/soffice');
        expect(systemRendererCandidates('darwin', {})).toContain('/opt/homebrew/bin/soffice');
        expect(systemRendererCandidates('win32', { USERPROFILE: 'C:\\Users\\ada' })).toContain(
            'C:\\Users\\ada\\scoop\\apps\\libreoffice\\current\\LibreOffice\\program\\soffice.exe'
        );
    });

    it('finds soffice on PATH after the fixed locations', () => {
        const linux = systemRendererCandidates('linux', { PATH: '/home/ada/bin:/usr/bin' });
        expect(linux).toContain('/home/ada/bin/soffice');
        expect(linux).toContain('/home/ada/bin/libreoffice');
        expect(linux.indexOf('/usr/bin/soffice')).toBeLessThan(linux.indexOf('/home/ada/bin/soffice'));
        expect(linux.filter(candidate => candidate === '/usr/bin/soffice')).toHaveLength(1);
        expect(pathRendererCandidates('win32', { Path: 'C:\\Tools;"D:\\Libre Office\\program"' })).toEqual([
            'C:\\Tools\\soffice.exe',
            'D:\\Libre Office\\program\\soffice.exe',
        ]);
    });
});

describe('msiexec administrative install arguments', () => {
    it('quotes the package and the TARGETDIR value individually', () => {
        // Windows Installer requires PROPERTY="value with space"; quoting the
        // whole token ("TARGETDIR=...") silently extracts nothing, which is what
        // a username containing a space would have produced.
        expect(msiAdministrativeInstallArgs('C:\\Users\\Ada Lovelace\\LibreOffice.msi', 'C:\\Users\\Ada Lovelace\\out')).toEqual([
            '/a',
            '"C:\\Users\\Ada Lovelace\\LibreOffice.msi"',
            '/qn',
            'TARGETDIR="C:\\Users\\Ada Lovelace\\out"',
        ]);
    });
});
