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
        expect(a.set('w2', true).workspaces).toEqual(['w2']);
        expect(a.set('w1', true).workspaces).toEqual(['w1', 'w2']);
        a.set('w2', false);
        const b = new HerdrMutes(file);
        expect(b.list()).toEqual({ workspaces: ['w1'], tabs: [] });
        expect(b.has('w1')).toBe(true);
        expect(b.has(undefined)).toBe(false);
    });

    it('starts empty on a broken file', () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-mutes-')), 'muted.json');
        fs.writeFileSync(file, '{not json');
        expect(new HerdrMutes(file).list()).toEqual({ workspaces: [], tabs: [] });
    });

    it('mutes a tab on its own, and a tab in a muted workspace', () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-mutes-')), 'muted.json');
        const a = new HerdrMutes(file);
        expect(a.setTab('t1', true)).toEqual({ workspaces: [], tabs: ['t1'] });
        expect(a.has('w1', 't1')).toBe(true);
        expect(a.has('w1', 't2')).toBe(false);
        a.set('w1', true);
        expect(a.has('w1', 't2')).toBe(true);
        expect(new HerdrMutes(file).list()).toEqual({ workspaces: ['w1'], tabs: ['t1'] });
        a.setTab('t1', false);
        expect(a.has('w2', 't1')).toBe(false);
    });

    it('reads the older file, workspaces alone', () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-mutes-')), 'muted.json');
        fs.writeFileSync(file, JSON.stringify(['w1']));
        expect(new HerdrMutes(file).list()).toEqual({ workspaces: ['w1'], tabs: [] });
    });

    it('takes the list the Go server wrote (B77)', () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'herdr-mutes-')), 'muted.json');
        const a = new HerdrMutes(file);
        a.set('w1', true);
        a.replace({ workspaces: ['w2'], tabs: ['t9'] });
        expect(a.has('w1')).toBe(false);
        expect(a.has('w2')).toBe(true);
        expect(a.has('w3', 't9')).toBe(true);
        expect(a.list()).toEqual({ workspaces: ['w2'], tabs: ['t9'] });
    });
});
