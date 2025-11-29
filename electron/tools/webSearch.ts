import { tool, zodSchema } from 'ai';
import { z } from 'zod';

const webSearchInputSchema = z.object({
    query: z.string().min(2),
    allowed_domains: z.array(z.string()).optional(),
    blocked_domains: z.array(z.string()).optional(),
    max_results: z.number().int().positive().max(10).optional().default(5),
});

const webSearchOutputSchema = z.object({
    query: z.string(),
    results: z.array(
        z.object({
            title: z.string(),
            url: z.string(),
            snippet: z.string().optional(),
        })
    ),
});

const normalizeDomain = (url: string): string => {
    try {
        const hostname = new URL(url).hostname.toLowerCase();
        return hostname.startsWith('www.') ? hostname.slice(4) : hostname;
    } catch {
        return url.toLowerCase();
    }
};

export const webSearchTool = tool<z.infer<typeof webSearchInputSchema>, z.infer<typeof webSearchOutputSchema>>({
    description: 'Perform a DuckDuckGo instant answer search and return filtered links.',
    inputSchema: zodSchema(webSearchInputSchema),
    outputSchema: zodSchema(webSearchOutputSchema),
    execute: async ({ query, allowed_domains, blocked_domains, max_results = 5 }) => {
        const url = new URL('https://api.duckduckgo.com/');
        url.searchParams.set('q', query);
        url.searchParams.set('format', 'json');
        url.searchParams.set('no_redirect', '1');
        url.searchParams.set('skip_disambig', '1');
        const response = await fetch(url);
        if (!response.ok) {
            throw new Error(`DuckDuckGo search failed with status ${response.status}`);
        }
        const data = (await response.json()) as {
            RelatedTopics?: Array<{ Text?: string; FirstURL?: string; Topics?: Array<{ Text?: string; FirstURL?: string }> }>;
            AbstractText?: string;
            AbstractURL?: string;
        };
        const normalizedAllowed = new Set((allowed_domains ?? []).map(normalizeDomain));
        const normalizedBlocked = new Set((blocked_domains ?? []).map(normalizeDomain));
        const results: Array<{ title: string; url: string; snippet?: string }> = [];

        const pushResult = (title?: string, resultUrl?: string, snippet?: string) => {
            if (!title || !resultUrl) return;
            const domain = normalizeDomain(resultUrl);
            if (normalizedBlocked.has(domain)) return;
            if (normalizedAllowed.size > 0 && !normalizedAllowed.has(domain)) return;
            results.push({ title, url: resultUrl, snippet });
        };

        if (data.AbstractText && data.AbstractURL) {
            pushResult(data.AbstractText.slice(0, 120), data.AbstractURL, data.AbstractText);
        }

        for (const topic of data.RelatedTopics ?? []) {
            if (results.length >= max_results) break;
            if (topic.Topics && topic.Topics.length > 0) {
                for (const nested of topic.Topics) {
                    if (results.length >= max_results) break;
                    pushResult(nested.Text, nested.FirstURL, nested.Text);
                }
            } else {
                pushResult(topic.Text, topic.FirstURL, topic.Text);
            }
        }

        return {
            query,
            results: results.slice(0, max_results),
        };
    },
});
