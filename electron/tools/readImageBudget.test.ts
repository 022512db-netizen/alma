import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { createCanvas } from '@napi-rs/canvas';
import { afterEach, describe, expect, it } from 'vitest';

import { MAX_MODEL_IMAGE_BYTES, readImageForModel } from './read';
import { toolHooksContext } from './toolHooks';

describe('Read image context budget', () => {
    let tempDir: string | undefined;

    afterEach(async () => {
        if (tempDir) await fs.rm(tempDir, { recursive: true, force: true });
        tempDir = undefined;
    });

    it('transcodes a sub-1600px PNG instead of letting its raw bytes bypass the cap', async () => {
        tempDir = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-read-image-budget-'));
        const inputPath = path.join(tempDir, 'slide-sheet.png');
        const canvas = createCanvas(1200, 900);
        const context = canvas.getContext('2d');
        const pixels = context.createImageData(1200, 900);
        let state = 0x12345678;
        for (let i = 0; i < pixels.data.length; i += 4) {
            state = (Math.imul(state, 1664525) + 1013904223) >>> 0;
            pixels.data[i] = state & 0xff;
            pixels.data[i + 1] = (state >>> 8) & 0xff;
            pixels.data[i + 2] = (state >>> 16) & 0xff;
            pixels.data[i + 3] = 255;
        }
        context.putImageData(pixels, 0, 0);
        const png = await canvas.encode('png');
        expect(png.byteLength).toBeGreaterThan(MAX_MODEL_IMAGE_BYTES);
        await fs.writeFile(inputPath, png);

        const result = await toolHooksContext.runWithContext({ threadId: 'image-budget', messageId: 'image-budget', visionInput: true }, () =>
            readImageForModel(inputPath, 'image/png')
        );

        expect(result.is_image).toBe(true);
        expect(result.mime_type).toBe('image/jpeg');
        expect(result.image_base64).toBeTruthy();
        expect(Buffer.from(result.image_base64!, 'base64').byteLength).toBeLessThanOrEqual(MAX_MODEL_IMAGE_BYTES);
        expect(result.content).toContain('optimized from 1200×900 image/png');
    });

    it('hands a PNG that already fits both caps through untouched', async () => {
        tempDir = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-read-image-lossless-'));
        const inputPath = path.join(tempDir, 'toolpath.png');
        // Line art: exactly what JPEG ruins and what an agent reads glyphs out of.
        const canvas = createCanvas(1400, 700);
        const context = canvas.getContext('2d');
        context.fillStyle = '#ffffff';
        context.fillRect(0, 0, 1400, 700);
        context.strokeStyle = '#000000';
        context.lineWidth = 1;
        for (let x = 20; x < 1380; x += 7) {
            context.beginPath();
            context.moveTo(x + 0.5, 20);
            context.lineTo(x + 0.5, 680);
            context.stroke();
        }
        const png = await canvas.encode('png');
        expect(png.byteLength).toBeLessThanOrEqual(MAX_MODEL_IMAGE_BYTES);
        await fs.writeFile(inputPath, png);

        const result = await toolHooksContext.runWithContext({ threadId: 'image-lossless', messageId: 'image-lossless', visionInput: true }, () =>
            readImageForModel(inputPath, 'image/png')
        );

        expect(result.is_image).toBe(true);
        expect(result.mime_type).toBe('image/png');
        expect(Buffer.from(result.image_base64!, 'base64').equals(png)).toBe(true);
        expect(result.width).toBe(1400);
        expect(result.height).toBe(700);
        expect(result.content).not.toContain('optimized from');
    });

    it('still refuses to inline an untranscoded PNG when the model has no vision', async () => {
        tempDir = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-read-image-novision-'));
        const inputPath = path.join(tempDir, 'small.png');
        const canvas = createCanvas(40, 40);
        const context = canvas.getContext('2d');
        context.fillStyle = '#000000';
        context.fillRect(0, 0, 40, 40);
        await fs.writeFile(inputPath, await canvas.encode('png'));

        const result = await toolHooksContext.runWithContext({ threadId: 'image-novision', messageId: 'image-novision', visionInput: false }, () =>
            readImageForModel(inputPath, 'image/png')
        );

        expect(result.is_image).toBeUndefined();
        expect(result.image_base64).toBeUndefined();
        expect(result.content).toContain('NOT LOADED');
    });
});
