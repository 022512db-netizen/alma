import { memo, useCallback, useState, type MouseEvent } from 'react';
import useSWR from 'swr';
import { useSetAtom } from 'jotai';
import { ArrowUpRight, AtSign, Copy, Link2 } from 'lucide-react';
import { toast } from 'sonner';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { referencesApiClient } from '@/services';
import { makeReferenceInsert, pendingReferenceInsertAtom } from '@/atoms/references';
import { REFERENCE_KIND_META, parseReferenceUri, type ReferenceBacklink, type ResolvedReference } from '@/lib/references/core';
import { ReferenceKindIcon } from './referenceKindIcon';
import { useOpenReference } from './useOpenReference';

export interface ReferenceChipProps {
    uri: string;
    label?: string;
    className?: string;
    /** 'inline' (user bubble) or 'card' (assistant markdown link). */
    variant?: 'inline' | 'card';
    /** Show the hover card with summary + backlinks. Default true. */
    interactive?: boolean;
    /** Thread the chip is rendered in — lets the hover card hide self-backlinks. */
    currentThreadId?: string | null;
}

function useResolved(uri: string, enabled: boolean) {
    return useSWR<ResolvedReference>(enabled ? ['reference-resolve', uri] : null, () => referencesApiClient.resolve(uri), {
        revalidateOnFocus: false,
        dedupingInterval: 10000,
    });
}

function useBacklinks(uri: string, enabled: boolean) {
    return useSWR<ReferenceBacklink[]>(enabled ? ['reference-backlinks', uri] : null, () => referencesApiClient.backlinks(uri, 8), {
        revalidateOnFocus: false,
        dedupingInterval: 5000,
    });
}

/**
 * An inline mention of an Alma object. Renders as a compact badge; hovering
 * opens a card with the resolved summary, who else mentions it (backlinks),
 * and actions (open, insert into composer, copy URI). Clicking opens it.
 */
export const ReferenceChip = memo(function ReferenceChip({
    uri,
    label,
    className,
    variant = 'inline',
    interactive = true,
    currentThreadId,
}: ReferenceChipProps) {
    const { t } = useI18n();
    const parsed = parseReferenceUri(uri);
    const [hoverOpen, setHoverOpen] = useState(false);
    const openReference = useOpenReference();
    const setPendingInsert = useSetAtom(pendingReferenceInsertAtom);
    // Resolve eagerly when there is no label to show (assistant links often carry just the URI).
    const { data: resolved, isLoading } = useResolved(uri, interactive && (hoverOpen || !label));
    const { data: backlinks } = useBacklinks(uri, interactive && hoverOpen);

    const displayLabel = label || resolved?.title || parsed?.id || uri;
    const kind = parsed?.kind ?? 'file';
    const missing = resolved ? !resolved.exists : false;

    const handleClick = useCallback(
        (e: MouseEvent) => {
            e.preventDefault();
            e.stopPropagation();
            void openReference(resolved ?? uri);
        },
        [openReference, resolved, uri]
    );

    const handleInsert = useCallback(() => {
        setPendingInsert(makeReferenceInsert({ label: displayLabel, uri, kind }));
        setHoverOpen(false);
    }, [setPendingInsert, displayLabel, uri, kind]);

    const handleCopy = useCallback(() => {
        void navigator.clipboard.writeText(`@[${displayLabel}](${uri})`);
        toast.success(t('references.chip.copied'));
    }, [displayLabel, uri, t]);

    if (!parsed) {
        return (
            <span className={cn('inline-flex items-center rounded bg-muted/50 px-1 text-xs text-muted-foreground line-through', className)}>
                @{label || uri}
            </span>
        );
    }

    const chip = (
        <span
            role="link"
            tabIndex={0}
            onClick={handleClick}
            onKeyDown={e => {
                if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    void openReference(resolved ?? uri);
                }
            }}
            data-reference-uri={uri}
            data-reference-kind={kind}
            className={cn(
                'inline-flex max-w-full cursor-pointer select-none items-center gap-1 align-baseline rounded-[4px] border px-1.5 py-px text-[0.92em] leading-[1.35] no-underline transition-colors',
                variant === 'inline'
                    ? 'border-current/25 bg-current/[0.08] text-current hover:bg-current/[0.14]'
                    : 'border-border/60 bg-muted/40 text-foreground hover:border-border hover:bg-muted',
                missing && 'line-through opacity-60',
                className
            )}
        >
            <ReferenceKindIcon kind={kind} size={12} className="shrink-0 opacity-80" />
            <span className="truncate">{displayLabel}</span>
        </span>
    );

    if (!interactive) return chip;

    const visibleBacklinks = (backlinks ?? []).slice(0, 5);
    const kindLabel = t(`references.kinds.${kind}`, { defaultValue: REFERENCE_KIND_META[kind].label });

    return (
        <HoverCard open={hoverOpen} onOpenChange={setHoverOpen} openDelay={350} closeDelay={150}>
            <HoverCardTrigger asChild>{chip}</HoverCardTrigger>
            <HoverCardContent align="start" sideOffset={6} className="w-[340px] p-0 text-foreground">
                <div className="px-3 pt-3 pb-2">
                    <div className="flex items-center gap-1.5 text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
                        <ReferenceKindIcon kind={kind} size={11} />
                        <span>{kindLabel}</span>
                        {missing && (
                            <span className="ml-auto rounded bg-destructive/10 px-1 text-destructive normal-case tracking-normal">
                                {t('references.chip.missing')}
                            </span>
                        )}
                    </div>
                    <div className="mt-1 truncate text-sm font-medium">{resolved?.title ?? displayLabel}</div>
                    {resolved?.subtitle && <div className="mt-0.5 truncate text-xs text-muted-foreground">{resolved.subtitle}</div>}
                    {isLoading && !resolved && <div className="mt-2 text-xs text-muted-foreground">{t('references.chip.loading')}</div>}
                    {resolved?.summary && <p className="mt-2 line-clamp-4 text-xs leading-relaxed text-muted-foreground">{resolved.summary}</p>}
                </div>
                {backlinks && (
                    <div className="border-t px-3 py-2">
                        <div className="flex items-center gap-1.5 text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
                            <Link2 size={11} />
                            <span>{t('references.chip.backlinks', { count: backlinks.length })}</span>
                        </div>
                        {visibleBacklinks.length === 0 ? (
                            <div className="mt-1 text-xs text-muted-foreground/70">{t('references.chip.noBacklinks')}</div>
                        ) : (
                            <ul className="mt-1 space-y-1">
                                {visibleBacklinks.map(b => (
                                    <li key={b.fromUri}>
                                        <button
                                            type="button"
                                            onClick={() => {
                                                setHoverOpen(false);
                                                void openReference(b.fromUri);
                                            }}
                                            className="w-full rounded-sm px-1 py-0.5 text-left text-xs hover:bg-muted"
                                        >
                                            <span className="block truncate font-medium">
                                                {b.threadTitle ?? b.threadId}
                                                {currentThreadId && b.threadId === currentThreadId && (
                                                    <span className="ml-1 font-normal text-muted-foreground">· {t('references.chip.thisThread')}</span>
                                                )}
                                            </span>
                                            <span className="block truncate text-muted-foreground">{b.excerpt}</span>
                                        </button>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </div>
                )}
                <div className="flex items-center gap-1 border-t px-2 py-1.5">
                    <Button variant="ghost" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={handleClick}>
                        <ArrowUpRight size={13} />
                        {t('references.chip.open')}
                    </Button>
                    <Button variant="ghost" size="sm" className="h-7 gap-1 px-2 text-xs" onClick={handleInsert}>
                        <AtSign size={13} />
                        {t('references.chip.insert')}
                    </Button>
                    <Button variant="ghost" size="icon-xs" className="ml-auto" onClick={handleCopy} aria-label={t('references.chip.copy')}>
                        <Copy size={13} />
                    </Button>
                </div>
            </HoverCardContent>
        </HoverCard>
    );
});
