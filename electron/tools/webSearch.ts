import { tool, zodSchema } from 'ai';
import { z } from 'zod';

const webSearchInputSchema = z.object({
    query: z.string().min(2),
    maxResults: z.number().int().positive().max(10).optional().default(5),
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

export const webSearchTool = tool<z.infer<typeof webSearchInputSchema>, z.infer<typeof webSearchOutputSchema>>({
    description: 'Perform a lightweight DuckDuckGo search (no API key required).',
    inputSchema: zodSchema(webSearchInputSchema),
    outputSchema: zodSchema(webSearchOutputSchema),
    execute: async ({ query, maxResults = 5 }) => {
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
            RelatedTopics?: Array<{ Text?: string; FirstURL?: string; Name?: string; Topics?: Array<{ Text?: string; FirstURL?: string }> }>;
            AbstractText?: string;
            AbstractURL?: string;
        };
        const results: Array<{ title: string; url: string; snippet?: string }> = [];
        if (data.AbstractText && data.AbstractURL) {
            results.push({ title: data.AbstractText.slice(0, 80), url: data.AbstractURL, snippet: data.AbstractText });
        }
        for (const topic of data.RelatedTopics ?? []) {
            if (results.length >= maxResults) break;
            if (topic.Topics && topic.Topics.length > 0) {
                for (const nested of topic.Topics) {
                    if (results.length >= maxResults) break;
                    if (nested.FirstURL && nested.Text) {
                        results.push({ title: nested.Text, url: nested.FirstURL, snippet: nested.Text });
                    }
                }
            } else if (topic.FirstURL && topic.Text) {
                results.push({ title: topic.Text, url: topic.FirstURL, snippet: topic.Text });
            }
        }
        return { query, results: results.slice(0, maxResults) };
    },
});
