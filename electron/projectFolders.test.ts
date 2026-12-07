import path from 'node:path';
import { describe, expect, it, vi } from 'vitest';

vi.mock('./database-sqlite', () => ({ databaseService: {} }));

import { normalizeAdditionalPaths, parseAdditionalPaths, renderProjectFolders } from './projectFolders';
import { quickLocalAnalysis } from './tools/bash-analyzer';

const isDir = (p: string) => !p.includes('missing');
const home = path.resolve('/home/u');
const main = path.resolve('/work/app');

describe('parseAdditionalPaths', () => {
    it('reads a JSON string array, dropping repeats and junk', () => {
        expect(parseAdditionalPaths('["/a","/b","/a",3,""]')).toEqual(['/a', '/b']);
    });
    it('is empty for null, bad JSON or a non-array', () => {
        expect(parseAdditionalPaths(null)).toEqual([]);
        expect(parseAdditionalPaths('{')).toEqual([]);
        expect(parseAdditionalPaths('{"a":1}')).toEqual([]);
    });
});

describe('normalizeAdditionalPaths', () => {
    it('expands ~, drops the main folder, blanks and repeats', () => {
        const out = normalizeAdditionalPaths(['~/lib', ' ', main, path.resolve('/work/api'), path.resolve('/work/api/')], main, { home, isDir });
        expect(out).toEqual({ paths: [path.join(home, 'lib'), path.resolve('/work/api')] });
    });
    it('refuses a relative path, a missing folder and a non-array', () => {
        expect(normalizeAdditionalPaths(['lib'], main, { home, isDir })).toHaveProperty('error');
        expect(normalizeAdditionalPaths([path.resolve('/missing')], main, { home, isDir })).toHaveProperty('error');
        expect(normalizeAdditionalPaths('/a', main, { home, isDir })).toHaveProperty('error');
    });
    it("checks only the form of a remote project's folders", () => {
        expect(normalizeAdditionalPaths(['/srv/missing/', '/srv/app'], '/srv/app', { remote: true, isDir })).toEqual({ paths: ['/srv/missing'] });
        expect(normalizeAdditionalPaths(['srv'], '/srv/app', { remote: true, isDir })).toHaveProperty('error');
    });
});

describe('renderProjectFolders', () => {
    it('is empty without additional folders', () => {
        expect(renderProjectFolders('/work/app', [])).toBe('');
    });
    it('names the main folder and every additional one', () => {
        const text = renderProjectFolders('/work/app', ['/work/api', '/work/docs']);
        expect(text.startsWith('<project_folders>\n')).toBe(true);
        expect(text).toContain('Working directory (main folder): /work/app');
        expect(text).toContain('- /work/api\n- /work/docs');
        expect(text.endsWith('</project_folders>')).toBe(true);
    });
});

describe('Bash writes into an additional folder', () => {
    it('are allowed like writes in the working directory', () => {
        const extra = path.resolve('/work/api');
        const cmd = `echo hi > ${path.join(extra, 'notes.txt')}`;
        expect(quickLocalAnalysis(cmd, main)?.needsPermission ?? true).toBe(true);
        expect(quickLocalAnalysis(cmd, main, [extra])?.needsPermission).toBe(false);
    });
});
