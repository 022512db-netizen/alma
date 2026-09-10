import fs from 'node:fs/promises';
import { execFile } from 'node:child_process';
import path from 'node:path';
import { tmpdir } from 'node:os';
import { promisify } from 'node:util';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { resolveWorkspacePath, getWorkspaceHostId, isHashlineEnabled } from './utils';
import { wfsReadFile, assertWorkspaceFileExists as assertFileExists } from '../remote/workspaceFs';
import { computeLineHash } from './hashline';
import { modelCanSeeImages } from './toolHooks';

const execFileAsync = promisify(execFile);

const MAX_LINES = 2000;
const MAX_BYTES = 50 * 1024; // 50KB per read (text only)

// Keep image payloads under ~400KB base64 so tool-result context doesn't blow up.
// sips `-Z N` resamples to fit within N px on the longest side, preserving aspect.
const MAX_IMAGE_LONGEST_SIDE = 1600;

// The resize pipeline below is /usr/bin/sips, which exists ONLY on macOS. On
// Linux and Windows the probe throws, `needsResize` computes false against a
// zero size, and the file is inlined at full size -- the 1600px cap this tool
// advertises is silently a no-op off-Mac. So the byte cap is enforced
// independently of any resize: it is the invariant, the resize is the
// optimisation. 1.5 MB of raw image is ~2 MB of base64, comfortably under
// every provider's per-image limit (Anthropic 5 MB, OpenAI 20 MB) while still
// bounded enough that one Read cannot dominate a context window.
const MAX_IMAGE_BYTES = 1_500_000;

const IMAGE_EXTENSIONS: Record<string, 'image/jpeg' | 'image/png' | 'image/gif' | 'image/webp' | 'image/bmp' | 'image/tiff' | 'image/heic'> = {
    '.jpg': 'image/jpeg',
    '.jpeg': 'image/jpeg',
    '.png': 'image/png',
    '.gif': 'image/gif',
    '.webp': 'image/webp',
    '.bmp': 'image/bmp',
    '.tif': 'image/tiff',
    '.tiff': 'image/tiff',
    '.heic': 'image/heic',
};

const readInputSchema = z.object({
    file_path: z.string().describe('Path to the file to read (relative to workspace or absolute)'),
    offset: z.number().int().nonnegative().optional().default(1).describe('Line number to start reading from (1-indexed). Default: 1'),
    limit: z.number().int().positive().max(10000).optional().describe(`Maximum number of lines to read. Default/max: ${MAX_LINES}`),
});

const readOutputSchema = z.object({
    content: z.string(),
    // Image-only fields; populated when the target is an image file.
    is_image: z.boolean().optional(),
    image_base64: z.string().optional(),
    mime_type: z.string().optional(),
    width: z.number().optional(),
    height: z.number().optional(),
});

export const readTool = tool({
    description: `Read a file. Text files: output is truncated to ${MAX_LINES} lines or ${MAX_BYTES / 1024}KB (whichever is hit first). Use offset/limit for large files. Image files (jpg/png/gif/webp/bmp/tiff/heic): returned as visual content for multimodal models — resized to fit ${MAX_IMAGE_LONGEST_SIDE}px on the longest side. Read an image ONLY when YOU need to see its content (inspect, verify, discuss what's in it): the image enters your context (~1-2k tokens each) and stays there for every following turn. If you merely want the USER to see an image — showing a result, a screenshot, generated art — do NOT Read it; use the send-file skill (\`alma send photo <path>\`), which displays it in the thread at zero context cost. (A Read image does render inline in the desktop GUI as a side effect, but that is never a reason to Read one. Delivery to channel chats like Telegram/Discord also goes through send-file.)`,
    inputSchema: zodSchema(readInputSchema),
    outputSchema: zodSchema(readOutputSchema),
    execute: async ({ file_path, offset = 1, limit }) => {
        const resolved = resolveWorkspacePath(file_path);
        await assertFileExists(resolved);

        // Route by extension first — cheap and avoids loading a 10MB JPEG
        // as UTF-8 before discovering it's binary.
        const ext = path.extname(resolved).toLowerCase();
        const imageMime = IMAGE_EXTENSIONS[ext];
        if (imageMime) {
            if (!modelCanSeeImages()) {
                return { content: `[image not loaded: the current model has no vision capability]` };
            }
            // Remote workspace: pull the bytes down first, then run the local
            // resize/re-encode pipeline (sips) against a temp copy.
            if (getWorkspaceHostId()) {
                const remoteBytes = await wfsReadFile(resolved);
                const tmpPath = path.join(tmpdir(), `alma-remote-read-${Date.now()}-${Math.random().toString(36).slice(2, 8)}${ext}`);
                await fs.writeFile(tmpPath, remoteBytes);
                try {
                    const image = await readImage(tmpPath, imageMime);
                    return { ...image, content: image.content.replace(tmpPath, resolved) };
                } finally {
                    fs.unlink(tmpPath).catch(() => {});
                }
            }
            return await readImage(resolved, imageMime);
        }

        const buffer = await wfsReadFile(resolved);
        const totalBytes = buffer.byteLength;

        // Check if single-line file exceeds byte limit
        if (totalBytes > MAX_BYTES) {
            const text = buffer.toString('utf8');
            const firstNewline = text.indexOf('\n');
            if (firstNewline === -1 || firstNewline > MAX_BYTES) {
                const sizeKB = (totalBytes / 1024).toFixed(1);
                const limitKB = (MAX_BYTES / 1024).toFixed(1);
                return {
                    content: `[File is ${sizeKB}KB, exceeds ${limitKB}KB line limit. Use bash: head -c ${MAX_BYTES} ${file_path}]`,
                };
            }
        }

        const text = buffer.toString('utf8');
        const allLines = text.split(/\r?\n/);
        const totalLines = allLines.length;

        // Convert 1-indexed offset to 0-indexed
        const startIdx = Math.max(0, Math.min(offset - 1, totalLines));
        const effectiveLimit = Math.min(limit || MAX_LINES, MAX_LINES);
        const endIdx = Math.min(totalLines, startIdx + effectiveLimit);
        const selected = allLines.slice(startIdx, endIdx);

        // Optionally format with hashline tags: LINE#HASH:content
        const outputLines = isHashlineEnabled()
            ? selected.map((line, i) => {
                  const lineNum = startIdx + i + 1; // 1-indexed
                  const hash = computeLineHash(lineNum, line);
                  return `${lineNum}#${hash}:${line}`;
              })
            : selected;

        // Check byte size of selected content
        let content = outputLines.join('\n');
        let truncatedByBytes = false;
        if (Buffer.byteLength(content, 'utf8') > MAX_BYTES) {
            const encoded = Buffer.from(content, 'utf8');
            content = encoded.subarray(0, MAX_BYTES).toString('utf8');
            if (content.charCodeAt(content.length - 1) >= 0xd800) {
                content = content.slice(0, -1);
            }
            truncatedByBytes = true;
        }

        // Add continuation hint if there are more lines
        const shownEnd = endIdx;
        const hasMore = shownEnd < totalLines || truncatedByBytes;
        if (hasMore) {
            const nextOffset = shownEnd + 1;
            content += `\n\n[Showing lines ${startIdx + 1}-${shownEnd} of ${totalLines}.${truncatedByBytes ? ' (truncated by size)' : ''} Use offset=${nextOffset} to continue.]`;
        }

        return { content };
    },
    // Multimodal models "see" tool results as a list of content blocks.
    // AI SDK v6 routes this through `toModelOutput`, which produces a
    // `ToolResultOutput` — for images we emit a `content` output containing
    // a text summary plus a `file` part so the base64 reaches the provider as
    // a real visual input, not as JSON text.
    toModelOutput: ({ output }) => {
        // Older DB records may have stored this output as a truncated JSON
        // string instead of an object. Never return value:undefined — AI SDK's
        // ModelMessage schema requires value to be a string and will throw
        // AI_InvalidPromptError on subsequent turns.
        if (typeof output !== 'object' || output === null) {
            return { type: 'text' as const, value: typeof output === 'string' ? output : String(output ?? '') };
        }
        if (output.is_image && output.image_base64 && output.mime_type) {
            // A payload that is not clean base64 (e.g. a stored result that an
            // earlier redaction pass wrote "…[redacted N chars]" into) would be
            // rejected by the provider on EVERY later turn of the thread —
            // "string argument should contain only ASCII characters" — so the
            // whole conversation wedges. Degrade to text instead.
            if (!/^[A-Za-z0-9+/]+={0,2}$/.test(output.image_base64)) {
                return {
                    type: 'text' as const,
                    value: `${output.content ?? ''}\n[image payload unavailable: stored data is corrupted; re-run Read on the file to view it]`.trim(),
                };
            }
            // An image stored on an earlier turn (vision model) must not be
            // replayed to a model that cannot see it -- the switch would wedge
            // the thread exactly as a fresh Read would.
            if (!modelCanSeeImages()) {
                return {
                    type: 'text' as const,
                    value: `${output.content ?? ''}\n[image not loaded: the current model has no vision capability]`.trim(),
                };
            }
            return {
                type: 'content' as const,
                value: [
                    { type: 'text' as const, text: output.content ?? '' },
                    { type: 'file' as const, data: { type: 'data' as const, data: output.image_base64 }, mediaType: output.mime_type },
                ],
            };
        }
        return { type: 'text' as const, value: output.content ?? '' };
    },
});

/**
 * Read + downsample an image for model consumption.
 *
 * We always re-encode through sips with `-Z MAX_IMAGE_LONGEST_SIDE` so:
 *   • a huge screenshot doesn't blow up the model's context window, and
 *   • HEIC / TIFF / BMP are all normalised to something every multimodal
 *     model is guaranteed to understand (JPEG).
 *
 * For tiny images (< MAX_IMAGE_LONGEST_SIDE on both axes) we still re-encode
 * to JPEG if the source isn't already a web-safe format — simpler than
 * tracking per-format passthrough rules.
 */
async function readImage(resolved: string, originalMime: string): Promise<z.infer<typeof readOutputSchema>> {
    // Probe original dimensions.
    let origW = 0;
    let origH = 0;
    try {
        const { stdout: sipsOut } = await execFileAsync('/usr/bin/sips', ['-g', 'pixelWidth', '-g', 'pixelHeight', resolved], {
            encoding: 'utf8',
            timeout: 10_000,
            windowsHide: true,
        });
        origW = parseInt(sipsOut.match(/pixelWidth:\s*(\d+)/)?.[1] ?? '0', 10) || 0;
        origH = parseInt(sipsOut.match(/pixelHeight:\s*(\d+)/)?.[1] ?? '0', 10) || 0;
    } catch {
        /* sips not installed / unreadable — fall through to raw read */
    }

    const longest = Math.max(origW, origH);
    const needsResize = longest > MAX_IMAGE_LONGEST_SIDE;
    const needsReencode = originalMime !== 'image/jpeg' && originalMime !== 'image/png';

    let bytes: Buffer;
    let finalMime: string;
    let finalW = origW;
    let finalH = origH;

    if (needsResize || needsReencode) {
        const outPath = path.join(tmpdir(), `alma-read-img-${Date.now()}-${Math.random().toString(36).slice(2, 8)}.jpg`);
        try {
            await execFileAsync(
                '/usr/bin/sips',
                [
                    '-s',
                    'format',
                    'jpeg',
                    '-s',
                    'formatOptions',
                    '80',
                    ...(needsResize ? ['-Z', String(MAX_IMAGE_LONGEST_SIDE)] : []),
                    resolved,
                    '--out',
                    outPath,
                ],
                {
                    timeout: 15_000,
                    windowsHide: true,
                }
            );
            bytes = await fs.readFile(outPath);
            finalMime = 'image/jpeg';
            if (needsResize && origW > 0 && origH > 0) {
                const ratio = MAX_IMAGE_LONGEST_SIDE / longest;
                finalW = Math.round(origW * ratio);
                finalH = Math.round(origH * ratio);
            }
            try {
                await fs.unlink(outPath);
            } catch {
                /* ignore */
            }
        } catch {
            // Resize / re-encode failed; fall back to raw bytes in the
            // original format. Very large images will blow past model
            // context limits, but that's better than an opaque failure.
            bytes = await fs.readFile(resolved);
            finalMime = originalMime;
        }
    } else {
        bytes = await fs.readFile(resolved);
        finalMime = originalMime;
    }

    const sizeKB = (bytes.byteLength / 1024).toFixed(1);
    const dimsNote = finalW && finalH ? `${finalW}×${finalH}` : '(dimensions unknown)';
    const resizeNote = needsResize ? ` (resized from ${origW}×${origH} for context budget)` : '';
    const descriptor = `Image ${resolved}: ${dimsNote}, ${finalMime}, ${sizeKB}KB${resizeNote}.`;

    // Two ways an inlined image poisons a thread instead of helping it, both
    // observed in a benchmark run where a single Read of a 710KB PNG on a
    // text-only model ended the task: the provider 502s on every subsequent
    // request, and nothing downstream can undo it because the payload is one
    // atomic tool-result part. Refuse up front in both cases and hand the agent
    // a sentence it can act on -- an unreadable image it knows about beats a
    // wedged conversation it doesn't.
    const refuse = (reason: string) => ({ content: `${descriptor}\n${reason}` });

    if (!modelCanSeeImages()) {
        return refuse(
            'NOT LOADED: the model running this turn has no vision capability (or its ' +
                'capabilities could not be determined), so this image cannot enter the ' +
                'conversation -- inlining it would send raw base64 as text and break the ' +
                'thread. Work with the file programmatically instead (parse/inspect it with ' +
                'Bash), or switch to a vision-capable model. If this model does support ' +
                'images, set a vision capability override for it in Settings.'
        );
    }

    if (bytes.byteLength > MAX_IMAGE_BYTES) {
        const capKB = (MAX_IMAGE_BYTES / 1024).toFixed(0);
        return refuse(
            `NOT LOADED: exceeds the ${capKB}KB per-image cap` +
                (needsResize ? '' : ' and could not be downscaled on this platform') +
                '. Resize or crop it first (e.g. with ImageMagick/ffmpeg/Python) and Read the smaller file.'
        );
    }

    return {
        content: descriptor,
        is_image: true,
        image_base64: bytes.toString('base64'),
        mime_type: finalMime,
        width: finalW || undefined,
        height: finalH || undefined,
    };
}

/** Minimal single-quote shell escaping for paths. */
