import fs from 'fs';
import os from 'os';
import path from 'path';
import { afterAll, describe, expect, it } from 'vitest';
import { paneFilePath } from './files';

const base = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-files-')));
const root = path.join(base, 'project');
fs.mkdirSync(path.join(root, 'src'), { recursive: true });
fs.writeFileSync(path.join(root, 'src', 'a.ts'), 'a');
fs.writeFileSync(path.join(base, 'secret.txt'), 's');
fs.symlinkSync(path.join(base, 'secret.txt'), path.join(root, 'out-link'));
fs.symlinkSync(path.join(root, 'src', 'a.ts'), path.join(root, 'in-link'));
fs.mkdirSync(path.join(base, 'project-other'));

afterAll(() => fs.rmSync(base, { recursive: true, force: true }));

describe('paneFilePath', () => {
    it('finds files and folders inside the root', () => {
        expect(paneFilePath(root, '')).toBe(root);
        expect(paneFilePath(root, 'src')).toBe(path.join(root, 'src'));
        expect(paneFilePath(root, 'src/a.ts')).toBe(path.join(root, 'src', 'a.ts'));
        expect(paneFilePath(root, 'in-link')).toBe(path.join(root, 'src', 'a.ts'));
    });

    it('reads a leading slash as relative to the root', () => {
        expect(paneFilePath(root, '/src/a.ts')).toBe(path.join(root, 'src', 'a.ts'));
        expect(paneFilePath(root, path.join(base, 'secret.txt'))).toBeNull();
    });

    it('refuses what leads out', () => {
        expect(paneFilePath(root, '../secret.txt')).toBeNull();
        expect(paneFilePath(root, 'src/../../secret.txt')).toBeNull();
        expect(paneFilePath(root, 'out-link')).toBeNull();
        expect(paneFilePath(root, '../project-other')).toBeNull();
    });

    it('returns null for what is not there', () => {
        expect(paneFilePath(root, 'missing.txt')).toBeNull();
        expect(paneFilePath(path.join(base, 'gone'), '')).toBeNull();
    });
});
