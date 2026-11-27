import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { app } from './electron-shim';

describe('headless app.getPath', () => {
    const saved = process.env.ALMA_DATA_DIR;
    afterEach(() => {
        if (saved === undefined) delete process.env.ALMA_DATA_DIR;
        else process.env.ALMA_DATA_DIR = saved;
    });

    it('keeps logs in userData/logs, the folder the app opens', () => {
        process.env.ALMA_DATA_DIR = path.join('/data', 'alma');
        expect(app.getPath('logs')).toBe(path.join('/data', 'alma', 'logs'));
    });
});
