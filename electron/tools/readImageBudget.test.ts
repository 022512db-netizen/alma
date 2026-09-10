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
});
