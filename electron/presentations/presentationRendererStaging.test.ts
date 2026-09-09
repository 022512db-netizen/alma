import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { copyMacAppBundle } from '../../scripts/download-presentation-renderer';

const temporaryRoots: string[] = [];

afterEach(() => {
    for (const root of temporaryRoots.splice(0)) fs.rmSync(root, { recursive: true, force: true });
});

describe('copyMacAppBundle', () => {
    it('preserves relative links instead of resolving them into the temporary DMG mount', () => {
        const root = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-libreoffice-copy-'));
        temporaryRoots.push(root);
        const appPath = path.join(root, 'mount', 'LibreOffice.app');
        const macOSDir = path.join(appPath, 'Contents', 'MacOS');
        const resourcesDir = path.join(appPath, 'Contents', 'Resources');
        fs.mkdirSync(macOSDir, { recursive: true });
        fs.mkdirSync(resourcesDir, { recursive: true });
        fs.writeFileSync(path.join(resourcesDir, 'senddoc'), '#!/bin/sh\n');
        fs.symlinkSync('../Resources/senddoc', path.join(macOSDir, 'senddoc'));

        const outputDir = path.join(root, 'staged');
        copyMacAppBundle(appPath, outputDir);

        const copiedLink = path.join(outputDir, 'LibreOffice.app', 'Contents', 'MacOS', 'senddoc');
        expect(fs.lstatSync(copiedLink).isSymbolicLink()).toBe(true);
        expect(fs.readlinkSync(copiedLink)).toBe('../Resources/senddoc');
        expect(fs.readFileSync(copiedLink, 'utf8')).toBe('#!/bin/sh\n');
    });
});
