'use client';

import { memo, useCallback } from 'react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { getFaviconUrl, getHostname, cleanCitationText } from '@/lib/webSearchUtils';
import type { WebSearchResultItem } from '@/types/chat';
import { cn } from '@/lib/utils';

export interface CitationPopoverProps {
    index: number;
    source: WebSearchResultItem;
    className?: string;
}

export const CitationPopover = memo(function CitationPopover({ index, source, className }: CitationPopoverProps) {
    const handleLinkClick = useCallback(
        (e: React.MouseEvent<HTMLAnchorElement | HTMLDivElement>) => {
            e.preventDefault();
            e.stopPropagation();
            window.systemFile?.openExternal(source.url).catch(err => {
                console.error('Failed to open external URL:', err);
            });
        },
        [source.url]
    );

    return (
        <Popover>
            <PopoverTrigger asChild>
                <button
                    type="button"
                    className={cn(
                        'inline-flex items-center justify-center',
                        'size-5 rounded-full text-xs font-medium',
                        'bg-primary/10 text-primary hover:bg-primary/20',
                        'transition-colors cursor-pointer',
                        'align-baseline -translate-y-0.5',
                        'ml-1',
                        className
                    )}
                >
                    {index}
                </button>
            </PopoverTrigger>
            <PopoverContent className="w-80 p-0" align="start" side="top" sideOffset={4}>
                <div
                    className="p-3 cursor-pointer hover:bg-muted/50 transition-colors"
                    onClick={handleLinkClick}
                    role="button"
                    tabIndex={0}
                    onKeyDown={e => {
                        if (e.key === 'Enter' || e.key === ' ') {
                            handleLinkClick(e as unknown as React.MouseEvent<HTMLDivElement>);
                        }
                    }}
                >
                    {/* Header with favicon and hostname */}
                    <div className="flex items-center gap-2 mb-2">
                        <img
                            src={getFaviconUrl(source.url)}
                            alt=""
                            className="w-4 h-4 shrink-0"
                            onError={e => {
                                (e.target as HTMLImageElement).style.display = 'none';
                            }}
                        />
                        <span className="text-xs text-muted-foreground truncate">{getHostname(source.url)}</span>
                    </div>

                    {/* Title */}
                    <h4 className="font-medium text-sm leading-tight mb-1 line-clamp-2 hover:underline">{source.title}</h4>

                    {/* Summary or snippet (cleaned of raw markdown / compaction markers) */}
                    {(() => {
                        const preview = cleanCitationText(source.summary || source.snippet);
                        return preview ? <p className="text-xs text-muted-foreground line-clamp-3">{preview}</p> : null;
                    })()}
                </div>
            </PopoverContent>
        </Popover>
    );
});

export interface CitationBadgeProps {
    indices: number[];
    sources: Map<number, WebSearchResultItem>;
    className?: string;
}

/**
 * Renders multiple citation badges when multiple indices are referenced (e.g., [1,2,3])
 */
export const CitationBadges = memo(function CitationBadges({ indices, sources, className }: CitationBadgeProps) {
    const validCitations = indices.filter(i => sources.has(i));

    if (validCitations.length === 0) {
        return null;
    }

    return (
        <span className={cn('inline-flex items-center gap-1.5', className)}>
            {validCitations.map(index => {
                const source = sources.get(index);
                if (!source) return null;
                return <CitationPopover key={index} index={index} source={source} />;
            })}
        </span>
    );
});
