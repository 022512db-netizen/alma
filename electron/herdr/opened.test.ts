import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { forgetOpened, markOpened, readOpened } from './opened';

describe('opened workspaces', () => {
    it('remembers each id once, latest last, and forgets one', () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-opened-')), 'herdr', 'opened-workspaces.json');
        expect(readOpened(file)).toEqual([]);
        markOpened(file, 'w1');
        markOpened(file, 'w2');
        markOpened(file, 'w1');
        expect(readOpened(file)).toEqual(['w2', 'w1']);
        forgetOpened(file, 'w2');
        expect(readOpened(file)).toEqual(['w1']);
        fs.writeFileSync(file, '{"not":"a list"}');
        expect(readOpened(file)).toEqual([]);
    });

    it('keeps the newest 200', () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-opened-')), 'opened-workspaces.json');
        for (let i = 0; i < 205; i++) markOpened(file, `w${i}`);
        const ids = readOpened(file);
        expect(ids).toHaveLength(200);
        expect(ids[0]).toBe('w5');
        expect(ids.at(-1)).toBe('w204');
    });
});
