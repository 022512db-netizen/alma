/** @vitest-environment jsdom */

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { openHttpLink } = vi.hoisted(() => ({ openHttpLink: vi.fn() }));

vi.mock('@/hooks/useOpenHttpLink', () => ({
    useOpenHttpLink: () => openHttpLink,
}));

vi.mock('./source', () => ({
    Sources: ({ children }: React.PropsWithChildren) => <div>{children}</div>,
    SourcesTrigger: ({ count }: { count: number }) => <button type="button">Used {count} sources</button>,
    SourcesContent: ({ children }: React.PropsWithChildren) => <div>{children}</div>,
    Source: ({ children, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => <a {...props}>{children}</a>,
}));

vi.mock('@/components/ui/popover', () => ({
    Popover: ({ children }: React.PropsWithChildren) => <div>{children}</div>,
    PopoverTrigger: ({ children }: React.PropsWithChildren) => <>{children}</>,
    PopoverContent: ({ children }: React.PropsWithChildren) => <div>{children}</div>,
}));

import { CitationPopover } from './citation-popover';
import { WebSearchSources } from './web-search-sources';

const source = {
    title: 'Primary source',
    url: 'https://example.com/evidence',
    snippet: 'Evidence summary',
};

describe('web search source links', () => {
    let host: HTMLDivElement;
    let root: Root;

    beforeEach(() => {
        vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
        openHttpLink.mockReset();
        host = document.createElement('div');
        document.body.appendChild(host);
        root = createRoot(host);
    });

    afterEach(async () => {
        await act(async () => root.unmount());
        host.remove();
        vi.unstubAllGlobals();
    });

    it('routes result-list clicks through Alma built-in-browser navigation', async () => {
        await act(async () => root.render(<WebSearchSources results={[source]} />));

        const link = host.querySelector('a');
        expect(link).not.toBeNull();
        link?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true }));

        expect(openHttpLink).toHaveBeenCalledOnce();
        expect(openHttpLink.mock.calls[0][0]).toBe(source.url);
    });

    it('routes citation-card clicks through the same navigation policy', async () => {
        await act(async () => root.render(<CitationPopover index={1} source={source} />));

        const citationCard = host.querySelector('[role="button"][tabindex="0"]');
        expect(citationCard).not.toBeNull();
        citationCard?.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, metaKey: true }));

        expect(openHttpLink).toHaveBeenCalledOnce();
        expect(openHttpLink.mock.calls[0][0]).toBe(source.url);
        expect(openHttpLink.mock.calls[0][1].metaKey).toBe(true);
    });
});
