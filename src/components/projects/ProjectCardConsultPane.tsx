import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import useSWR from 'swr';
import { toast } from 'sonner';
import { ArrowUp, Eraser, Loader2, MessagesSquare, Wand2, X } from 'lucide-react';
import { Streamdown } from 'streamdown';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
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
import { useI18n } from '@/hooks';
import { workspaceApiClient, type ProjectConsultAsk, type ProjectConsultMessage, type ProjectConsultTranscript } from '@/services';
import { cn } from '@/lib/utils';

interface ProjectCardConsultPaneProps {
    workspaceId: string;
    /** Everything the consultant is allowed to see, computed by the dialog. */
    buildAsk: (question: string) => Omit<ProjectConsultAsk, 'question'>;
    /** True while the card or the run-config editor holds unsaved edits. */
    hasDraft: boolean;
    /** Nothing on the card yet (no brief, no focus, no pending proposal). */
    cardEmpty: boolean;
    drafting: boolean;
    /** Draft the card from this conversation plus `hint`; resolves true on success. */
    onDraft: (hint: string) => Promise<boolean>;
    onClose: () => void;
}

const PROSE =
    'prose prose-sm dark:prose-invert max-w-none text-[13px] leading-relaxed [&_p]:text-[13px] [&_li]:text-[13px] [&_p]:leading-relaxed [&_h1]:text-sm [&_h2]:text-sm [&_h3]:text-sm [&_h1]:mt-2 [&_h2]:mt-2 [&_h3]:mt-2 [&_h1]:mb-1 [&_h2]:mb-1 [&_h3]:mb-1 [&_li]:my-0.5 [&_p]:my-1 [&_pre]:my-2 [&_pre]:text-xs [&_code]:text-xs [&_table]:my-2 [&_table]:text-xs';

/**
 * The card's consultant: a narrow conversation column that opens beside the
 * project card so the person can ask "how should I fill this in?" without
 * leaving the fields. Its answers are text the person copies in themselves.
 * The one other way out is "Draft card": the conversation becomes a pending
 * proposal on the card, which still has to be accepted before anything is
 * written.
 * The transcript persists in the project folder (see electron/projectCardConsult.ts).
 */
export function ProjectCardConsultPane({ workspaceId, buildAsk, hasDraft, cardEmpty, drafting, onDraft, onClose }: ProjectCardConsultPaneProps) {
    const { t } = useI18n();
    const { data, mutate } = useSWR(['project-card-consult', workspaceId], () => workspaceApiClient.getProjectConsult(workspaceId), {
        revalidateOnFocus: false,
        dedupingInterval: 3000,
    });
    const [transcript, setTranscript] = useState<ProjectConsultTranscript | null>(null);
    const [question, setQuestion] = useState('');
    const [pending, setPending] = useState<string | null>(null);
    const [showSummary, setShowSummary] = useState(false);
    const [clearOpen, setClearOpen] = useState(false);
    const scrollRef = useRef<HTMLDivElement>(null);
    const inputRef = useRef<HTMLTextAreaElement>(null);

    useEffect(() => {
        if (data?.transcript) setTranscript(data.transcript);
    }, [data?.transcript]);

    const messages = useMemo<ProjectConsultMessage[]>(() => transcript?.messages ?? [], [transcript]);

    // Stay pinned to the newest turn as answers arrive.
    useEffect(() => {
        const el = scrollRef.current;
        if (el) el.scrollTop = el.scrollHeight;
    }, [messages.length, pending]);

    useEffect(() => {
        inputRef.current?.focus();
    }, []);

    const ask = useCallback(
        async (raw: string) => {
            const q = raw.trim();
            if (!q || pending) return;
            setQuestion('');
            setPending(q);
            try {
                const res = await workspaceApiClient.askProjectConsult(workspaceId, { question: q, ...buildAsk(q) });
                setTranscript(res.transcript);
                void mutate({ transcript: res.transcript, file: data?.file ?? '' }, { revalidate: false });
            } catch (err) {
                toast.error(err instanceof Error ? err.message : String(err));
                // The question is already on disk server-side; show it.
                void mutate();
                setQuestion(q);
            } finally {
                setPending(null);
                requestAnimationFrame(() => inputRef.current?.focus());
            }
        },
        [workspaceId, buildAsk, pending, mutate, data?.file]
    );

    const draft = useCallback(async () => {
        if (drafting || pending) return;
        if (await onDraft(question)) setQuestion('');
    }, [drafting, pending, onDraft, question]);

    const handleClear = useCallback(async () => {
        try {
            const res = await workspaceApiClient.clearProjectConsult(workspaceId);
            setTranscript(res.transcript);
            void mutate({ transcript: res.transcript, file: data?.file ?? '' }, { revalidate: false });
            toast.success(t('projectCard.consult.cleared'));
        } catch (err) {
            toast.error(err instanceof Error ? err.message : String(err));
        } finally {
            setClearOpen(false);
        }
    }, [workspaceId, mutate, data?.file, t]);

    const starters = [t('projectCard.consult.starter1'), t('projectCard.consult.starter2'), t('projectCard.consult.starter3')];
    const summary = transcript?.summary;
    const foldedThroughIdx = summary ? messages.findIndex(m => m.id === summary.throughId) : -1;

    return (
        <div className="flex min-h-0 w-[400px] shrink-0 flex-col border-l border-border/60">
            <div className="flex items-start gap-2 px-4 pt-4 pb-2">
                <MessagesSquare size={15} className="mt-0.5 shrink-0 text-muted-foreground" />
                <div className="min-w-0 flex-1">
                    <div className="text-sm font-medium leading-none">{t('projectCard.consult.paneTitle')}</div>
                    <div className="mt-1 text-[11px] leading-snug text-muted-foreground">{t('projectCard.consult.paneSubtitle')}</div>
                </div>
                {messages.length > 0 && (
                    <Button variant="ghost" size="icon-xs" onClick={() => setClearOpen(true)} title={t('projectCard.consult.clear')}>
                        <Eraser size={13} />
                    </Button>
                )}
                <Button variant="ghost" size="icon-xs" onClick={onClose} title={t('projectCard.consult.close')}>
                    <X size={13} />
                </Button>
            </div>

            <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto px-4 py-2">
                {messages.length === 0 && !pending && (
                    <div className="space-y-3 pt-2">
                        <p className="text-xs leading-relaxed text-muted-foreground">
                            {cardEmpty ? t('projectCard.consult.emptyIntroNew') : t('projectCard.consult.emptyIntro')}
                        </p>
                        <div className="-mx-2">
                            {starters.map(s => (
                                <button
                                    key={s}
                                    type="button"
                                    className="block w-full rounded-md px-2 py-1.5 text-left text-sm text-foreground/85 transition-colors hover:bg-muted"
                                    onClick={() => void ask(s)}
                                >
                                    {s}
                                </button>
                            ))}
                        </div>
                    </div>
                )}
                <div className="space-y-3">
                    {messages.map((m, i) => (
                        <div key={m.id}>
                            {m.role === 'user' ? (
                                <div className="flex justify-end">
                                    <div className="max-w-[88%] whitespace-pre-wrap break-words rounded-lg bg-muted px-3 py-1.5 text-[13px] leading-relaxed">
                                        {m.content}
                                    </div>
                                </div>
                            ) : (
                                <div className={PROSE}>
                                    <Streamdown controls={false}>{m.content}</Streamdown>
                                </div>
                            )}
                            {summary && i === foldedThroughIdx && (
                                <div className="my-3 space-y-1.5">
                                    <div className="flex items-center gap-2 text-[11px] text-muted-foreground">
                                        <span className="h-px flex-1 bg-border/70" />
                                        <span>{t('projectCard.consult.compacted', { count: summary.count })}</span>
                                        <button type="button" className="underline-offset-2 hover:underline" onClick={() => setShowSummary(v => !v)}>
                                            {showSummary ? t('projectCard.consult.hideSummary') : t('projectCard.consult.showSummary')}
                                        </button>
                                        <span className="h-px flex-1 bg-border/70" />
                                    </div>
                                    {showSummary && (
                                        <div className="whitespace-pre-wrap rounded-md border border-dashed border-border/70 px-2.5 py-2 text-xs leading-relaxed text-muted-foreground">
                                            {summary.text}
                                        </div>
                                    )}
                                </div>
                            )}
                        </div>
                    ))}
                    {pending && (
                        <>
                            <div className="flex justify-end">
                                <div className="max-w-[88%] whitespace-pre-wrap break-words rounded-lg bg-muted px-3 py-1.5 text-[13px] leading-relaxed">
                                    {pending}
                                </div>
                            </div>
                            <div className="flex items-center gap-1.5 text-xs text-muted-foreground">
                                <Loader2 size={12} className="animate-spin" /> {t('projectCard.consult.thinking')}
                            </div>
                        </>
                    )}
                </div>
            </div>

            <div className="px-4 pb-4 pt-2">
                <div className="rounded-lg border border-border/70 bg-background px-3 pt-2 pb-1.5 transition-colors focus-within:border-border">
                    <Textarea
                        ref={inputRef}
                        data-slot="bare-textarea"
                        value={question}
                        onChange={e => setQuestion(e.target.value)}
                        onKeyDown={e => {
                            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
                                e.preventDefault();
                                void ask(question);
                            }
                        }}
                        placeholder={t('projectCard.consult.placeholder')}
                        rows={1}
                        disabled={!!pending || drafting}
                        className="max-h-32 min-h-6 resize-none rounded-none border-0 bg-transparent p-0 text-[13px] leading-6 shadow-none focus-visible:ring-0 dark:bg-transparent"
                    />
                    <div className="mt-1 flex items-center justify-between">
                        <Button
                            variant="ghost"
                            size="sm"
                            className="-ml-2 h-7 gap-1.5 px-2 text-xs text-muted-foreground hover:text-foreground"
                            disabled={!!pending || drafting || (messages.length === 0 && !question.trim())}
                            onClick={() => void draft()}
                            title={t('projectCard.consult.draftTitle')}
                        >
                            {drafting ? <Loader2 size={13} className="animate-spin" /> : <Wand2 size={13} />}
                            {drafting ? t('projectCard.drafting') : t('projectCard.consult.draft')}
                        </Button>
                        <Button
                            size="icon-xs"
                            disabled={!question.trim() || !!pending}
                            onClick={() => void ask(question)}
                            title={t('projectCard.consult.send')}
                        >
                            <ArrowUp size={13} />
                        </Button>
                    </div>
                </div>
                <div className="mt-1.5 flex items-center justify-between text-[11px] text-muted-foreground">
                    <span className="flex items-center gap-1.5">
                        <span className={cn('inline-block h-1.5 w-1.5 rounded-full', hasDraft ? 'bg-amber-500' : 'bg-emerald-500/80')} />
                        {hasDraft ? t('projectCard.consult.seesDraft') : t('projectCard.consult.seesSaved')}
                    </span>
                    <span title={data?.file}>{t('projectCard.consult.savedIn')}</span>
                </div>
            </div>

            <AlertDialog open={clearOpen} onOpenChange={setClearOpen}>
                <AlertDialogContent>
                    <AlertDialogHeader>
                        <AlertDialogTitle>{t('projectCard.consult.clearConfirmTitle')}</AlertDialogTitle>
                        <AlertDialogDescription>{t('projectCard.consult.clearConfirmBody')}</AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                        <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                        <AlertDialogAction
                            onClick={() => void handleClear()}
                            className="border border-destructive bg-transparent text-destructive hover:bg-destructive hover:text-white"
                        >
                            {t('projectCard.consult.clear')}
                        </AlertDialogAction>
                    </AlertDialogFooter>
                </AlertDialogContent>
            </AlertDialog>
        </div>
    );
}
