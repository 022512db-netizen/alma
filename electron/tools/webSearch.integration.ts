import process from 'node:process';
import { app } from '../headless/electron-shim';

import { __webSearchInternal } from './webSearch';

const { performSearch } = __webSearchInternal;

if (process.env.WEBSEARCH_DEBUG === '1') {
    console.log('__googleExtractorSourcePreview', __webSearchInternal.__googleExtractorSource.slice(0, 160));
    process.exit(0);
}

type Args = {
    query: string;
    maxResults: number;
};

const parseArgs = (): Args => {
    const [, , queryArg, maxArg] = process.argv;
    return {
        query: queryArg && queryArg.trim().length > 0 ? queryArg : '北京天气',
        maxResults: Number.isFinite(Number(maxArg)) && Number(maxArg) > 0 ? Number(maxArg) : 3,
    };
};

const main = async () => {
    // Wait for Electron app to be ready before creating BrowserWindows
    await app.whenReady();

    const { query, maxResults } = parseArgs();
    console.log(`Running web search for "${query}" (max_results=${maxResults})...`);
    console.log('Search engine priority: Google -> Bing -> Brave -> DuckDuckGo');
    const results = await performSearch({ query, max_results: maxResults, include_markdown: false });
    if (results.length === 0) {
        console.error('No results returned from any search engine.');
        console.error('Try rerunning with a residential network or manually solving any challenges in a browser.');
        process.exitCode = 1;
        return;
    }
    console.log(`Received ${results.length} results.`);
    results.forEach((result, index) => {
        console.log(`\n[${index + 1}] ${result.title}`);
        console.log(result.url);
        if (result.summary) {
            console.log(result.summary);
        } else if (result.snippet) {
            console.log(result.snippet);
        }
    });
};

main().catch(error => {
    console.error('Failed to perform search:', error);
    process.exitCode = 1;
});
