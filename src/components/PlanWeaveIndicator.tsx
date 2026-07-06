import { useState, useMemo, useEffect } from 'react';
import { cn } from '@/lib/utils';
import { useI18n } from '@/hooks';
import { ChevronUp, Circle, CheckCircle2, Loader2, Ban, AlertTriangle, ShieldCheck, Waypoints } from 'lucide-react';
import { motion, AnimatePresence } from 'framer-motion';
import type { PlanSnapshot, PlanSnapshotBlock } from '@/services/planApiClient';

interface PlanWeaveIndicatorProps {
    snapshot: PlanSnapshot;
    className?: string;
    isGenerating?: boolean;
}

/**
 * Live progress card for the workspace plan (Plan Weave): task graph with
 * per-block statuses, review cycles, and the feedback/rework loop. Read-only —
 * the plan is driven by the agent through the `alma plan` CLI.
 */
export function PlanWeaveIndicator({ snapshot, className, isGenerating }: PlanWeaveIndicatorProps) {
    const { t } = useI18n();

    const { done, total, currentLabel, allDone } = useMemo(() => {
        const blocks = snapshot.tasks.flatMap(task => task.blocks);
        const current = snapshot.current
            ? snapshot.current.kind === 'feedback'
                ? snapshot.openFeedback
                    ? t('chat.plan.rework', { ref: snapshot.openFeedback.sourceRef })
                    : null
                : (blocks.find(b => b.ref === snapshot.current!.id)?.title ?? snapshot.current.id)
            : null;
        return {
            done: snapshot.progress.done,
            total: snapshot.progress.total,
            currentLabel: current,
            allDone: snapshot.progress.total > 0 && snapshot.progress.done === snapshot.progress.total,
        };
    }, [snapshot, t]);

    const [isExpanded, setIsExpanded] = useState(!allDone);

    useEffect(() => {
        setIsExpanded(!allDone);
    }, [allDone]);

    if (!snapshot.exists || total === 0) {
        return null;
    }

    const getBlockIcon = (block: PlanSnapshotBlock) => {
        if (block.status === 'done') {
            return block.outcome === 'max_cycles' ? (
                <AlertTriangle className="size-4 text-amber-500/80 dark:text-amber-400/70 shrink-0" />
            ) : (
                <CheckCircle2 className="size-4 text-primary shrink-0" />
            );
        }
        if (block.status === 'in_progress') {
            return isGenerating ? (
                <Loader2 className="size-4 text-muted-foreground animate-spin shrink-0" />
            ) : (
                <Circle className="size-4 text-muted-foreground shrink-0" />
            );
        }
        if (block.status === 'blocked') {
            return <Ban className="size-4 text-red-500/80 dark:text-red-400/70 shrink-0" />;
        }
        return <Circle className={cn('size-4 shrink-0', block.status === 'ready' ? 'text-muted-foreground/70' : 'text-muted-foreground/30')} />;
    };

    return (
        <div className={cn('rounded-lg border border-border/50 bg-muted/30 overflow-hidden', className)}>
            {/* Header - clickable to toggle */}
            <button
                type="button"
                className="flex w-full items-center justify-between px-4 py-3 hover:bg-muted/50 transition-colors"
                onClick={() => setIsExpanded(!isExpanded)}
            >
                <div className="flex items-center gap-2.5 text-sm min-w-0">
                    <Waypoints className="size-4 text-muted-foreground shrink-0" />
                    {!isExpanded && currentLabel ? (
                        <span className="text-foreground truncate">{currentLabel}</span>
                    ) : (
                        <span className="font-medium text-foreground truncate">{snapshot.title}</span>
                    )}
                    <span className="text-muted-foreground shrink-0">
                        ({done}/{total})
                    </span>
                </div>
                <ChevronUp className={cn('size-4 text-muted-foreground transition-transform duration-200 shrink-0', !isExpanded && 'rotate-180')} />
            </button>

            {/* Feedback banner */}
            {snapshot.openFeedback && (
                <div className="flex items-center gap-2 px-4 py-1.5 text-xs text-amber-600 dark:text-amber-400/90 bg-amber-500/10 border-t border-border/30">
                    <AlertTriangle className="size-3.5 shrink-0" />
                    <span className="truncate">{t('chat.plan.feedbackOpen', { ref: snapshot.openFeedback.sourceRef })}</span>
                </div>
            )}

            {/* Task graph - collapsible */}
            <AnimatePresence initial={false}>
                {isExpanded && (
                    <motion.div
                        initial={{ height: 0, opacity: 0 }}
                        animate={{ height: 'auto', opacity: 1 }}
                        exit={{ height: 0, opacity: 0 }}
                        transition={{ duration: 0.2, ease: [0.33, 1, 0.68, 1] }}
                        className="overflow-hidden"
                    >
                        <div className="px-4 pb-3 pt-1 space-y-3">
                            {snapshot.tasks.map(task => (
                                <div key={task.id}>
                                    <div className="flex items-center gap-2 mb-1.5">
                                        <span
                                            className={cn(
                                                'size-1.5 rounded-full shrink-0',
                                                task.status === 'done' && 'bg-primary',
                                                task.status === 'in_progress' && 'bg-amber-500/80 animate-pulse',
                                                task.status === 'ready' && 'bg-muted-foreground/60',
                                                task.status === 'pending' && 'bg-muted-foreground/25'
                                            )}
                                        />
                                        <span
                                            className={cn(
                                                'text-sm font-medium truncate',
                                                task.status === 'pending' ? 'text-muted-foreground' : 'text-foreground'
                                            )}
                                        >
                                            {task.title}
                                        </span>
                                        {task.deps.length > 0 && task.status === 'pending' && (
                                            <span className="text-xs text-muted-foreground/60 shrink-0">
                                                {t('chat.plan.after', { deps: task.deps.join(', ') })}
                                            </span>
                                        )}
                                    </div>
                                    <div className="space-y-1.5 pl-3.5">
                                        {task.blocks.map(block => (
                                            <div key={block.ref} className="flex items-start gap-2">
                                                {getBlockIcon(block)}
                                                <span
                                                    className={cn(
                                                        'text-sm leading-tight text-left flex-1 min-w-0 truncate',
                                                        block.status === 'done' && 'text-muted-foreground line-through',
                                                        block.status === 'in_progress' && 'text-foreground',
                                                        (block.status === 'pending' || block.status === 'ready') && 'text-muted-foreground',
                                                        block.status === 'blocked' && 'text-red-500/80 dark:text-red-400/70'
                                                    )}
                                                >
                                                    {block.title}
                                                </span>
                                                {block.type === 'review' && (
                                                    <span className="inline-flex items-center gap-1 text-xs text-muted-foreground/60 shrink-0">
                                                        <ShieldCheck className="size-3" />
                                                        {block.cycles > 0 ? `${block.cycles}/${block.maxReviewCycles}` : null}
                                                    </span>
                                                )}
                                            </div>
                                        ))}
                                    </div>
                                </div>
                            ))}
                        </div>
                    </motion.div>
                )}
            </AnimatePresence>
        </div>
    );
}
