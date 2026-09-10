import { describe, it, expect } from 'vitest';
import { toolHooksContext, modelCanSeeImages } from './toolHooks';
import { readTool } from './read';
import { screenshotTool } from './screenshot';
import { browserScreenshotTool } from './browser';

/**
 * Regression suite for the image-on-a-text-model wedge.
 *
 * Observed on a benchmark run: Read of a 710KB PNG on a text-only model inlined
 * the payload as raw base64 TEXT, the provider returned 502 on every subsequent
 * request, and the task ended with nothing written. Two separate tasks died this
 * way. The invariant these tests pin: no image content part is ever emitted to a
 * model that has not been positively confirmed to have vision.
 */

const IMAGE_OUTPUT = {
    content: 'Image /app/x.png: 4096×4096, image/png, 710.4KB.',
    is_image: true,
    image_base64: 'iVBORw0KGgoAAAANSUhEUg',
    mime_type: 'image/png',
};

// eslint-disable-next-line @typescript-eslint/no-explicit-any
const toModelOutput = (t: any, output: unknown) => t.toModelOutput({ output } as any);

const withVision = <T>(vision: boolean | undefined, fn: () => T): T =>
    toolHooksContext.runWithContext({ threadId: 't', messageId: 'm', visionInput: vision }, fn);

describe('modelCanSeeImages', () => {
    it('is false when no context is set at all', () => {
        expect(modelCanSeeImages()).toBe(false);
    });

    it('is false when capabilities could not be resolved (undefined)', () => {
        // The load-bearing case: models.dev unreachable inside a sandbox leaves
        // vision undefined. Unknown must not read as "probably yes".
        expect(withVision(undefined, modelCanSeeImages)).toBe(false);
    });

    it('is false for a model explicitly without vision', () => {
        expect(withVision(false, modelCanSeeImages)).toBe(false);
    });

    it('is true only for a positively vision-capable model', () => {
        expect(withVision(true, modelCanSeeImages)).toBe(true);
    });
});

describe('Read.toModelOutput', () => {
    it('degrades a stored image to text when the model cannot see', () => {
        const out = withVision(false, () => toModelOutput(readTool, IMAGE_OUTPUT));
        expect(out.type).toBe('text');
        expect(String(out.value)).toContain('[image not loaded');
        expect(String(out.value)).not.toContain(IMAGE_OUTPUT.image_base64);
    });

    it('degrades on unknown capabilities too', () => {
        const out = withVision(undefined, () => toModelOutput(readTool, IMAGE_OUTPUT));
        expect(out.type).toBe('text');
        expect(String(out.value)).not.toContain(IMAGE_OUTPUT.image_base64);
    });

    it('still emits real image content to a vision model', () => {
        const out = withVision(true, () => toModelOutput(readTool, IMAGE_OUTPUT));
        expect(out.type).toBe('content');
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const parts = out.value as any[];
        expect(parts.some(p => p.type === 'file' && p.data?.type === 'data' && p.data?.data === IMAGE_OUTPUT.image_base64)).toBe(true);
    });

    it('emits no deprecated part shape', () => {
        // The flat `image-data` / `file-data` shapes still work, but the SDK
        // warns once per request and the warning has no coordinate in it, so a
        // regression here is invisible until someone reads a benchmark log.
        const out = withVision(true, () => toModelOutput(readTool, IMAGE_OUTPUT));
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const parts = out.value as any[];
        expect(parts.some(p => p.type === 'image-data' || p.type === 'file-data')).toBe(false);
    });
});

describe('screenshot tools', () => {
    const shot = { success: true, image_base64: 'AAAA', full_image_path: '/tmp/s.png', width: 100, height: 50 };
    const browserShot = { success: true, image_base64: 'AAAA', width: 100, height: 50, url: 'https://x', title: 'X' };

    it('does not capture the desktop at all for a text-only model', async () => {
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const execute = (screenshotTool as any).execute as (input: { region: 'full' }) => Promise<{ success: boolean; error?: string }>;
        const result = await withVision(false, () => execute({ region: 'full' }));
        expect(result.success).toBe(false);
        expect(result.error).toMatch(/does not support vision/);
    });

    it('Screenshot withholds the payload from a text-only model', () => {
        const out = withVision(false, () => toModelOutput(screenshotTool, shot));
        expect(out.type).toBe('text');
        expect(String(out.value)).not.toContain('AAAA');
        // The path still reaches the agent so it can act on the file another way.
        expect(String(out.value)).toContain('/tmp/s.png');
    });

    it('BrowserScreenshot withholds the payload from a text-only model', () => {
        const out = withVision(false, () => toModelOutput(browserScreenshotTool, browserShot));
        expect(out.type).toBe('text');
        expect(String(out.value)).not.toContain('AAAA');
    });

    it('both still deliver images to a vision model', () => {
        expect(withVision(true, () => toModelOutput(screenshotTool, shot)).type).toBe('content');
        expect(withVision(true, () => toModelOutput(browserScreenshotTool, browserShot)).type).toBe('content');
    });
});
