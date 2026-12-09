import fs from 'fs';
import os from 'os';
import path from 'path';
import { describe, expect, it } from 'vitest';
import { HerdrCustomIcons } from './custom-icons';
import { wholeImage } from './project-icon';

// A 2x1 red PNG.
const PNG = 'iVBORw0KGgoAAAANSUhEUgAAAAIAAAABCAYAAAD0In+KAAAADklEQVR4nGP4z8DwH4QBEfcD/ePF9e8AAAAASUVORK5CYII=';

describe('HerdrCustomIcons', () => {
    it('keeps a chosen picture as a square PNG across restarts, and forgets it', async () => {
        const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'custom-icons-')), 'icons.json');
        const icons = new HerdrCustomIcons(file);
        const url = await icons.set('w1', `data:image/png;base64,${PNG}`);
        expect(url).toMatch(/^data:image\/png;base64,/);
        expect(new HerdrCustomIcons(file).all()).toEqual({ w1: url });
        const square = '<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="#08f"/></svg>';
        const svg = await icons.set('w2', `data:image/svg+xml,${encodeURIComponent(square)}`);
        expect(svg).toMatch(/^data:image\/png;base64,/);
        expect(await icons.set('w1', null)).toBeNull();
        expect(Object.keys(new HerdrCustomIcons(file).all())).toEqual(['w2']);
    });

    it('turns away what is no picture', async () => {
        const icons = new HerdrCustomIcons(path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'custom-icons-')), 'icons.json'));
        await expect(icons.set('w', 'hello')).rejects.toThrow();
        await expect(icons.set('w', 'data:image/png;base64,AAAA')).rejects.toThrow();
        // A cut-off PNG: canvas's loadImage crashes the process on it.
        const png = Buffer.from(PNG, 'base64');
        await expect(icons.set('w', `data:image/png;base64,${png.subarray(0, 36).toString('base64')}`)).rejects.toThrow();
        await expect(icons.set('w', `data:image/jpeg;base64,${Buffer.from([0xff, 0xd8, 0xff, 0xe0, 0, 16]).toString('base64')}`)).rejects.toThrow();
        expect(icons.all()).toEqual({});
    });

    it('survives a whole PNG with broken pixels', async () => {
        const png = Buffer.from(PNG, 'base64');
        const idat = png.indexOf('IDAT') - 4;
        const len = png.readUInt32BE(idat);
        const bad = Buffer.from(png);
        bad.fill(0xa5, idat + 8, idat + 8 + len);
        const icons = new HerdrCustomIcons(path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'custom-icons-')), 'icons.json'));
        const got = await icons.set('w', `data:image/png;base64,${bad.toString('base64')}`).catch(() => 'refused');
        expect(typeof got).toBe('string');
    }, 10_000);
});

describe('wholeImage', () => {
    it('knows a whole picture from a cut-off one', () => {
        const png = Buffer.from(PNG, 'base64');
        expect(wholeImage(png)).toBe(true);
        for (let n = 0; n < png.length; n++) expect(wholeImage(png.subarray(0, n))).toBe(false);
        expect(wholeImage(Buffer.from('<?xml version="1.0"?>\n<svg\nxmlns="http://www.w3.org/2000/svg"/>'))).toBe(true);
        expect(wholeImage(Buffer.from('hello'))).toBe(false);
    });
});
