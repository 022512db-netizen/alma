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
import { ArrowRight, FileText, Globe, Loader2, Pencil, Pin, PinOff, Settings2, SquareTerminal, Trash2, X } from 'lucide-react';
import { useSWRConfig } from 'swr';
import i18n from '@/lib/i18n';
import { cn } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import {
    AlertDialog,
    AlertDialogAction,
    AlertDialogCancel,
    AlertDialogContent,
    AlertDialogDescription,
    AlertDialogFooter,
    AlertDialogHeader,
    AlertDialogTitle,
} from '@/components/ui/alert-dialog';
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { activeMentionUriAtom, ephemeralMentionAtom, mentionTabsAtom } from '@/atoms/references';
import { resolveActiveMention } from '@/lib/mentionInspector';
import { referencesApiClient } from '@/services';
import type { ReferenceSurfaceAction, ResolvedReference } from '@/lib/references/core';
import { kindTutorial } from '@/lib/references/tutorials';
import { Streamdown } from 'streamdown';
import { toast } from 'sonner';
import { useSurfaceAction } from '@/components/references/useSurfaceAction';
import { MentionThreadView } from './MentionThreadView';

const SURFACE_ICONS: Record<ReferenceSurfaceAction['surface'], typeof Globe> = {
    'terminal-ssh': SquareTerminal,
    settings: Settings2,
    files: FileText,
    browser: Globe,
    route: ArrowRight,
};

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
        () =>
            ephemeral && !attached.some(t => t.token.uri === ephemeral.uri) ? [...attached, { token: ephemeral, pinned: false, attached: false }] : attached,
        [attached, ephemeral]
    );
    const activeUri = useMemo(() => resolveActiveMention(tabs, requested), [tabs, requested]);
    const active = tabs.find(t => t.token.uri === activeUri) ?? null;

    const [resolved, setResolved] = useState<ResolvedReference | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [renameOpen, setRenameOpen] = useState(false);
    const [renameValue, setRenameValue] = useState('');
    const [renaming, setRenaming] = useState(false);
    const [deleteOpen, setDeleteOpen] = useState(false);
    const [deleting, setDeleting] = useState(false);
    const { mutate } = useSWRConfig();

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
    const isThread = resolved?.kind === 'thread';

    const handleRename = async () => {
        if (!activeUri || resolved?.kind !== 'snippet' || renaming) return;
        setRenaming(true);
        setError(null);
        try {
            await referencesApiClient.renameSnippet(resolved.id, renameValue.trim() || null);
            const fresh = await referencesApiClient.resolve(activeUri, { full: true, threadId });
            setResolved(fresh);
            setTabs(prev => prev.map(tab => (tab.token.uri === activeUri ? { ...tab, token: { ...tab.token, label: fresh.title } } : tab)));
            setEphemeral(prev => (prev?.uri === activeUri ? { ...prev, label: fresh.title } : prev));
            void mutate(key => Array.isArray(key) && (key[0] === 'reference-picker' || (key[0] === 'reference-resolve' && key[1] === activeUri)), undefined, {
                revalidate: true,
            });
            setRenameOpen(false);
            toast.success(i18n.t('references.renameSnippet.saved'));
        } catch (e) {
            const message = e instanceof Error ? e.message : String(e);
            setError(message);
            toast.error(message);
        } finally {
            setRenaming(false);
        }
    };

    // A snippet that should never have existed (the tray's 「升级为 @」 is easy
    // to hit by accident) goes away from here too: the row leaves the strip,
    // and the picker / chips re-resolve so nothing keeps advertising it.
    const handleDelete = async () => {
        if (!activeUri || resolved?.kind !== 'snippet' || deleting) return;
        setDeleting(true);
        try {
            await referencesApiClient.deleteSnippet(resolved.id);
            const uri = activeUri;
            if (ephemeral?.uri === uri) setEphemeral(null);
            setTabs(prev => prev.filter(tab => tab.token.uri !== uri));
            void mutate(key => Array.isArray(key) && (key[0] === 'reference-picker' || (key[0] === 'reference-resolve' && key[1] === uri)), undefined, {
                revalidate: true,
            });
            setDeleteOpen(false);
            toast.success(i18n.t('references.deleteSnippet.deleted'), { description: resolved.title });
        } catch (e) {
            const message = e instanceof Error ? e.message : String(e);
            setError(message);
            toast.error(message);
        } finally {
            setDeleting(false);
        }
    };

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
                                        setTabs(prev =>
                                            prev.some(t => t.token.uri === tab.token.uri)
                                                ? prev
                                                : [...prev, { token: tab.token, pinned: true, attached: false }]
                                        );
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
                            {/* Only a tab the draft is not holding can be closed here.
                                Closing one whose `@` is still in the draft used to
                                remove it from the strip and then have the next
                                attachment reconcile it straight back in. */}
                            {!tab.attached && (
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

            {/* Text here takes the same selection toolbar as a message (引用 /
                加入参考 / 快捷提问 — SelectionReferenceToolbar). */}
            <div data-selection-source="mentions" className="min-h-0 flex-1 overflow-y-auto px-4 py-3">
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
                            <div className="flex items-center gap-1.5">
                                <h3 className="min-w-0 truncate text-sm font-semibold text-foreground">{resolved.title}</h3>
                                {resolved.kind === 'snippet' ? (
                                    <button
                                        type="button"
                                        className="shrink-0 rounded p-1 text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                                        aria-label={i18n.t('references.renameSnippet.action')}
                                        title={i18n.t('references.renameSnippet.action')}
                                        onClick={() => {
                                            setRenameValue(resolved.title);
                                            setRenameOpen(true);
                                        }}
                                    >
                                        <Pencil className="size-3.5" />
                                    </button>
                                ) : null}
                                {resolved.kind === 'snippet' ? (
                                    <button
                                        type="button"
                                        className="shrink-0 rounded p-1 text-muted-foreground transition-colors hover:bg-muted hover:text-destructive"
                                        aria-label={i18n.t('references.deleteSnippet.action')}
                                        title={i18n.t('references.deleteSnippet.action')}
                                        onClick={() => setDeleteOpen(true)}
                                    >
                                        <Trash2 className="size-3.5" />
                                    </button>
                                ) : null}
                            </div>
                            {resolved.subtitle && !isThread && <p className="mt-0.5 text-xs text-muted-foreground">{resolved.subtitle}</p>}
                        </div>

                        {/* Workbench-surface actions: @ answers "which object", these
                            buttons answer "what to do with it" — and route straight to
                            the RIGHT Alma surface (Terminal, Settings, editor, browser)
                            so the work continues inside Alma. */}
                        {!isThread && <SurfaceActionRow resolved={resolved} />}

                        {/* `summary` and `body` are written for the model (counts,
                            ISO stamps, evidence rules). A thread gets its own
                            reading instead of that dump. */}
                        {isThread && <MentionThreadView resolved={resolved} actions={<SurfaceActionRow resolved={resolved} />} />}

                        {resolved.summary && !isThread && <p className="text-xs leading-relaxed text-muted-foreground">{resolved.summary}</p>}

                        {/* A functional object's tab is a lesson, not a label: what it
                            is, when it applies, how to ask for it in plain language,
                            what it may touch and what it will ask before doing. */}
                        {tutorial && (
                            <div className="prose prose-sm dark:prose-invert max-w-none text-sm [&_h2]:mt-4 [&_h2]:text-sm [&_h2]:font-semibold [&_li]:my-0.5 [&_p]:my-1">
                                <Streamdown>{tutorial}</Streamdown>
                            </div>
                        )}

                        {resolved.body && !isThread && (
                            <div className="rounded-lg border border-border/60 bg-muted/20 p-3">
                                <pre className="max-h-[50vh] overflow-auto whitespace-pre-wrap break-words font-mono text-[11px] leading-relaxed text-foreground/90">
                                    {resolved.body}
                                </pre>
                            </div>
                        )}
                    </div>
                )}
            </div>

            <Dialog open={renameOpen} onOpenChange={open => !renaming && setRenameOpen(open)}>
                <DialogContent className="max-w-[420px]">
                    <DialogHeader>
                        <DialogTitle>{i18n.t('references.renameSnippet.title')}</DialogTitle>
                    </DialogHeader>
                    <div className="space-y-1.5 px-6 py-2">
                        <label className="text-xs font-medium text-muted-foreground">{i18n.t('references.snippetDialog.nameLabel')}</label>
                        <Input
                            autoFocus
                            value={renameValue}
                            maxLength={80}
                            onChange={event => setRenameValue(event.target.value)}
                            placeholder={i18n.t('references.renameSnippet.placeholder')}
                            onKeyDown={event => {
                                if (event.key === 'Enter' && !event.nativeEvent.isComposing) void handleRename();
                            }}
                        />
                        <p className="text-xs text-muted-foreground">{i18n.t('references.renameSnippet.hint')}</p>
                    </div>
                    <DialogFooter>
                        <Button variant="ghost" disabled={renaming} onClick={() => setRenameOpen(false)}>
                            {i18n.t('common.cancel')}
                        </Button>
                        <Button disabled={renaming} onClick={() => void handleRename()}>
                            {renaming ? <Loader2 className="mr-1 size-3.5 animate-spin" /> : null}
                            {i18n.t('common.save')}
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>

            <AlertDialog open={deleteOpen} onOpenChange={open => !deleting && setDeleteOpen(open)}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{i18n.t('references.deleteSnippet.title')}</AlertDialogTitle>
                        <AlertDialogDescription>{i18n.t('references.deleteSnippet.description', { title: resolved?.title ?? '' })}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel disabled={deleting}>{i18n.t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            disabled={deleting}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                            onClick={e => {
                                e.preventDefault();
                                void handleDelete();
                            }}
                        >
                            {deleting ? <Loader2 className="mr-1 size-3.5 animate-spin" /> : null}
                            {i18n.t('references.deleteSnippet.confirm')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
});

MentionInspector.displayName = 'MentionInspector';

function SurfaceActionRow({ resolved }: { resolved: ResolvedReference }) {
    const runSurfaceAction = useSurfaceAction();
    const actions = resolved.surfaceActions ?? [];
    if (!actions.length) return null;

    return (
        <div className="flex flex-wrap gap-1.5">
            {actions.map(action => {
                const Icon = SURFACE_ICONS[action.surface] ?? ArrowRight;
                const label = i18n.t(`references.surfaceActions.${action.labelKey}`, { defaultValue: action.labelKey });
                return (
                    <button
                        key={`${action.surface}-${action.labelKey}`}
                        type="button"
                        onClick={() => void runSurfaceAction(action, resolved)}
                        className="inline-flex items-center gap-1.5 rounded-md border border-border/70 bg-background px-2.5 py-1 text-xs text-foreground/80 transition-colors hover:bg-muted hover:text-foreground"
                    >
                        <Icon className="size-3.5 text-muted-foreground" />
                        {label}
                    </button>
                );
            })}
        </div>
    );
}
