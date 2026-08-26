/**
 * The `@` inspector: what you attached, before you send it.
 *
 * The picker finds objects; this page shows the ones that were actually
 * attached. Browsing candidates deliberately changes nothing here — the page
 * stays empty until a reference really enters the draft, so a tab appearing IS
 * the proof that the object went in. Deleting the token closes its tab again.
 *
 * Content objects show their content. Functional objects show what they are and
 * how to use them, which is the part a user otherwise has to leave the
 * conversation to find out — and it resolves locally, so it can be read before
 * any model is connected and without spending anything.
 */
import { memo, useEffect, useMemo, useState } from 'react';
import { useAtom } from 'jotai';
import { Loader2, Pin, PinOff, X } from 'lucide-react';
import i18n from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { activeMentionUriAtom, ephemeralMentionAtom, mentionTabsAtom } from '@/atoms/references';
import { resolveActiveMention } from '@/lib/mentionInspector';
import { referencesApiClient } from '@/services';
import type { ResolvedReference } from '@/lib/references/core';
import { kindTutorial } from '@/lib/references/tutorials';
import { Streamdown } from 'streamdown';

interface MentionInspectorProps {
    threadId?: string | null;
}

export const MentionInspector = memo(function MentionInspector({ threadId }: MentionInspectorProps) {
    const [attached, setTabs] = useAtom(mentionTabsAtom);
    const [ephemeral, setEphemeral] = useAtom(ephemeralMentionAtom);
    const [requested, setRequested] = useAtom(activeMentionUriAtom);
    // A reference opened from a sent message joins the strip as a reading tab.
    // It is deliberately NOT in mentionTabsAtom: that list is the draft's, and
    // reading something must never look like attaching it.
    const tabs = useMemo(
        () => (ephemeral && !attached.some(t => t.token.uri === ephemeral.uri) ? [...attached, { token: ephemeral, pinned: false }] : attached),
        [attached, ephemeral]
    );
    const activeUri = useMemo(() => resolveActiveMention(tabs, requested), [tabs, requested]);
    const active = tabs.find(t => t.token.uri === activeUri) ?? null;

    const [resolved, setResolved] = useState<ResolvedReference | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        if (!activeUri) {
            setResolved(null);
            return;
        }
        let cancelled = false;
        setLoading(true);
        setError(null);
        referencesApiClient
            .resolve(activeUri, { full: true, threadId })
            .then(r => {
                if (!cancelled) setResolved(r);
            })
            .catch(e => {
                if (!cancelled) setError(e instanceof Error ? e.message : String(e));
            })
            .finally(() => {
                if (!cancelled) setLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, [activeUri, threadId]);

    // Nothing attached yet: the page exists (a bare `@` armed it) but says so
    // rather than previewing whatever the picker happens to be hovering.
    if (!tabs.length) {
        return <div className="flex h-full items-center justify-center px-6 text-center text-sm text-muted-foreground">{i18n.t('mentions.emptyHint')}</div>;
    }

    const tutorial = active ? kindTutorial(active.token.kind) : null;

    return (
        <div className="flex h-full flex-col">
            {/* Tab strip — one tab per object actually attached to the draft. */}
            <div className="flex shrink-0 items-center gap-1 overflow-x-auto border-b border-border/60 px-2 py-1">
                {tabs.map(tab => {
                    const isActive = tab.token.uri === activeUri;
                    return (
                        <div
                            key={tab.token.uri}
                            className={cn(
                                'group flex max-w-[180px] shrink-0 items-center gap-1 rounded-md px-2 py-1 text-xs transition-colors',
                                isActive ? 'bg-muted text-foreground' : 'text-muted-foreground hover:bg-muted/50 hover:text-foreground'
                            )}
                        >
                            <button type="button" onClick={() => setRequested(tab.token.uri)} className="truncate text-left">
                                {tab.token.label}
                            </button>
                            <button
                                type="button"
                                onClick={() => {
                                    // Pinning something you were merely reading is
                                    // what makes it stay — and still attaches
                                    // nothing to any message.
                                    if (ephemeral?.uri === tab.token.uri) {
                                        setEphemeral(null);
                                        setTabs(prev => (prev.some(t => t.token.uri === tab.token.uri) ? prev : [...prev, { token: tab.token, pinned: true }]));
                                        return;
                                    }
                                    setTabs(prev => prev.map(t => (t.token.uri === tab.token.uri ? { ...t, pinned: !t.pinned } : t)));
                                }}
                                aria-label={tab.pinned ? i18n.t('mentions.unpin') : i18n.t('mentions.pin')}
                                title={i18n.t('mentions.pinHint')}
                                className={cn('shrink-0 opacity-0 transition-opacity group-hover:opacity-100', tab.pinned && 'opacity-100')}
                            >
                                {tab.pinned ? <Pin className="size-3" /> : <PinOff className="size-3" />}
                            </button>
                            {(tab.pinned || ephemeral?.uri === tab.token.uri) && (
                                <button
                                    type="button"
                                    onClick={() => {
                                        if (ephemeral?.uri === tab.token.uri) setEphemeral(null);
                                        setTabs(prev => prev.filter(t => t.token.uri !== tab.token.uri));
                                    }}
                                    aria-label={i18n.t('common.close')}
                                    className="shrink-0 opacity-0 transition-opacity group-hover:opacity-100"
                                >
                                    <X className="size-3" />
                                </button>
                            )}
                        </div>
                    );
                })}
            </div>

            <div className="min-h-0 flex-1 overflow-y-auto px-4 py-3">
                {loading && (
                    <div className="flex items-center gap-2 text-xs text-muted-foreground">
                        <Loader2 className="size-3 animate-spin" />
                        {i18n.t('common.loading')}
                    </div>
                )}
                {error && <p className="text-xs text-destructive">{error}</p>}

                {resolved && !loading && (
                    <div className="space-y-3">
                        <div>
                            <h3 className="text-sm font-semibold text-foreground">{resolved.title}</h3>
                            {resolved.subtitle && <p className="mt-0.5 text-xs text-muted-foreground">{resolved.subtitle}</p>}
                        </div>

                        {resolved.summary && <p className="text-xs leading-relaxed text-muted-foreground">{resolved.summary}</p>}

                        {/* A functional object's tab is a lesson, not a label: what it
                            is, when it applies, how to ask for it in plain language,
                            what it may touch and what it will ask before doing. */}
                        {tutorial && (
                            <div className="prose prose-sm dark:prose-invert max-w-none text-sm [&_h2]:mt-4 [&_h2]:text-sm [&_h2]:font-semibold [&_li]:my-0.5 [&_p]:my-1">
                                <Streamdown>{tutorial}</Streamdown>
                            </div>
                        )}

                        {resolved.body && (
                            <div className="rounded-lg border border-border/60 bg-muted/20 p-3">
                                <p className="mb-1 text-[10px] uppercase tracking-wide text-muted-foreground">{i18n.t('mentions.contentLabel')}</p>
                                <pre className="max-h-[50vh] overflow-auto whitespace-pre-wrap break-words font-mono text-[11px] leading-relaxed text-foreground/90">
                                    {resolved.body}
                                </pre>
                            </div>
                        )}
                    </div>
                )}
            </div>
        </div>
    );
});

MentionInspector.displayName = 'MentionInspector';
