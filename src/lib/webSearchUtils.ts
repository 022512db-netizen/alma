import type { WebSearchResult, WebSearchResultItem } from '@/types/chat';
import type { ToolUIPart, DynamicToolUIPart } from 'ai';

/**
 * Check if a tool part is a WebSearch tool
 */
export function isWebSearchTool(part: ToolUIPart | DynamicToolUIPart): boolean {
    if (part.type === 'dynamic-tool') {
        return part.toolName === 'WebSearch' || part.toolName === 'web_search';
    }
    // For ToolUIPart, the type is like 'tool-WebSearch' or 'tool-web_search'
    // Some providers normalize names to lowercase: 'tool-websearch'
    const toolType = part.type;
    return toolType === 'tool-WebSearch' || toolType === 'tool-web_search' || toolType === 'tool-websearch';
}

/**
 * Parse WebSearch tool output to get structured results
 */
export function parseWebSearchOutput(output: unknown): WebSearchResult | null {
    if (!output || typeof output !== 'object') {
        return null;
    }

    const result = output as Record<string, unknown>;

    // Check if it has the expected structure
    if (typeof result.query !== 'string' || !Array.isArray(result.results)) {
        return null;
    }

    return {
        query: result.query,
        results: result.results.filter((item): item is WebSearchResultItem => {
            return (
                typeof item === 'object' &&
                item !== null &&
                typeof (item as WebSearchResultItem).title === 'string' &&
                typeof (item as WebSearchResultItem).url === 'string'
            );
        }),
    };
}

/**
 * Get favicon URL for a given URL
 */
export function getFaviconUrl(url: string): string {
    try {
        const urlObj = new URL(url);
        // Use Google's favicon service for reliable favicons
        return `https://www.google.com/s2/favicons?domain=${urlObj.hostname}&sz=32`;
    } catch {
        return '';
    }
}

/**
 * Clean a web-search snippet/summary for compact preview display. The stored text is raw
 * scraped markdown (headings, bullets, links, images) and may carry Alma compaction markers
 * like `[alma compacted …]`. Strip all of that to readable plain text.
 */
export function cleanCitationText(text: string | undefined | null): string {
    if (!text) return '';
    return (
        text
            // drop Alma compaction/truncation markers (and any leading dots)
            .replace(/\.*\s*\[alma\b[^\]]*\]/gi, ' ')
            .replace(/\[TRUNCATED for storage:[^\]\n]*\]/g, ' ')
            // images ![alt](url) -> alt, links [text](url) -> text (empty link -> nothing)
            .replace(/!\[[^\]]*\]\([^)]*\)/g, '')
            .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
            // line-start markdown: headings, list bullets, blockquotes
            .replace(/^\s{0,3}#{1,6}\s+/gm, '')
            .replace(/^\s{0,3}[-*+]\s+/gm, '')
            .replace(/^\s{0,3}>\s?/gm, '')
            // inline leftover heading markers (2+ hashes — not "C#"), e.g. "本网页 ### 操作"
            .replace(/(^|\s)#{2,6}\s+/g, '$1')
            // inline emphasis / code / strikethrough markers
            .replace(/[*_`~]+/g, '')
            // collapse whitespace
            .replace(/\s+/g, ' ')
            .trim()
    );
}

/**
 * Get hostname from URL
 */
export function getHostname(url: string): string {
    try {
        const urlObj = new URL(url);
        return urlObj.hostname.replace(/^www\./, '');
    } catch {
        return url;
    }
}

/**
 * Collect all WebSearch results from message parts.
 * citationIndex is already assigned by the server based on conversation history.
 */
export function collectWebSearchResults(parts: Array<ToolUIPart | DynamicToolUIPart | { type: string; [key: string]: unknown }>): WebSearchResultItem[] {
    const allResults: WebSearchResultItem[] = [];

    for (const part of parts) {
        if ((part.type.startsWith('tool-') || part.type === 'dynamic-tool') && isWebSearchTool(part as ToolUIPart | DynamicToolUIPart)) {
            const toolPart = part as ToolUIPart | DynamicToolUIPart;
            if ('output' in toolPart && toolPart.output) {
                const searchResult = parseWebSearchOutput(toolPart.output);
                if (searchResult) {
                    allResults.push(...searchResult.results);
                }
            }
        }
    }

    return allResults;
}

/**
 * Parse citation references from text (e.g., [1], [2], [1,2], [1-3])
 * Returns an array of citation indices found in the text
 */
export function parseCitationIndices(text: string): number[] {
    const indices: Set<number> = new Set();

    // Match patterns like [1], [2], [1,2], [1-3], [1, 2, 3]
    const citationPattern = /\[(\d+(?:\s*[-,]\s*\d+)*)\]/g;
    let match;

    while ((match = citationPattern.exec(text)) !== null) {
        const content = match[1];

        // Handle ranges like "1-3"
        const rangeMatch = content.match(/^(\d+)\s*-\s*(\d+)$/);
        if (rangeMatch) {
            const start = parseInt(rangeMatch[1], 10);
            const end = parseInt(rangeMatch[2], 10);
            for (let i = start; i <= end; i++) {
                indices.add(i);
            }
            continue;
        }

        // Handle comma-separated like "1,2,3" or "1, 2, 3"
        const numbers = content.split(/\s*,\s*/);
        for (const num of numbers) {
            const parsed = parseInt(num.trim(), 10);
            if (!isNaN(parsed)) {
                indices.add(parsed);
            }
        }
    }

    return Array.from(indices).sort((a, b) => a - b);
}

/**
 * Create a citation map from search results
 * Uses the citationIndex field from each result for proper mapping
 */
export function createCitationMap(results: WebSearchResultItem[]): Map<number, WebSearchResultItem> {
    const map = new Map<number, WebSearchResultItem>();
    results.forEach((result, index) => {
        // Use citationIndex if available, otherwise fall back to array position
        const idx = result.citationIndex ?? index + 1;
        map.set(idx, result);
    });
    return map;
}
