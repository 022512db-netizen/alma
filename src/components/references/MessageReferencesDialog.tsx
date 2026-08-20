import useSWR from 'swr';
import { ArrowRight, Link2, MessageSquareText } from 'lucide-react';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { useI18n } from '@/hooks';
import { referencesApiClient, type ReferenceRelated } from '@/services';
import type { ReferenceBacklink } from '@/lib/references/core';
import { ReferenceKindIcon } from './referenceKindIcon';
import { useOpenReference } from './useOpenReference';

interface MessageReferencesDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    /** The message's slot URI (alma://thread/<t>/message/<slot>). */
    messageUri: string;
    currentThreadId?: string | null;
}

/**
 * "Who references this message" — the target-end discovery surface. Shows the
 * messages that @-mention this one (backlinks) and any manual/body relations
 * (related), so a linked message no longer looks unrelated from its own side.
 */
export function MessageReferencesDialog({ open, onOpenChange, messageUri, currentThreadId }: MessageReferencesDialogProps) {
    const { t } = useI18n();
    const openReference = useOpenReference();
    const { data: backlinks } = useSWR<ReferenceBacklink[]>(
        open ? ['msg-refs-backlinks', messageUri] : null,
        () => referencesApiClient.backlinks(messageUri, 50),
        {
            revalidateOnFocus: false,
        }
    );
    const { data: related } = useSWR<ReferenceRelated[]>(open ? ['msg-refs-related', messageUri] : null, () => referencesApiClient.related(messageUri), {
        revalidateOnFocus: false,
    });

    const empty = (backlinks?.length ?? 0) === 0 && (related?.length ?? 0) === 0;
    const go = (uri: string) => {
        onOpenChange(false);
        void openReference(uri);
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <DialogContent className="max-w-[480px] gap-0 p-0">
                <DialogHeader className="px-6 pb-2 pt-6">
                    <DialogTitle className="flex items-center gap-2 text-sm font-medium">
                        <Link2 size={15} />
                        {t('references.messageRefs.title')}
                    </DialogTitle>
                </DialogHeader>
                <div className="max-h-[400px] overflow-y-auto px-4 pb-4">
                    {empty && backlinks && related && <div className="py-8 text-center text-sm text-muted-foreground">{t('references.messageRefs.empty')}</div>}

                    {related && related.length > 0 && (
                        <section className="mb-2">
                            <div className="px-2 py-1 text-[10px] font-medium uppercase tracking-wide text-muted-foreground/70">
                                {t('references.chip.related')}
                            </div>
                            {related.map(r => (
                                <button
                                    key={`${r.uri}-${r.source}`}
                                    type="button"
                                    onClick={() => go(r.uri)}
                                    className="flex w-full items-center gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-muted"
                                >
                                    <span className="text-muted-foreground">
                                        {r.direction === 'out' ? (
                                            <ArrowRight size={13} />
                                        ) : (
                                            <span className="inline-block rotate-180">
                                                <ArrowRight size={13} />
                                            </span>
                                        )}
                                    </span>
                                    <ReferenceKindIcon kind={r.kind} className="shrink-0 text-muted-foreground" />
                                    <span className={`min-w-0 flex-1 truncate ${r.exists ? '' : 'line-through opacity-60'}`}>{r.title}</span>
                                    <span className="shrink-0 text-[10px] uppercase tracking-wide text-muted-foreground/60">{r.source}</span>
                                </button>
                            ))}
                        </section>
                    )}

                    {backlinks && backlinks.length > 0 && (
                        <section>
                            <div className="px-2 py-1 text-[10px] font-medium uppercase tracking-wide text-muted-foreground/70">
                                {t('references.messageRefs.mentionedBy')}
                            </div>
                            {backlinks.map(b => (
                                <button
                                    key={b.fromUri}
                                    type="button"
                                    onClick={() => go(b.fromUri)}
                                    className="flex w-full items-start gap-2 rounded-sm px-2 py-1.5 text-left text-sm hover:bg-muted"
                                >
                                    <MessageSquareText size={14} className="mt-0.5 shrink-0 text-muted-foreground" />
                                    <span className="min-w-0 flex-1">
                                        <span className="block truncate font-medium">
                                            {b.threadTitle ?? b.threadId}
                                            {currentThreadId && b.threadId === currentThreadId && (
                                                <span className="ml-1 font-normal text-muted-foreground">· {t('references.chip.thisThread')}</span>
                                            )}
                                        </span>
                                        <span className="block truncate text-xs text-muted-foreground">{b.excerpt}</span>
                                    </span>
                                </button>
                            ))}
                        </section>
                    )}
                </div>
            </DialogContent>
        </Dialog>
    );
}
