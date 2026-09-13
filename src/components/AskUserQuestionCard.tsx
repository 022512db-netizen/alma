import { memo, useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowUp, Check, ChevronLeft, ChevronRight, Info, X } from 'lucide-react';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import { usePendingUserQuestionsByThread, respondToUserQuestion, recordResolvedUserQuestion, useResolvedUserQuestion } from '@/hooks';
import type { PendingUserQuestion, UserQuestionItem, UserQuestionOption, ResolvedUserQuestion } from '@/hooks/usePendingUserQuestions';
import type { ChatMessage } from '@/services';

interface DraftAnswer {
    selected: string[];
    custom: string;
}

function createDrafts(questions: UserQuestionItem[]): DraftAnswer[] {
    return questions.map(() => ({ selected: [], custom: '' }));
}

function isAnswered(draft: DraftAnswer | undefined): boolean {
    if (!draft) return false;
    return draft.selected.length > 0 || draft.custom.trim().length > 0;
}

interface OptionRowProps {
    option: UserQuestionOption;
    multiSelect: boolean;
    checked: boolean;
    disabled: boolean;
    onToggle: () => void;
}

const OptionRow = memo(function OptionRow({ option, multiSelect, checked, disabled, onToggle }: OptionRowProps) {
    const hasDetail = Boolean(option.description || option.preview);
    return (
        <button
            type="button"
            disabled={disabled}
            onClick={onToggle}
            className={cn(
                'group flex w-full items-center gap-2.5 rounded-xl border px-3 py-2.5 text-left transition-colors',
                checked ? 'border-primary/60 bg-primary/10' : 'border-border/60 bg-background/40 hover:border-border hover:bg-muted/50',
                disabled && 'cursor-not-allowed opacity-60'
            )}
        >
            <span
                className={cn(
                    'flex size-4 shrink-0 items-center justify-center border transition-colors',
                    multiSelect ? 'rounded-[5px]' : 'rounded-full',
                    checked ? 'border-primary bg-primary text-primary-foreground' : 'border-muted-foreground/45 bg-transparent'
                )}
            >
                {checked && <Check className="size-3" strokeWidth={3} />}
            </span>
            <span className="min-w-0 flex-1 truncate text-left text-sm text-foreground/90">{option.label}</span>
            {hasDetail && (
                <Tooltip>
                    <TooltipTrigger asChild>
                        <span
                            className="shrink-0 text-muted-foreground/60 transition-colors hover:text-muted-foreground"
                            onClick={event => event.stopPropagation()}
                        >
                            <Info className="size-3.5" />
                        </span>
                    </TooltipTrigger>
                    <TooltipContent side="left" className="max-w-xs whitespace-pre-wrap text-left">
                        {option.description && <div className="text-xs leading-relaxed">{option.description}</div>}
                        {option.preview && (
                            <pre className="mt-1.5 max-h-48 overflow-auto rounded bg-muted/60 p-2 text-[11px] leading-relaxed">{option.preview}</pre>
                        )}
                    </TooltipContent>
                </Tooltip>
            )}
        </button>
    );
});

interface AskUserQuestionCardProps {
    question: PendingUserQuestion;
}

export const AskUserQuestionCard = memo(function AskUserQuestionCard({ question }: AskUserQuestionCardProps) {
    const { t } = useTranslation();
    const questions = question.questions;
    const [currentIndex, setCurrentIndex] = useState(0);
    const [drafts, setDrafts] = useState<DraftAnswer[]>(() => createDrafts(questions));
    const [isResponding, setIsResponding] = useState(false);
    const [responseError, setResponseError] = useState<string | null>(null);

    const total = questions.length;
    const current = questions[currentIndex];
    const currentDraft = drafts[currentIndex];
    const isLast = currentIndex === total - 1;
    const currentAnswered = isAnswered(currentDraft);
    const allAnswered = useMemo(() => drafts.every(isAnswered), [drafts]);

    const updateDraft = useCallback((index: number, updater: (draft: DraftAnswer) => DraftAnswer) => {
        setDrafts(prev => prev.map((draft, i) => (i === index ? updater(draft) : draft)));
    }, []);

    const toggleOption = useCallback(
        (label: string) => {
            if (!current) return;
            updateDraft(currentIndex, draft => {
                // Picking an option means the user is not typing a custom answer.
                if (current.multiSelect) {
                    const selected = draft.selected.includes(label) ? draft.selected.filter(l => l !== label) : [...draft.selected, label];
                    return { selected, custom: '' };
                }
                return { selected: [label], custom: '' };
            });
        },
        [current, currentIndex, updateDraft]
    );

    const setCustom = useCallback(
        (value: string) => {
            // Typing a custom answer clears any option selection for this question.
            updateDraft(currentIndex, () => ({ selected: [], custom: value }));
        },
        [currentIndex, updateDraft]
    );

    const respond = useCallback(
        async (action: 'accept' | 'decline' | 'cancel', answers?: DraftAnswer[]) => {
            if (isResponding) return;
            setIsResponding(true);
            setResponseError(null);
            const normalizedAnswers = (answers ?? questions.map(() => ({ selected: [], custom: '' }))).map(d => ({
                selected: d.selected,
                custom: d.custom.trim() || undefined,
            }));
            // Remember what the user submitted so the thread can show it after this
            // interactive card is dismissed (matched to the tool part by toolCallId).
            const toolCallId = typeof question.metadata?.toolCallId === 'string' ? question.metadata.toolCallId : undefined;
            try {
                await respondToUserQuestion(question.requestId, { action, answers: answers ? normalizedAnswers : undefined });
                recordResolvedUserQuestion({
                    requestId: question.requestId,
                    toolCallId,
                    threadId: question.threadId,
                    source: question.source,
                    action,
                    questions,
                    answers: normalizedAnswers,
                    resolvedAt: Date.now(),
                });
            } catch (error) {
                console.error('[AskUserQuestion] Response failed:', error);
                setResponseError(t('askUserQuestion.responseFailed', 'Could not submit your answer. Please reconnect and try again.'));
            } finally {
                setIsResponding(false);
            }
        },
        [isResponding, question.requestId, question.metadata, question.threadId, question.source, questions, t]
    );

    const handlePrimary = useCallback(() => {
        if (!currentAnswered) return;
        if (!isLast) {
            setCurrentIndex(index => Math.min(index + 1, total - 1));
            return;
        }
        if (!allAnswered) return;
        void respond('accept', drafts);
    }, [allAnswered, currentAnswered, drafts, isLast, respond, total]);

    if (!current || !currentDraft) return null;

    const title = current.question.trim() || current.header.trim() || t('askUserQuestion.fallbackTitle', 'Your input is needed');

    return (
        <div className="max-w-xl min-w-[320px] rounded-2xl border border-border/70 bg-card/95 p-3.5 shadow-[0_2px_6px_rgba(15,23,42,0.10),0_10px_28px_rgba(15,23,42,0.10),inset_0_1px_0_rgba(255,255,255,0.05)] backdrop-blur-[1px]">
            {/* Header: question + counter + close (mirrors Lody: question text only) */}
            <div className="flex items-start gap-3">
                <h3 className="min-w-0 flex-1 text-left text-sm font-semibold leading-snug text-foreground">{title}</h3>
                <div className="flex shrink-0 items-center gap-2">
                    {total > 1 && (
                        <span className="text-xs tabular-nums text-muted-foreground/70">
                            {currentIndex + 1}/{total}
                        </span>
                    )}
                    <button
                        type="button"
                        disabled={isResponding}
                        onClick={() => void respond('cancel')}
                        className="text-muted-foreground/60 transition-colors hover:text-foreground disabled:opacity-50"
                        aria-label={t('common.cancel', 'Cancel')}
                    >
                        <X className="size-4" />
                    </button>
                </div>
            </div>

            {/* Options */}
            {responseError && (
                <p role="alert" className="mt-2 text-xs text-destructive">
                    {responseError}
                </p>
            )}
            <div className="mt-3 flex flex-col gap-1.5">
                {current.options.map(option => (
                    <OptionRow
                        key={option.label}
                        option={option}
                        multiSelect={current.multiSelect}
                        checked={currentDraft.selected.includes(option.label)}
                        disabled={isResponding}
                        onToggle={() => toggleOption(option.label)}
                    />
                ))}

                {/* Custom answer */}
                {current.allowCustomAnswer && (
                    <input
                        type={current.isSecret ? 'password' : 'text'}
                        value={currentDraft.custom}
                        onChange={event => setCustom(event.target.value)}
                        disabled={isResponding}
                        placeholder={t('askUserQuestion.customPlaceholder', 'Enter a custom answer...')}
                        className={cn(
                            'mt-0.5 h-10 w-full rounded-xl border border-border/60 bg-background/40 px-3 text-sm text-foreground placeholder:text-muted-foreground/60',
                            'focus-visible:border-primary/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/25'
                        )}
                    />
                )}
            </div>

            {/* Footer: prev / progress dots / submit */}
            <div className="mt-3.5 flex items-center justify-between">
                <button
                    type="button"
                    disabled={isResponding || currentIndex === 0}
                    onClick={() => setCurrentIndex(index => Math.max(index - 1, 0))}
                    className={cn(
                        'flex items-center gap-1 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground',
                        currentIndex === 0 && 'pointer-events-none opacity-0'
                    )}
                >
                    <ChevronLeft className="size-3.5" />
                    {t('askUserQuestion.previous', 'Previous')}
                </button>

                {total > 1 && (
                    <div className="flex items-center gap-1.5">
                        {questions.map((_, index) => (
                            <button
                                key={index}
                                type="button"
                                disabled={isResponding}
                                onClick={() => setCurrentIndex(index)}
                                aria-label={t('askUserQuestion.goToQuestion', 'Go to question {{index}}', { index: index + 1 })}
                                className="group flex items-center py-1.5 disabled:cursor-not-allowed"
                            >
                                <span
                                    className={cn(
                                        'h-1.5 rounded-full transition-all',
                                        index === currentIndex
                                            ? 'w-4 bg-muted-foreground/80'
                                            : isAnswered(drafts[index])
                                              ? 'w-1.5 bg-muted-foreground/50 group-hover:bg-muted-foreground/75'
                                              : 'w-1.5 bg-muted-foreground/25 group-hover:bg-muted-foreground/45'
                                    )}
                                />
                            </button>
                        ))}
                    </div>
                )}

                <button
                    type="button"
                    disabled={isResponding || !currentAnswered || (isLast && !allAnswered)}
                    onClick={handlePrimary}
                    className={cn(
                        'flex items-center gap-1 rounded-lg px-3 py-1.5 text-sm font-semibold transition-colors',
                        currentAnswered && (!isLast || allAnswered)
                            ? 'bg-primary text-primary-foreground hover:bg-primary/90'
                            : 'cursor-not-allowed bg-muted/60 text-muted-foreground/60'
                    )}
                >
                    {isLast ? (
                        <>
                            <ArrowUp className="size-3.5" />
                            {t('askUserQuestion.submit', 'Submit')}
                        </>
                    ) : (
                        t('askUserQuestion.next', 'Next')
                    )}
                </button>
            </div>
        </div>
    );
});

interface PendingUserQuestionCardsProps {
    threadId: string;
    messages?: ChatMessage[];
}

export const PendingUserQuestionCards = memo(function PendingUserQuestionCards({ threadId }: PendingUserQuestionCardsProps) {
    const pendingByThread = usePendingUserQuestionsByThread();
    const questions = pendingByThread.get(threadId);

    if (!questions || questions.length === 0) return null;

    return (
        <div className="flex flex-col gap-3 pb-4 pl-3">
            {questions.map(question => (
                <AskUserQuestionCard key={question.requestId} question={question} />
            ))}
        </div>
    );
});

// ============================================================================
// Answered summary — rendered in the thread, anchored to the `ask_user_question`
// tool part, so the user can always see which option(s) they submitted.
// ============================================================================

/** A single question paired with the option(s)/custom text the user submitted. */
interface AnswerSummaryRow {
    question: UserQuestionItem;
    /** Selected option labels (empty when the user typed a custom answer instead). */
    selected: string[];
    /** Free-text custom answer, when the user typed one. */
    custom?: string;
}

interface ResultSummary {
    rows: AnswerSummaryRow[];
    action: 'accept' | 'decline' | 'cancel';
}

function asRecord(value: unknown): Record<string, unknown> | null {
    return typeof value === 'object' && value !== null && !Array.isArray(value) ? (value as Record<string, unknown>) : null;
}

/** Best-effort parse of the tool-call input into question items (native + ACP shapes). */
function parseToolInputQuestions(input: unknown): UserQuestionItem[] | null {
    const root = asRecord(input);
    if (!root) return null;
    const nested = asRecord(root.rawInput);
    const raw = Array.isArray(root.questions) ? root.questions : Array.isArray(nested?.questions) ? (nested!.questions as unknown[]) : null;
    if (!raw) return null;
    const questions: UserQuestionItem[] = [];
    for (const rq of raw) {
        const q = asRecord(rq);
        if (!q) continue;
        const options: UserQuestionOption[] = [];
        for (const ro of Array.isArray(q.options) ? q.options : []) {
            const o = asRecord(ro);
            if (!o || typeof o.label !== 'string') continue;
            options.push({
                label: o.label,
                ...(typeof o.description === 'string' ? { description: o.description } : {}),
                ...(typeof o.preview === 'string' ? { preview: o.preview } : {}),
            });
        }
        questions.push({
            header: typeof q.header === 'string' ? q.header : '',
            question: typeof q.question === 'string' ? q.question : '',
            multiSelect: q.multiSelect === true,
            allowCustomAnswer: true,
            options,
        });
    }
    return questions.length > 0 ? questions : null;
}

/** Best-effort parse of the native tool output `{ answers: {question: value}, skipped }`. */
function parseToolOutputAnswers(output: unknown): { answers: Record<string, string>; skipped: boolean } | null {
    const root = asRecord(output);
    if (!root) return null;
    const answers = asRecord(root.answers);
    if (!answers) return null;
    const map: Record<string, string> = {};
    for (const [key, value] of Object.entries(answers)) {
        if (typeof value === 'string') map[key] = value;
        else if (Array.isArray(value)) map[key] = value.filter((v): v is string => typeof v === 'string').join(', ');
    }
    return { answers: map, skipped: root.skipped === true };
}

/** Reconstruct an answer summary from the persisted tool part (used after reload). */
function deriveFallbackSummary(input: unknown, output: unknown): ResultSummary | null {
    const questions = parseToolInputQuestions(input);
    const parsed = parseToolOutputAnswers(output);
    if (!questions || !parsed) return null;
    const rows: AnswerSummaryRow[] = questions.map(question => {
        const value = parsed.answers[question.question] ?? '';
        if (!value) return { question, selected: [] };
        const parts = question.multiSelect
            ? value
                  .split(',')
                  .map(s => s.trim())
                  .filter(Boolean)
            : [value];
        const optionLabels = new Set(question.options.map(o => o.label));
        const selected = parts.filter(p => optionLabels.has(p));
        const customParts = parts.filter(p => !optionLabels.has(p));
        return { question, selected, custom: customParts.length > 0 ? customParts.join(', ') : undefined };
    });
    const answered = rows.some(r => r.selected.length > 0 || r.custom);
    return { rows, action: parsed.skipped || !answered ? 'decline' : 'accept' };
}

function summaryFromResolved(resolved: ResolvedUserQuestion): ResultSummary {
    const rows: AnswerSummaryRow[] = resolved.questions.map((question, index) => {
        const answer = resolved.answers[index] ?? { selected: [] };
        const custom = typeof answer.custom === 'string' && answer.custom.trim() ? answer.custom.trim() : undefined;
        return { question, selected: custom ? [] : (answer.selected ?? []), custom };
    });
    return { rows, action: resolved.action };
}

/** A single candidate option, rendered read-only with the popup's look. */
const SummaryOption = memo(function SummaryOption({ option, multiSelect, checked }: { option: UserQuestionOption; multiSelect: boolean; checked: boolean }) {
    return (
        <div
            className={cn(
                'flex w-full items-center gap-2.5 rounded-xl border px-3 py-2 text-left',
                checked ? 'border-primary/60 bg-primary/10' : 'border-border/50 bg-background/30'
            )}
        >
            <span
                className={cn(
                    'flex size-4 shrink-0 items-center justify-center border transition-colors',
                    multiSelect ? 'rounded-[5px]' : 'rounded-full',
                    checked ? 'border-primary bg-primary text-primary-foreground' : 'border-muted-foreground/35 bg-transparent'
                )}
            >
                {checked && <Check className="size-3" strokeWidth={3} />}
            </span>
            <span className={cn('min-w-0 flex-1 truncate text-left text-sm', checked ? 'font-medium text-foreground/90' : 'text-muted-foreground/65')}>
                {option.label}
            </span>
        </div>
    );
});

/**
 * Read-only replica of the interactive form, anchored at the tool call. Renders
 * every candidate option (the user's picks highlighted) for both the answered and
 * the dismissed case — so the alternatives stay visible even after the user closes
 * the question. The only difference is the header badge: a check when answered, an
 * "× Dismissed" tag when not.
 */
const AskUserQuestionSummaryCard = memo(function AskUserQuestionSummaryCard({ rows, dismissed }: { rows: AnswerSummaryRow[]; dismissed: boolean }) {
    const { t } = useTranslation();
    const [currentIndex, setCurrentIndex] = useState(0);

    const total = rows.length;
    const index = Math.min(currentIndex, total - 1);
    const row = rows[index];
    if (!row) return null;

    const isFirst = index === 0;
    const isLast = index === total - 1;
    const title = row.question.question.trim() || row.question.header.trim() || t('askUserQuestion.fallbackTitle', 'Your input is needed');
    const selectedSet = new Set(row.selected);

    return (
        <div className="max-w-xl min-w-[320px] rounded-2xl border border-border/60 bg-card/60 p-3.5">
            {/* Header: question + counter + answered check / dismissed tag */}
            <div className="flex items-start gap-3">
                <h3 className="min-w-0 flex-1 text-left text-sm font-semibold leading-snug text-foreground">{title}</h3>
                <div className="flex shrink-0 items-center gap-2">
                    {total > 1 && (
                        <span className="text-xs tabular-nums text-muted-foreground/70">
                            {index + 1}/{total}
                        </span>
                    )}
                    {dismissed ? (
                        <span className="flex items-center gap-1 text-[11px] font-medium uppercase tracking-[0.12em] text-muted-foreground/80">
                            <X className="size-3.5" />
                            {t('askUserQuestion.dismissed', 'Dismissed')}
                        </span>
                    ) : (
                        <span className="flex size-4 items-center justify-center rounded-full bg-primary/15 text-primary">
                            <Check className="size-3" strokeWidth={3} />
                        </span>
                    )}
                </div>
            </div>

            {/* Options (read-only): every candidate shown, the user's picks highlighted. */}
            <div className="mt-3 flex flex-col gap-1.5">
                {row.question.options.map(option => (
                    <SummaryOption key={option.label} option={option} multiSelect={row.question.multiSelect} checked={selectedSet.has(option.label)} />
                ))}
                {row.custom && (
                    <div className="flex items-center gap-2.5 rounded-xl border border-primary/60 bg-primary/10 px-3 py-2.5">
                        <span className="flex size-4 shrink-0 items-center justify-center rounded-[5px] border border-primary bg-primary text-primary-foreground">
                            <Check className="size-3" strokeWidth={3} />
                        </span>
                        <span className="min-w-0 flex-1 truncate text-left text-sm font-medium text-foreground/90">
                            {row.question.isSecret ? '••••••' : row.custom}
                        </span>
                    </div>
                )}
                {row.question.options.length === 0 && !row.custom && <span className="text-xs text-muted-foreground/60">—</span>}
            </div>

            {/* Footer: prev / progress dots / next — read-only carousel navigation. */}
            {total > 1 && (
                <div className="mt-3.5 flex items-center justify-between">
                    <button
                        type="button"
                        disabled={isFirst}
                        onClick={() => setCurrentIndex(i => Math.max(i - 1, 0))}
                        className={cn(
                            'flex items-center gap-1 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground',
                            isFirst && 'pointer-events-none opacity-0'
                        )}
                    >
                        <ChevronLeft className="size-3.5" />
                        {t('askUserQuestion.previous', 'Previous')}
                    </button>

                    <div className="flex items-center gap-1.5">
                        {rows.map((_, i) => (
                            <button
                                key={i}
                                type="button"
                                onClick={() => setCurrentIndex(i)}
                                aria-label={t('askUserQuestion.goToQuestion', 'Go to question {{index}}', { index: i + 1 })}
                                className="group flex items-center py-1.5"
                            >
                                <span
                                    className={cn(
                                        'h-1.5 rounded-full transition-all',
                                        i === index ? 'w-4 bg-muted-foreground/80' : 'w-1.5 bg-muted-foreground/30 group-hover:bg-muted-foreground/55'
                                    )}
                                />
                            </button>
                        ))}
                    </div>

                    <button
                        type="button"
                        disabled={isLast}
                        onClick={() => setCurrentIndex(i => Math.min(i + 1, total - 1))}
                        className={cn(
                            'flex items-center gap-1 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground',
                            isLast && 'pointer-events-none opacity-0'
                        )}
                    >
                        {t('askUserQuestion.next', 'Next')}
                        <ChevronRight className="size-3.5" />
                    </button>
                </div>
            )}
        </div>
    );
});

interface AskUserQuestionResultCardProps {
    toolCallId: string;
    input?: unknown;
    output?: unknown;
    state?: string;
}

export const AskUserQuestionResultCard = memo(function AskUserQuestionResultCard({ toolCallId, input, output, state }: AskUserQuestionResultCardProps) {
    const { t } = useTranslation();
    const resolved = useResolvedUserQuestion(toolCallId);

    const summary = useMemo<ResultSummary | null>(() => {
        if (resolved) return summaryFromResolved(resolved);
        return deriveFallbackSummary(input, output);
    }, [resolved, input, output]);

    // Answered or dismissed: render the read-only replica either way. When dismissed
    // nothing is highlighted, but the candidate options stay visible so the user can
    // still see what was on offer.
    if (summary) {
        const skipped = summary.action !== 'accept' || summary.rows.every(row => row.selected.length === 0 && !row.custom);
        return <AskUserQuestionSummaryCard rows={summary.rows} dismissed={skipped} />;
    }

    // No resolved answer and nothing parseable from the tool output. If the tool
    // errored (dismissed after reload), we can still recover the candidates from the
    // tool input and show them as dismissed. Otherwise the question is still open —
    // the interactive form lives pinned above the composer, so show a compact
    // placeholder anchored at the tool call here.
    const questions = parseToolInputQuestions(input);
    const errored = state === 'output-error';
    if (errored && questions) {
        const rows: AnswerSummaryRow[] = questions.map(question => ({ question, selected: [] }));
        return <AskUserQuestionSummaryCard rows={rows} dismissed />;
    }

    const title = questions?.[0]?.question.trim() || questions?.[0]?.header.trim() || t('askUserQuestion.fallbackTitle', 'Your input is needed');
    return (
        <div className="max-w-xl min-w-[300px] rounded-2xl border border-border/60 bg-card/60 p-3.5">
            <div className="flex items-center gap-2 text-sm text-foreground/80">
                {!errored && <span className="size-2 shrink-0 animate-pulse rounded-full bg-primary/70" />}
                <span className="min-w-0 flex-1 truncate text-left">{title}</span>
            </div>
            <div className="mt-1.5 text-left text-xs text-muted-foreground/70">
                {errored ? t('askUserQuestion.dismissed', 'Dismissed') : t('askUserQuestion.waiting', 'Waiting for your answer…')}
            </div>
        </div>
    );
});
