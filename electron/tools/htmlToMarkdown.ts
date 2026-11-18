import { createRequire } from 'node:module';

const _require = createRequire(import.meta.url);
const TurndownService: typeof import('turndown') = _require('turndown');
const turndown = new TurndownService({
    codeBlockStyle: 'fenced',
    headingStyle: 'atx',
});
const { gfm } = _require('turndown-plugin-gfm') as {
    gfm: Parameters<(typeof turndown)['use']>[0];
};
turndown.use(gfm);

/**
 * BrowserRead's and ChromeRelayRead's HTML → Markdown: Turndown (fenced, atx)
 * with gfm, trailing spaces trimmed and blank runs folded. The Go turn's copy
 * (server-go/internal/htmlmd) is pinned to it by htmlToMarkdown.go.test.ts.
 */
export const htmlToMarkdown = (html: string): string => {
    const markdown = turndown.turndown(html);
    return markdown
        .split('\n')
        .map((line: string) => line.trimEnd())
        .join('\n')
        .replace(/\n{3,}/g, '\n\n')
        .trim();
};
