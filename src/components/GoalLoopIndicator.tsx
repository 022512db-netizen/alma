import { useEffect, useState } from 'react';
import { useLocation } from 'react-router-dom';
import useSWR from 'swr';
import { Target, RefreshCw, X } from 'lucide-react';
import { chatApiClient } from '@/services';

/**
 * A goal or a loop is the one thing in Alma that keeps spending money while
 * nobody is typing, so it has to be visible.
 *
 * Claude Code shows `◎ /goal active` in its status line for the same reason.
 * The failure this prevents is not confusion, it is cost: a goal that quietly
 * runs turn after turn, or a loop still firing next week, is only obviously
 * wrong when you can see it.
 *
 * Rendered at app level as its own strip rather than threaded into ChatLayout:
 * it needs no layout surgery in the most reworked component in the repo, and it
 * reads the thread id from the route so it follows whatever thread is open.
 */

import type { ThreadGoal, ThreadLoop } from '@/services/chatApiClient';

export function GoalLoopIndicator() {
    const location = useLocation();
    const threadId = location.pathname.startsWith('/chat/') ? location.pathname.slice('/chat/'.length) : null;
    const [dismissed, setDismissed] = useState<string | null>(null);

    const { data, mutate } = useSWR<{ goal: ThreadGoal | null; loop: ThreadLoop | null }>(
        threadId ? ['goal-loop', threadId] : null,
        async () => {
            const [goal, loop] = await Promise.all([chatApiClient.getThreadGoal(threadId!), chatApiClient.getThreadLoop(threadId!)]);
            return { goal: goal.goal, loop: loop.loop };
        },
        { revalidateOnFocus: false, refreshInterval: 15_000, dedupingInterval: 5_000 }
    );

    // A turn ending is when either of these changes, so listen to the same
    // broadcast the rest of the app uses rather than polling faster.
    useEffect(() => {
        if (!threadId) return;
        const onUpdate = () => void mutate();
        window.addEventListener('alma:thread-activity', onUpdate);
        return () => window.removeEventListener('alma:thread-activity', onUpdate);
    }, [threadId, mutate]);

    const goal = data?.goal && !data.goal.achievedAt ? data.goal : null;
    const loop = data?.loop && !data.loop.stoppedAt ? data.loop : null;
    if (!threadId || (!goal && !loop) || dismissed === threadId) return null;

    const stop = async (which: 'goal' | 'loop') => {
        if (which === 'goal') await chatApiClient.clearThreadGoal(threadId);
        else await chatApiClient.stopThreadLoop(threadId);
        void mutate();
    };

    return (
        // Below the header, never over it. At top-2 this sat on the thread title
        // and the window chrome, which is exactly the furniture that must not
        // move or be covered.
        <div className="pointer-events-none fixed inset-x-0 top-12 z-30 flex justify-center">
            <div className="pointer-events-auto flex max-w-[min(680px,90vw)] flex-col gap-1 rounded-md border border-border bg-popover/95 px-3 py-2 text-xs shadow-sm backdrop-blur">
                {goal && (
                    <div className="flex items-start gap-2">
                        <Target size={13} className="mt-0.5 shrink-0 text-muted-foreground" />
                        <div className="min-w-0 flex-1">
                            <div className="truncate text-left font-medium">{goal.condition}</div>
                            <div className="truncate text-left text-muted-foreground">
                                {goal.turnsEvaluated} turn{goal.turnsEvaluated === 1 ? '' : 's'}
                                {goal.lastReason ? ` · ${goal.lastReason}` : ''}
                            </div>
                        </div>
                        <button type="button" onClick={() => stop('goal')} className="shrink-0 rounded px-1.5 py-0.5 hover:bg-muted" title="Clear goal">
                            Clear
                        </button>
                    </div>
                )}
                {loop && (
                    <div className="flex items-start gap-2">
                        <RefreshCw size={13} className="mt-0.5 shrink-0 text-muted-foreground" />
                        <div className="min-w-0 flex-1">
                            <div className="truncate text-left font-medium">{loop.prompt}</div>
                            <div className="truncate text-left text-muted-foreground">
                                every {Math.round(loop.intervalMs / 60_000)}m · {loop.iterations} run{loop.iterations === 1 ? '' : 's'}
                            </div>
                        </div>
                        <button type="button" onClick={() => stop('loop')} className="shrink-0 rounded px-1.5 py-0.5 hover:bg-muted" title="Stop loop">
                            Stop
                        </button>
                    </div>
                )}
                <button
                    type="button"
                    onClick={() => setDismissed(threadId)}
                    className="absolute right-1 top-1 rounded p-0.5 text-muted-foreground hover:bg-muted"
                    title="Hide (it keeps running)"
                >
                    <X size={11} />
                </button>
            </div>
        </div>
    );
}
