import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { HerdrMutes } from './mutes';

describe('HerdrMutes', () => {
    it('remembers muted workspaces across restarts', () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-mutes-')), 'sub', 'muted.json');
        const a = new HerdrMutes(file);
        expect(a.has('w1')).toBe(false);
        expect(a.set('w2', true)).toEqual(['w2']);
        expect(a.set('w1', true)).toEqual(['w1', 'w2']);
        a.set('w2', false);
        const b = new HerdrMutes(file);
        expect(b.list()).toEqual(['w1']);
        expect(b.has('w1')).toBe(true);
        expect(b.has(undefined)).toBe(false);
    });

    it('starts empty on a broken file', () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-mutes-')), 'muted.json');
        fs.writeFileSync(file, '{not json');
        expect(new HerdrMutes(file).list()).toEqual([]);
    });
});
