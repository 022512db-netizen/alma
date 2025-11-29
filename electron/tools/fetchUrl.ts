import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { DEFAULT_MAX_BYTES } from './utils';

const fetchInputSchema = z.object({
    url: z.string().url(),
    maxBytes: z.number().int().positive().max(500_000).optional().default(100_000),
});

const fetchOutputSchema = z.object({
    url: z.string(),
    status: z.number(),
    ok: z.boolean(),
    contentType: z.string().nullable(),
    bodyPreview: z.string(),
    truncated: z.boolean(),
});

export const fetchUrlTool = tool<z.infer<typeof fetchInputSchema>, z.infer<typeof fetchOutputSchema>>({
    description: 'Fetch the raw text of a URL (GET only) with basic truncation.',
    inputSchema: zodSchema(fetchInputSchema),
    outputSchema: zodSchema(fetchOutputSchema),
    execute: async ({ url, maxBytes = DEFAULT_MAX_BYTES / 2 }) => {
        const response = await fetch(url);
        const reader = response.body?.getReader();
        const chunks: Uint8Array[] = [];
        let received = 0;
        let truncatedByLimit = false;
        if (reader) {
            // eslint-disable-next-line no-constant-condition
            while (true) {
                const { value, done } = await reader.read();
                if (done || !value) break;
                received += value.byteLength;
                if (received > maxBytes) {
                    const remaining = Math.max(0, maxBytes - (received - value.byteLength));
                    if (remaining > 0) {
                        chunks.push(value.subarray(0, remaining));
                    }
                    truncatedByLimit = true;
                    received = maxBytes;
                    break;
                }
                chunks.push(value);
            }
        } else {
            const buffer = await response.arrayBuffer();
            chunks.push(new Uint8Array(buffer.slice(0, maxBytes)));
            received = Math.min(buffer.byteLength, maxBytes);
            truncatedByLimit = buffer.byteLength > maxBytes;
        }
        const combined = Buffer.concat(chunks.map(chunk => Buffer.from(chunk)));
        const bodyPreview = combined.toString('utf8');
        const truncated = truncatedByLimit || (response.headers.has('content-length') && Number(response.headers.get('content-length')) > combined.byteLength);
        return {
            url,
            status: response.status,
            ok: response.ok,
            contentType: response.headers.get('content-type'),
            bodyPreview,
            truncated,
        };
    },
});
