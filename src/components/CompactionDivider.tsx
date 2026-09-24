import { useState } from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { ChevronDown, FoldVertical } from 'lucide-react';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { GFM_OPTIONS } from '@/lib/markdownGfm';

interface CompactionDividerProps {
    compactedCount: number;
    savedTokens: number;
    summary: string;
}

/**
 * The in-thread "Context Compacted" divider. The summary used to hide in a
 * hover tooltip, which cannot scroll and vanishes the moment the pointer
 * moves — click-to-expand keeps the full summary readable in place.
 */
export function CompactionDivider({ compactedCount, savedTokens, summary }: CompactionDividerProps) {
    const { t } = useI18n();
    const [expanded, setExpanded] = useState(false);
    const hasSummary = summary.trim().length > 0;

    return (
        <div className="flex flex-col items-center py-4 px-4">
            <button
                type="button"
                onClick={() => hasSummary && setExpanded(v => !v)}
                className={cn(
                    'flex items-center gap-3 px-4 py-2 rounded-full bg-muted/50 border border-border/50 text-xs text-muted-foreground transition-colors',
                    hasSummary && 'cursor-pointer hover:bg-muted/80 hover:text-foreground/80'
                )}
            >
                <span className="flex items-center gap-1.5">
                    <FoldVertical className="size-3 text-primary" />
                    <span>{t('chat.autoCompact.indicatorTitle')}</span>
                </span>
                <span className="text-border">•</span>
                <span>{t('chat.autoCompact.indicatorMessages', { count: compactedCount })}</span>
                {savedTokens > 0 && (
                    <>
                        <span className="text-border">•</span>
                        <span>{t('chat.autoCompact.indicatorTokens', { saved: savedTokens.toLocaleString() })}</span>
                    </>
                )}
                {hasSummary && <ChevronDown className={cn('size-3 transition-transform', expanded && 'rotate-180')} />}
            </button>

            {expanded && hasSummary && (
                <div className="mt-2 w-full max-w-2xl rounded-lg border border-border/50 bg-muted/20 px-4 py-3 max-h-80 overflow-y-auto text-left">
                    <div className="prose prose-xs dark:prose-invert prose-headings:text-sm prose-headings:font-semibold prose-headings:mt-2 prose-headings:mb-1 prose-p:my-1 prose-ul:my-1 prose-li:my-0.5 max-w-none">
                        <ReactMarkdown remarkPlugins={[[remarkGfm, GFM_OPTIONS]]}>{summary}</ReactMarkdown>
                    </div>
                </div>
            )}
        </div>
    );
}
