/**
 * What the turn is doing, shown where the turn was submitted.
 *
 * In focus mode the transcript is off-screen — the preview owns the window —
 * so submitting work used to mean leaving focus mode to find out whether
 * anything was happening. This card puts the live trajectory directly above
 * the floating composer: elapsed time, the current phase, and on request the
 * phases before it.
 *
 * It renders NO tool rows of its own. The lines come from `activityPulse`,
 * which reads the same phase grouping and the same labels as the timeline —
 * one vocabulary for activity, whatever surface is showing it.
 */
import { memo, useEffect, useRef, useState } from 'react';
import { ChevronDown } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/utils';

export interface FocusActivityCardProps {
    /** Terse label for the phase running now. Empty means nothing to show yet. */
    current: string;
    /** Earlier phases of this turn, oldest first. */
    recent: string[];
    /** Epoch ms when the turn started; null freezes the clock. */
    startedAt: number | null;
}

/** Whole seconds since `startedAt`, ticking while it is set. */
function useElapsedSeconds(startedAt: number | null): number {
    const [now, setNow] = useState(() => Date.now());
    useEffect(() => {
        if (startedAt == null) return;
        setNow(Date.now());
        const id = window.setInterval(() => setNow(Date.now()), 1000);
        return () => window.clearInterval(id);
    }, [startedAt]);
    if (startedAt == null) return 0;
    return Math.max(0, Math.floor((now - startedAt) / 1000));
}

export const FocusActivityCard = memo(function FocusActivityCard({ current, recent, startedAt }: FocusActivityCardProps) {
    const { t } = useTranslation();
    const [expanded, setExpanded] = useState(false);
    const seconds = useElapsedSeconds(startedAt);
    const scrollRef = useRef<HTMLDivElement>(null);

    // New steps arrive at the bottom; follow them rather than making the user
    // scroll a list that is still growing.
    useEffect(() => {
        if (!expanded) return;
        const el = scrollRef.current;
        if (el) el.scrollTop = el.scrollHeight;
    }, [expanded, recent.length]);

    if (!current) return null;
    const hasHistory = recent.length > 0;

    return (
        <div className="mb-2 overflow-hidden rounded-2xl border border-border/60 bg-background/90 shadow-2xl backdrop-blur-xl supports-[backdrop-filter]:bg-background/75">
            <button
                type="button"
                onClick={() => hasHistory && setExpanded(v => !v)}
                aria-expanded={hasHistory ? expanded : undefined}
                aria-label={hasHistory ? (expanded ? t('activity.focus.hideSteps') : t('activity.focus.showSteps')) : undefined}
                className={cn('flex w-full items-center justify-between gap-2 px-4 pt-2.5 pb-1 text-left', hasHistory ? 'cursor-pointer' : 'cursor-default')}
            >
                <span className="text-xs font-medium text-muted-foreground">
                    {startedAt == null ? t('activity.focus.working') : t('activity.focus.workingFor', { seconds })}
                </span>
                {hasHistory && (
                    <ChevronDown className={cn('size-3.5 shrink-0 text-muted-foreground transition-transform duration-200', expanded && 'rotate-180')} />
                )}
            </button>

            {expanded && hasHistory && (
                <div ref={scrollRef} className="max-h-40 overflow-y-auto px-4 pb-1">
                    {recent.map((line, i) => (
                        <p key={`${i}-${line}`} className="truncate py-0.5 text-sm text-muted-foreground/70">
                            {line}
                        </p>
                    ))}
                </div>
            )}

            <p className="shimmer-text shimmer-text-active truncate px-4 pb-3 text-sm">{current}</p>
        </div>
    );
});

FocusActivityCard.displayName = 'FocusActivityCard';
