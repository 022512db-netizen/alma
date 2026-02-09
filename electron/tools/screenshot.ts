import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { execSync } from 'child_process';
import { readFileSync, unlinkSync } from 'fs';
import { tmpdir } from 'os';
import { join } from 'path';

const screenshotInputSchema = z.object({
    region: z.enum(['full', 'window']).optional().default('full').describe('Capture full screen or a specific window. Default: full screen.'),
});

const screenshotOutputSchema = z.object({
    success: z.boolean(),
    image_base64: z.string().optional().describe('Base64 encoded JPEG image of the screenshot'),
    width: z.number().optional(),
    height: z.number().optional(),
    error: z.string().optional(),
});

export const screenshotTool = tool<z.infer<typeof screenshotInputSchema>, z.infer<typeof screenshotOutputSchema>>({
    description:
        'Take a screenshot of the screen. Returns the image so you can see what is currently displayed. Use this to check UI state, read on-screen content, debug visual issues, or verify your actions.',
    inputSchema: zodSchema(screenshotInputSchema),
    execute: async ({ region }) => {
        try {
            const tmpFile = join(tmpdir(), `alma-screenshot-${Date.now()}.jpg`);
            const flags = region === 'window' ? '-w' : '';
            execSync(`/usr/sbin/screencapture -x ${flags} -t jpg ${tmpFile}`, { timeout: 10000 });

            const imageBuffer = readFileSync(tmpFile);
            const base64 = imageBuffer.toString('base64');

            // Get image dimensions via sips
            let width = 0;
            let height = 0;
            try {
                const sipsOut = execSync(`/usr/bin/sips -g pixelWidth -g pixelHeight ${tmpFile} 2>/dev/null`, {
                    encoding: 'utf8',
                });
                const wMatch = sipsOut.match(/pixelWidth:\s*(\d+)/);
                const hMatch = sipsOut.match(/pixelHeight:\s*(\d+)/);
                if (wMatch) width = parseInt(wMatch[1]);
                if (hMatch) height = parseInt(hMatch[1]);
            } catch {
                /* ignore */
            }

            // Cleanup temp file
            try {
                unlinkSync(tmpFile);
            } catch {
                /* ignore */
            }

            return { success: true, image_base64: base64, width, height };
        } catch (err: unknown) {
            return { success: false, error: err instanceof Error ? err.message : 'Screenshot failed' };
        }
    },
    // Provide the image as visual content so multimodal models can "see" it
    experimental_toToolResultContent: result => {
        if (result.success && result.image_base64) {
            return [
                { type: 'text', text: `Screenshot captured (${result.width}x${result.height})` },
                { type: 'image', data: result.image_base64, mimeType: 'image/jpeg' },
            ];
        }
        return [{ type: 'text', text: result.error || 'Screenshot failed' }];
    },
});
