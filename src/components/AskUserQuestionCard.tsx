import { memo, useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ArrowUp, Check, ChevronLeft, Info, X } from 'lucide-react';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { cn } from '@/lib/utils';
import { usePendingUserQuestionsByThread, respondToUserQuestion } from '@/hooks';
import type { PendingUserQuestion, UserQuestionItem, UserQuestionOption } from '@/hooks/usePendingUserQuestions';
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
            try {
                await respondToUserQuestion(question.requestId, {
                    action,
                    answers: answers?.map(d => ({ selected: d.selected, custom: d.custom.trim() || undefined })),
                });
            } finally {
                setIsResponding(false);
            }
        },
        [isResponding, question.requestId]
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
                            <span
                                key={index}
                                className={cn(
                                    'h-1.5 rounded-full transition-all',
                                    index === currentIndex
                                        ? 'w-4 bg-muted-foreground/80'
                                        : isAnswered(drafts[index])
                                          ? 'w-1.5 bg-muted-foreground/50'
                                          : 'w-1.5 bg-muted-foreground/25'
                                )}
                            />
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
