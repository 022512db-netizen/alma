import { useCallback, useEffect, useState } from 'react';
import { FolderPlus, X } from 'lucide-react';
import { useI18n } from '@/hooks';
import { threadBriefApiClient, type ProjectSuggestion } from '@/services';
import { newChatThreadManager as chatThreadManager } from '@/lib/newChatThreads';
import type { BroadcastMessage } from '@/types';
import { ProjectSuggestionDialog } from './ProjectSuggestionDialog';

/**
 * 项目建议 banner — the same restraint as RecipeReadyBanner: a quiet,
 * dismissible pill above the composer, never a modal that appears on its own.
 *
 * It shows only in a thread that is actually part of the suggestion, and its
 * main button just opens the draft card. Nothing is created, linked or moved
 * until the user confirms inside that card.
 */
export function ProjectSuggestionBanner({ threadId }: { threadId: string | null | undefined }) {
    const { t } = useI18n();
    const [suggestion, setSuggestion] = useState<ProjectSuggestion | null>(null);
    const [open, setOpen] = useState(false);

    // Rehydrate on thread open: a suggestion raised while the user was
    // elsewhere should still be waiting when they come back.
    useEffect(() => {
        setSuggestion(null);
        setOpen(false);
        if (!threadId) return;
        let cancelled = false;
        threadBriefApiClient
            .listSuggestions()
            .then(r => {
                if (cancelled) return;
                setSuggestion(r.suggestions.find(s => s.threadIds.includes(threadId)) ?? null);
            })
            .catch(() => {});
        return () => {
            cancelled = true;
        };
    }, [threadId]);

    useEffect(() => {
        if (!threadId) return;
        return chatThreadManager.addListener((message: BroadcastMessage) => {
            if (message.type !== 'project_suggestion') return;
            const data = message.data as ProjectSuggestion | undefined;
            if (!data?.threadIds?.includes(threadId)) return;
            setSuggestion(data);
        });
    }, [threadId]);

    const dismiss = useCallback(async () => {
        const current = suggestion;
        setSuggestion(null);
        if (current) await threadBriefApiClient.dismiss(current.id).catch(() => {});
    }, [suggestion]);

    if (!threadId || !suggestion) return null;
    const isLink = suggestion.kind === 'link';

    return (
        <>
            <div className="mx-auto mb-2 flex w-full max-w-[720px] items-center gap-2.5 rounded-xl border border-border/70 bg-popover/90 px-3 py-2 shadow-sm backdrop-blur">
                <FolderPlus size={15} className="shrink-0 text-primary/80" />
                <div className="min-w-0 flex-1 text-left">
                    <div className="truncate text-xs font-medium text-foreground">
                        {isLink
                            ? t('projectSuggestion.bannerLink', { name: suggestion.draft.workspaceName ?? suggestion.draft.name })
                            : t('projectSuggestion.bannerCreate', { count: suggestion.threadIds.length })}
                    </div>
                    <div className="mt-0.5 truncate text-[10px] text-muted-foreground">{suggestion.reason}</div>
                </div>
                <button
                    type="button"
                    onClick={() => setOpen(true)}
                    className="shrink-0 rounded-md border border-primary/40 bg-primary/10 px-2.5 py-1 text-xs font-medium text-primary transition-colors hover:bg-primary/20"
                >
                    {t('projectSuggestion.viewDraft')}
                </button>
                <button
                    type="button"
                    aria-label={t('projectSuggestion.notNow')}
                    onClick={() => void dismiss()}
                    className="flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-muted hover:text-foreground"
                >
                    <X size={13} />
                </button>
            </div>
            <ProjectSuggestionDialog
                suggestion={suggestion}
                open={open}
                onClose={() => setOpen(false)}
                onAccepted={() => setSuggestion(null)}
                onDismissed={() => setSuggestion(null)}
            />
        </>
    );
}
