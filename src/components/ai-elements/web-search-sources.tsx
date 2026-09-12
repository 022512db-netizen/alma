'use client';

import { memo, useCallback } from 'react';
import { Sources, SourcesTrigger, SourcesContent, Source } from './source';
import { getFaviconUrl, getHostname } from '@/lib/webSearchUtils';
import type { WebSearchResultItem } from '@/types/chat';
import { ExternalLink } from 'lucide-react';
import { useOpenHttpLink } from '@/hooks/useOpenHttpLink';

export interface WebSearchSourcesProps {
    results: WebSearchResultItem[];
    className?: string;
}

export const WebSearchSources = memo(function WebSearchSources({ results, className }: WebSearchSourcesProps) {
    const openHttpLink = useOpenHttpLink();
    const handleLinkClick = useCallback(
        (e: React.MouseEvent<HTMLAnchorElement>, url: string) => {
            e.preventDefault();
            openHttpLink(url, e);
        },
        [openHttpLink]
    );

    if (!results.length) {
        return null;
    }

    return (
        <Sources className={className}>
            <SourcesTrigger count={results.length} />
            <SourcesContent>
                {results.map((result, index) => (
                    <Source key={`${result.url}-${index}`} href={result.url} title={result.title} onClick={e => handleLinkClick(e, result.url)}>
                        <div className="flex items-center gap-2 group">
                            <img
                                src={getFaviconUrl(result.url)}
                                alt=""
                                className="w-4 h-4 shrink-0"
                                onError={e => {
                                    (e.target as HTMLImageElement).style.display = 'none';
                                }}
                            />
                            <span className="font-medium truncate max-w-[300px]">{result.title}</span>
                            <span className="text-muted-foreground text-xs shrink-0">({getHostname(result.url)})</span>
                            <ExternalLink className="w-3 h-3 opacity-0 group-hover:opacity-100 transition-opacity shrink-0" />
                        </div>
                    </Source>
                ))}
            </SourcesContent>
        </Sources>
    );
});
