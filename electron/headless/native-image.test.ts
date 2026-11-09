import zlib from 'node:zlib';
import { describe, expect, it } from 'vitest';
import { nativeImage } from './electron-shim';
import { toBgra } from '../screen-portal';

/** A w×h opaque BGRA gradient. */
function gradient(w: number, h: number): Buffer {
    const buf = Buffer.alloc(w * h * 4);
    for (let i = 0; i < w * h; i++) {
        buf[i * 4] = (i * 7) & 255;
        buf[i * 4 + 1] = (i * 13) & 255;
        buf[i * 4 + 2] = (i * 29) & 255;
        buf[i * 4 + 3] = 255;
    }
    return buf;
}

describe('headless nativeImage', () => {
    it('createFromBitmap keeps the BGRA pixels and encodes them', () => {
        const bgra = gradient(8, 6);
        const image = nativeImage.createFromBitmap(bgra, { width: 8, height: 6 });
        expect(image.isEmpty()).toBe(false);
        expect(image.getSize()).toEqual({ width: 8, height: 6 });
        expect(image.toBitmap().equals(bgra)).toBe(true);

        const jpeg = image.toJPEG(80);
        expect(jpeg.subarray(0, 2).toString('hex')).toBe('ffd8');
        // PNG is lossless: decoding it gives back the same BGRA bytes.
        const back = nativeImage.createFromBuffer(image.toPNG());
        expect(back.getSize()).toEqual({ width: 8, height: 6 });
        expect(back.toBitmap().equals(bgra)).toBe(true);
        expect(nativeImage.createFromDataURL(image.toDataURL()).toBitmap().equals(bgra)).toBe(true);
    });

    it('keeps the channel order a raw RGBx screen frame was turned into', () => {
        // One red pixel as RGBx, through the screen stream's own conversion.
        const bgra = toBgra(Buffer.from([255, 0, 0, 0]), { format: 'RGBx', width: 1, height: 1, stride: 4 })!;
        const png = nativeImage.createFromBitmap(bgra, { width: 1, height: 1 }).toPNG();
        expect([...nativeImage.createFromBuffer(png).toBitmap()]).toEqual([0, 0, 255, 255]);
    });

    it('decodes a JPEG and a palette PNG synchronously', () => {
        const solid = Buffer.alloc(16 * 16 * 4);
        for (let i = 0; i < solid.length; i += 4) solid.set([200, 100, 50, 255], i); // BGRA
        const jpeg = nativeImage.createFromBuffer(nativeImage.createFromBitmap(solid, { width: 16, height: 16 }).toJPEG(95));
        expect(jpeg.getSize()).toEqual({ width: 16, height: 16 });
        const [b, g, r, a] = jpeg.toBitmap();
        expect(Math.abs(b - 200) + Math.abs(g - 100) + Math.abs(r - 50)).toBeLessThan(12);
        expect(a).toBe(255);

        // 2×1, 8-bit palette: green, then half-transparent blue.
        const chunk = (kind: string, data: Buffer) => {
            const len = Buffer.alloc(4);
            len.writeUInt32BE(data.length);
            return Buffer.concat([len, Buffer.from(kind, 'latin1'), data, Buffer.alloc(4)]);
        };
        const ihdr = Buffer.alloc(13);
        ihdr.writeUInt32BE(2, 0);
        ihdr.writeUInt32BE(1, 4);
        ihdr[8] = 8;
        ihdr[9] = 3;
        const png = Buffer.concat([
            Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
            chunk('IHDR', ihdr),
            chunk('PLTE', Buffer.from([0, 255, 0, 0, 0, 255])),
            chunk('tRNS', Buffer.from([255, 128])),
            chunk('IDAT', zlib.deflateSync(Buffer.from([0, 0, 1]))),
            chunk('IEND', Buffer.alloc(0)),
        ]);
        expect([...nativeImage.createFromBuffer(png).toBitmap()]).toEqual([0, 255, 0, 255, 255, 0, 0, 128]);
    });

    it('resize keeps the aspect ratio when given one side', () => {
        const image = nativeImage.createFromBitmap(gradient(40, 20), { width: 40, height: 20 });
        const small = image.resize({ width: 10, quality: 'good' });
        expect(small.getSize()).toEqual({ width: 10, height: 5 });
        expect(small.toBitmap().length).toBe(10 * 5 * 4);
        expect(small.toJPEG(70).subarray(0, 2).toString('hex')).toBe('ffd8');
    });

    it('rejects a bitmap smaller than its size, and reads garbage as empty', () => {
        expect(() => nativeImage.createFromBitmap(Buffer.alloc(10), { width: 4, height: 4 })).toThrow();
        expect(nativeImage.createFromBuffer(Buffer.from('not an image')).isEmpty()).toBe(true);
        expect(nativeImage.createFromPath('/nonexistent/alma.png').isEmpty()).toBe(true);
        expect(nativeImage.createEmpty().toPNG().length).toBe(0);
    });
});
