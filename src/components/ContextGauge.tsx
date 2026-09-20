import { useMemo, useState } from 'react';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Button } from '@/components/ui/button';
import { Loader2, FoldVertical } from 'lucide-react';
import { useI18n } from '@/hooks';
import { chatApiClient } from '@/services/chatApiClient';
import { cn } from '@/lib/utils';

export interface ContextUsageInfo {
    usagePercent: number;
    totalTokens: number;
    contextWindow: number;
}

interface ContextGaugeProps {
    usage: ContextUsageInfo;
    threadId: string | null;
    /** The composer's current model — what the gauge measures against and what a manual compaction budgets for. */
    model?: string;
    isCompacting: boolean;
    /** Provider-verified overflow: the next send will auto-compact first. */
    overflowPending: boolean;
    autoCompact: { enabled: boolean; threshold: number } | null;
    /** Called after a successful manual compaction so the caller can refresh usage. */
    onCompacted?: () => void;
}

// Color tiers. Flat, restrained — the gauge is ambient chrome until it matters.
function tierClass(percent: number): string {
    if (percent >= 90) return 'text-red-600 dark:text-red-500';
    if (percent >= 75) return 'text-orange-600 dark:text-orange-500';
    if (percent >= 50) return 'text-yellow-600 dark:text-yellow-500';
    return 'text-muted-foreground/60';
}

function tierBarClass(percent: number): string {
    if (percent >= 90) return 'bg-red-600 dark:bg-red-500';
    if (percent >= 75) return 'bg-orange-600 dark:bg-orange-500';
    if (percent >= 50) return 'bg-yellow-600 dark:bg-yellow-500';
    return 'bg-muted-foreground/60';
}

/** The little ring: a track circle plus a progress arc, drawn flat. */
function Ring({ percent, className }: { percent: number; className?: string }) {
    const r = 5;
    const c = 2 * Math.PI * r;
    const clamped = Math.max(0, Math.min(100, percent));
    return (
        <svg width="14" height="14" viewBox="0 0 14 14" className={cn('shrink-0 -rotate-90', className)}>
            <circle cx="7" cy="7" r={r} fill="none" stroke="currentColor" strokeWidth="2" opacity="0.18" />
            <circle
                cx="7"
                cy="7"
                r={r}
                fill="none"
                stroke="currentColor"
                strokeWidth="2"
                strokeLinecap="round"
                strokeDasharray={c}
                strokeDashoffset={c * (1 - clamped / 100)}
                className="transition-[stroke-dashoffset] duration-500 ease-out"
            />
        </svg>
    );
}

/**
 * Context-usage gauge in the composer toolbar: an ambient ring + percent that
 * opens a popover with the full picture (tokens, auto-compact threshold,
 * overflow warning) and a manual "Compact now" action.
 */
export function ContextGauge({ usage, threadId, model, isCompacting, overflowPending, autoCompact, onCompacted }: ContextGaugeProps) {
    const { t } = useI18n();
    const [open, setOpen] = useState(false);
    const [compactBusy, setCompactBusy] = useState(false);
    // `notice` is the calm outcome ("nothing left to compact"); `error` is a failure.
    const [compactError, setCompactError] = useState<{ text: string; tone: 'notice' | 'error' } | null>(null);

    const percent = usage.usagePercent;
    const over = percent >= 100;
    const color = tierClass(percent);
    const threshold = autoCompact?.enabled ? Math.max(5, Math.min(100, autoCompact.threshold || 80)) : null;

    const handleCompactNow = async () => {
        if (!threadId || compactBusy) return;
        setCompactBusy(true);
        setCompactError(null);
        try {
            const result = await chatApiClient.compactThread(threadId, model);
            if (!result.success) {
                setCompactError(
                    result.code === 'nothing_to_compact'
                        ? { text: t('chat.contextUsage.nothingToCompact'), tone: 'notice' }
                        : { text: result.error || t('chat.contextUsage.compactFailed'), tone: 'error' }
                );
            } else {
                onCompacted?.();
                setOpen(false);
            }
        } catch (error) {
            setCompactError({ text: error instanceof Error ? error.message : t('chat.contextUsage.compactFailed'), tone: 'error' });
        } finally {
            setCompactBusy(false);
        }
    };

    const busy = isCompacting || compactBusy;

    const barSegments = useMemo(() => Math.max(0, Math.min(100, percent)), [percent]);

    return (
        <Popover open={open} onOpenChange={setOpen}>
            <PopoverTrigger asChild>
                <button
                    type="button"
                    className={cn(
                        'flex items-center gap-1 px-1.5 py-0.5 rounded text-xs font-medium transition-colors hover:bg-muted/60',
                        color,
                        busy && 'animate-pulse'
                    )}
                    aria-label={t('chat.contextUsage.title')}
                >
                    <Ring percent={percent} />
                    <span className="tabular-nums">{Math.round(percent)}%</span>
                </button>
            </PopoverTrigger>
            <PopoverContent side="top" align="start" className="w-72 p-0">
                <div className="px-3.5 pt-3 pb-1.5">
                    <div className="flex items-baseline justify-between">
                        <span className="text-sm font-medium">{t('chat.contextUsage.title')}</span>
                        <span className={cn('text-xs font-medium tabular-nums', color)}>{Math.round(percent)}%</span>
                    </div>
                    {/* Progress bar with the auto-compact threshold tick */}
                    <div className="relative mt-2 h-1 rounded-full bg-muted overflow-visible">
                        <div
                            className={cn('absolute inset-y-0 left-0 rounded-full transition-[width] duration-500 ease-out', tierBarClass(percent))}
                            style={{ width: `${barSegments}%` }}
                        />
                        {threshold !== null && (
                            <div
                                className="absolute -top-0.5 -bottom-0.5 w-px bg-foreground/40"
                                style={{ left: `${threshold}%` }}
                                title={t('chat.contextUsage.autoCompactAt', { percent: threshold })}
                            />
                        )}
                    </div>
                    <div className="mt-1.5 text-xs text-muted-foreground tabular-nums">
                        {t('chat.contextUsage.tokens', {
                            used: usage.totalTokens.toLocaleString(),
                            total: usage.contextWindow.toLocaleString(),
                        })}
                    </div>
                </div>

                <div className="px-3.5 pb-2 space-y-1">
                    <div className="text-xs text-muted-foreground">
                        {threshold !== null ? t('chat.contextUsage.autoCompactAt', { percent: threshold }) : t('chat.contextUsage.autoCompactOff')}
                    </div>
                    {(overflowPending || over) && <div className="text-xs text-orange-600 dark:text-orange-500">{t('chat.contextUsage.overflowNotice')}</div>}
                    {compactError && (
                        <div className={cn('text-xs break-words', compactError.tone === 'error' ? 'text-destructive' : 'text-muted-foreground')}>
                            {compactError.text}
                        </div>
                    )}
                </div>

                <div className="border-t border-border/60 p-2">
                    <Button variant="ghost" size="sm" className="w-full justify-center gap-1.5 h-7" onClick={handleCompactNow} disabled={busy || !threadId}>
                        {busy ? <Loader2 className="size-3.5 animate-spin" /> : <FoldVertical className="size-3.5" />}
                        {busy ? t('chat.autoCompact.compacting') : t('chat.contextUsage.compactNow')}
                    </Button>
                </div>
            </PopoverContent>
        </Popover>
    );
}
