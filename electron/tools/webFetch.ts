import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { DEFAULT_MAX_BYTES } from './utils';
import { networkFetch } from '../network';

const MAX_MARKDOWN_CHARS = 60_000;

const webFetchInputSchema = z.object({
    url: z.string().url(),
    prompt: z.string().min(1),
    max_bytes: z.number().int().positive().max(2_000_000).optional().default(DEFAULT_MAX_BYTES),
});

const webFetchOutputSchema = z.object({
    url: z.string(),
    contentType: z.string().nullable(),
    markdown: z.string(),
    truncated: z.boolean(),
    summary: z.string().optional(),
    highlights: z.array(z.string()).optional(),
    retrievedAt: z.string(),
});

const decodeEntities = (input: string): string =>
    input.replace(/&(#\d+|#x[\da-fA-F]+|[a-zA-Z]+);/g, (_, entity: string) => {
        if (entity.startsWith('#x')) {
            return String.fromCodePoint(parseInt(entity.slice(2), 16));
        }
        if (entity.startsWith('#')) {
            return String.fromCodePoint(parseInt(entity.slice(1), 10));
        }
        const lower = entity.toLowerCase();
        const map: Record<string, string> = {
            amp: '&',
            lt: '<',
            gt: '>',
            quot: '"',
            apos: "'",
            nbsp: ' ',
        };
        return map[lower] ?? `&${entity};`;
    });

const stripTags = (html: string) => html.replace(/<[^>]*>/g, '');

const htmlToMarkdown = (html: string): string => {
    let working = html;
    working = working.replace(/<(script|style)[^>]*>[\s\S]*?<\/\1>/gi, '');
    working = working.replace(/<br\s*\/?>(\s*)/gi, '\n');
    working = working.replace(/<\/p>/gi, '\n\n');
    working = working.replace(/<(p|div|section|article|header|footer|main|aside)[^>]*>/gi, '\n');
    working = working.replace(/<li[^>]*>([\s\S]*?)<\/li>/gi, (_, text) => `\n- ${stripTags(text).trim()}`);
    working = working.replace(/<h([1-6])[^>]*>([\s\S]*?)<\/h\1>/gi, (_, level: string, text: string) => {
        const hashes = '#'.repeat(Number(level));
        return `\n${hashes} ${stripTags(text).trim()}\n`;
    });
    working = stripTags(working);
    working = decodeEntities(working);
    return working
        .split('\n')
        .map(line => line.trim())
        .filter(Boolean)
        .join('\n');
};

const buildSummary = (markdown: string): string => {
    const lines = markdown.split('\n').filter(Boolean);
    return lines.slice(0, 5).join(' ');
};

const extractHighlights = (markdown: string, prompt: string): string[] => {
    const keywords = Array.from(new Set(prompt.split(/[^a-zA-Z0-9]+/).filter(token => token.length >= 4))).slice(0, 5);
    if (keywords.length === 0) return [];
    const lowerLines = markdown
        .split('\n')
        .map(line => line.trim())
        .filter(Boolean);
    const highlights: string[] = [];
    for (const keyword of keywords) {
        const lowerKeyword = keyword.toLowerCase();
        const line = lowerLines.find(candidate => candidate.toLowerCase().includes(lowerKeyword));
        if (line) {
            highlights.push(`(${keyword}) ${line}`);
        }
        if (highlights.length >= 5) break;
    }
    return highlights;
};

export const webFetchTool = tool<z.infer<typeof webFetchInputSchema>, z.infer<typeof webFetchOutputSchema>>({
    description: 'Fetch a URL, convert HTML to lightweight markdown, and return prompt-aligned highlights.',
    inputSchema: zodSchema(webFetchInputSchema),
    outputSchema: zodSchema(webFetchOutputSchema),
    execute: async ({ url, prompt, max_bytes }) => {
        const response = await networkFetch(url);
        if (!response.ok) {
            throw new Error(`Failed to fetch ${url}: ${response.status} ${response.statusText}`);
        }
        const buffer = await response.arrayBuffer();
        const truncated = buffer.byteLength > max_bytes;
        const limited = truncated ? buffer.slice(0, max_bytes) : buffer;
        const text = new TextDecoder('utf8').decode(limited);
        const contentType = response.headers.get('content-type');
        const markdown = contentType?.toLowerCase().includes('html') ? htmlToMarkdown(text) : text;
        const slicedMarkdown = markdown.length > MAX_MARKDOWN_CHARS ? `${markdown.slice(0, MAX_MARKDOWN_CHARS)}\n…` : markdown;
        const highlights = extractHighlights(slicedMarkdown, prompt);
        return {
            url,
            contentType,
            markdown: slicedMarkdown,
            truncated: truncated || markdown.length > MAX_MARKDOWN_CHARS,
            summary: buildSummary(slicedMarkdown),
            highlights,
            retrievedAt: new Date().toISOString(),
        };
    },
});
