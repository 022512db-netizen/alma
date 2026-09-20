import { memo, useCallback, useState, type MouseEvent, useContext } from 'react';
import useSWR from 'swr';
import { useSetAtom } from 'jotai';
import { X } from 'lucide-react';
import { toast } from 'sonner';
import { HoverCard, HoverCardContent, HoverCardTrigger } from '@/components/ui/hover-card';
import { Button } from '@/components/ui/button';
import { useI18n } from '@/hooks';
import { cn } from '@/lib/utils';
import { referencesApiClient } from '@/services';
import { makeReferenceInsert, pendingReferenceInsertAtom, ephemeralMentionAtom } from '@/atoms/references';
import { ArtifactWorkspaceContext } from '@/contexts/artifactWorkspaceContextDef';
import { type ReferenceRelated } from '@/services';
import { REFERENCE_KIND_META, parseReferenceUri, stripInlineReferences, type ReferenceBacklink, type ResolvedReference } from '@/lib/references/core';
import { referenceDragProps } from '@/lib/references/dragDrop';
import { ReferenceLinkDialog } from './ReferenceLinkDialog';
import { ReferenceKindIcon } from './referenceKindIcon';
import { referenceExcerpt, referenceFacts, threadGlimpse } from './referenceFacts';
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

function useRelated(uri: string, enabled: boolean) {
    return useSWR<ReferenceRelated[]>(enabled ? ['reference-related', uri] : null, () => referencesApiClient.related(uri), {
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
    const { t, getCurrentLanguage } = useI18n();
    const locale = getCurrentLanguage();
    const parsed = parseReferenceUri(uri);
    const [hoverOpen, setHoverOpen] = useState(false);
    const openReference = useOpenReference();
    const setPendingInsert = useSetAtom(pendingReferenceInsertAtom);
    // Resolve eagerly when there is no label to show (assistant links often carry just the URI).
    const [linkDialogOpen, setLinkDialogOpen] = useState(false);
    // A temporary reference resolves eagerly: whether it has expired is what
    // the chip itself must say in history (参考已过期), not only its hover card.
    const isScratch = parsed?.kind === 'scratch';
    const { data: resolved, isLoading } = useResolved(uri, interactive && (hoverOpen || !label || isScratch));
    const { data: backlinks } = useBacklinks(uri, interactive && hoverOpen);
    const { data: related, mutate: mutateRelated } = useRelated(uri, interactive && hoverOpen);

    const displayLabel = label || resolved?.title || parsed?.id || uri;
    const kind = parsed?.kind ?? 'file';
    const missing = resolved ? !resolved.exists : false;
    const expired = missing && isScratch && Boolean(resolved?.payload?.expired);

    // A reference in a SENT message re-opens its page for reading, rather than
    // navigating away from the conversation it is part of. Nothing is attached:
    // this is the same object, being read, and referencing it again is a
    // separate act the user performs in the composer.
    const setEphemeralMention = useSetAtom(ephemeralMentionAtom);
    const artifact = useContext(ArtifactWorkspaceContext);
    const handleClick = useCallback(
        (e: MouseEvent) => {
            e.preventDefault();
            e.stopPropagation();
            if (artifact) {
                setEphemeralMention({ label: displayLabel, uri, kind });
                artifact.setActiveTab('mentions');
                artifact.setIsOpen(true);
                return;
            }
            // No rail to open it in (compact layouts) — fall back to navigating.
            void openReference(resolved ?? uri);
        },
        [artifact, setEphemeralMention, displayLabel, uri, kind, openReference, resolved]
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
            data-reference-chip=""
            onClick={handleClick}
            onKeyDown={e => {
                if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault();
                    void openReference(resolved ?? uri);
                }
            }}
            data-reference-uri={uri}
            data-reference-kind={kind}
            // A chip in a sent message is a second source of drags, like a
            // sidebar row: onto the composer to mention it again, onto the
            // conversation to read it beside this one.
            {...referenceDragProps({ label: displayLabel, uri, kind })}
            className={cn(
                // An inline-flex box takes its baseline from its first item, and an
                // icon's baseline is its bottom edge, so with centred items the
                // label sat off the surrounding text's baseline by an amount that
                // moved with the font size. Baseline alignment with the icon opted
                // out (self-center) makes the label the baseline, so the chip's text
                // sits on the same line as the text around it at any size.
                'inline-flex max-w-full cursor-pointer select-none items-baseline gap-1 align-baseline rounded-[4px] border px-1.5 py-px text-[0.92em] leading-[1.35] no-underline transition-colors',
                variant === 'inline'
                    ? 'border-current/25 bg-current/[0.08] text-current hover:bg-current/[0.14]'
                    : 'border-border/60 bg-muted/40 text-foreground hover:border-border hover:bg-muted',
                missing && 'opacity-60',
                missing && !expired && 'line-through',
                className
            )}
        >
            <ReferenceKindIcon kind={kind} size={12} className="shrink-0 self-center opacity-80" />
            <span className={cn('truncate', expired && 'line-through')}>{displayLabel}</span>
            {expired && <span className="shrink-0 text-[0.85em]">· {t('references.chip.expired')}</span>}
        </span>
    );

    if (!interactive) return chip;

    const visibleBacklinks = (backlinks ?? []).slice(0, 5);
    const kindLabel = t(`references.kinds.${kind}`, { defaultValue: REFERENCE_KIND_META[kind].label });
    const title = stripInlineReferences(resolved?.title ?? displayLabel);
    // What kind of thing this is, then what is known about it — one quiet line.
    const facts = [
        kindLabel,
        ...referenceFacts(resolved, t, locale),
        missing ? t(expired ? 'references.chip.expired' : 'references.chip.missing') : null,
    ].filter(Boolean);
    const excerpt = referenceExcerpt(resolved);
    const glimpse = threadGlimpse(resolved);
    const rowButton = 'block w-full rounded-sm px-1.5 py-1 text-left text-xs hover:bg-muted';

    return (
        <HoverCard open={hoverOpen} onOpenChange={setHoverOpen} openDelay={350} closeDelay={150}>
            <HoverCardTrigger asChild>{chip}</HoverCardTrigger>
            <HoverCardContent align="start" sideOffset={6} className="w-[340px] p-0 text-foreground">
                <div className="px-4 pt-3 pb-3">
                    <div className="flex items-center gap-2">
                        <ReferenceKindIcon kind={kind} size={14} className="shrink-0 text-muted-foreground" />
                        <span className={cn('truncate text-sm text-foreground', missing && 'line-through')}>{title}</span>
                    </div>
                    <p className={cn('mt-1 truncate text-xs text-muted-foreground', missing && 'text-destructive')}>
                        {isLoading && !resolved ? t('references.chip.loading') : facts.join(' · ')}
                    </p>
                    {glimpse?.workspacePath && (
                        <p className="truncate text-xs text-muted-foreground" title={glimpse.workspacePath}>
                            {glimpse.workspacePath}
                        </p>
                    )}
                    {excerpt && <p className="mt-2 line-clamp-4 text-xs leading-relaxed text-muted-foreground">{excerpt}</p>}
                    {/* How it opened and where it stands — the two quotations
                        the model's summary carries, laid out as speech. */}
                    {(glimpse?.opening || glimpse?.latest) && (
                        <div className="mt-2 space-y-1.5 text-xs leading-relaxed">
                            {glimpse.opening && (
                                <p className="line-clamp-2 text-muted-foreground">
                                    <span className="text-foreground/80">{t('mentions.thread.you')} </span>
                                    {glimpse.opening}
                                </p>
                            )}
                            {glimpse.latest && (
                                <p className="line-clamp-2 text-muted-foreground">
                                    <span className="text-foreground/80">{t('mentions.thread.assistant')} </span>
                                    {glimpse.latest}
                                </p>
                            )}
                        </div>
                    )}
                </div>
                {backlinks && (
                    <div className="border-t border-border/60 px-2.5 py-2">
                        <p className="px-1.5 text-xs text-muted-foreground">
                            {visibleBacklinks.length === 0 ? t('references.chip.noBacklinks') : t('references.chip.backlinks', { count: backlinks.length })}
                        </p>
                        {visibleBacklinks.length > 0 && (
                            <ul className="mt-1">
                                {visibleBacklinks.map(b => (
                                    <li key={b.fromUri}>
                                        <button
                                            type="button"
                                            onClick={() => {
                                                setHoverOpen(false);
                                                void openReference(b.fromUri);
                                            }}
                                            className={rowButton}
                                        >
                                            <span className="block truncate text-foreground">
                                                {stripInlineReferences(b.threadTitle ?? b.threadId)}
                                                {currentThreadId && b.threadId === currentThreadId && (
                                                    <span className="text-muted-foreground"> · {t('references.chip.thisThread')}</span>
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
                {related && related.length > 0 && (
                    <div className="border-t border-border/60 px-2.5 py-2">
                        <p className="px-1.5 text-xs text-muted-foreground">{t('references.chip.related')}</p>
                        <ul className="mt-1">
                            {related.slice(0, 6).map(r => (
                                <li key={`${r.uri}-${r.source}`} className="group/related flex items-center">
                                    <button
                                        type="button"
                                        onClick={() => {
                                            setHoverOpen(false);
                                            void openReference(r.uri);
                                        }}
                                        className={cn(rowButton, 'flex min-w-0 flex-1 items-center gap-1.5')}
                                    >
                                        <ReferenceKindIcon kind={r.kind} size={12} className="shrink-0 text-muted-foreground" />
                                        <span className={cn('truncate', !r.exists && 'line-through opacity-60')}>{stripInlineReferences(r.title)}</span>
                                        <span className="text-muted-foreground">{r.direction === 'out' ? '→' : '←'}</span>
                                    </button>
                                    {r.source === 'manual' && (
                                        <button
                                            type="button"
                                            aria-label={t('references.link.remove')}
                                            className="shrink-0 rounded p-0.5 text-muted-foreground opacity-0 transition-opacity hover:text-destructive group-hover/related:opacity-100"
                                            onClick={async () => {
                                                try {
                                                    // outgoing manual edge is from this uri; incoming is from the other side.
                                                    if (r.direction === 'out') await referencesApiClient.unlink(uri, r.uri);
                                                    else await referencesApiClient.unlink(r.uri, uri);
                                                    void mutateRelated();
                                                } catch (err) {
                                                    toast.error(err instanceof Error ? err.message : String(err));
                                                }
                                            }}
                                        >
                                            <X size={12} />
                                        </button>
                                    )}
                                </li>
                            ))}
                        </ul>
                    </div>
                )}
                {/* Four verbs, same weight, packed left: nothing parked on the
                    far edge for the eye to snag on. */}
                <div className="flex items-center gap-0.5 border-t border-border/60 px-2 py-1.5">
                    {/* Clicking the chip reads the object in the rail; this is the
                        way to actually GO there (thread, message, file, settings). */}
                    <Button
                        variant="ghost"
                        size="sm"
                        className="h-7 px-2 text-xs"
                        onClick={() => {
                            setHoverOpen(false);
                            void openReference(resolved ?? uri);
                        }}
                    >
                        {t('references.chip.open')}
                    </Button>
                    <Button
                        variant="ghost"
                        size="sm"
                        className="h-7 px-2 text-xs"
                        onClick={() => {
                            setHoverOpen(false);
                            setLinkDialogOpen(true);
                        }}
                    >
                        {t('references.link.action')}
                    </Button>
                    <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={handleInsert}>
                        {t('references.chip.insert')}
                    </Button>
                    <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={handleCopy}>
                        {t('references.chip.copy')}
                    </Button>
                </div>
            </HoverCardContent>
            <ReferenceLinkDialog
                open={linkDialogOpen}
                onOpenChange={setLinkDialogOpen}
                fromUri={parsed.uri}
                fromTitle={resolved?.title ?? displayLabel}
                threadId={currentThreadId}
                onLinked={() => void mutateRelated()}
            />
        </HoverCard>
    );
});
