import { useEffect, useRef, useState } from 'react';
import { useLocation } from 'react-router-dom';
import useSWR from 'swr';
import { Pause, Pencil, Play, RefreshCw, Target, Trash2 } from 'lucide-react';
import { chatApiClient } from '@/services';
import { cn } from '@/lib/utils';
import type { ThreadGoal, ThreadLoop } from '@/services/chatApiClient';

/**
 * The running goal or loop, shown where the work is: one row directly above the
 * composer, in the message column, sharing the shape of the task card above it.
 *
 * It began as a floating strip pinned to the top of the window, which covered
 * the thread title and the window chrome — furniture that must stay put and stay
 * visible. Anchoring it to the composer fixes that by construction: it is part
 * of the conversation column rather than something laid over it.
 *
 * Three controls, and the middle two are why this is not just a label. Pause
 * keeps the goal — condition, turn count, last verdict — and only stops it
 * spending turns; edit changes the condition in place. Both are distinct from
 * delete, which throws all of it away. A goal you can only kill is one you turn
 * off and never turn back on.
 */
export function GoalLoopIndicator() {
    const location = useLocation();
    const threadId = location.pathname.startsWith('/chat/') ? location.pathname.slice('/chat/'.length) : null;
    const [editing, setEditing] = useState(false);
    const [draft, setDraft] = useState('');
    const inputRef = useRef<HTMLInputElement>(null);

    const { data, mutate } = useSWR<{ goal: ThreadGoal | null; loop: ThreadLoop | null }>(
        threadId ? ['goal-loop', threadId] : null,
        async () => {
            const [goal, loop] = await Promise.all([chatApiClient.getThreadGoal(threadId!), chatApiClient.getThreadLoop(threadId!)]);
            return { goal: goal.goal, loop: loop.loop };
        },
        { revalidateOnFocus: false, refreshInterval: 10_000, dedupingInterval: 3_000 }
    );

    useEffect(() => {
        if (editing) inputRef.current?.focus();
    }, [editing]);

    const goal = data?.goal && !data.goal.achievedAt ? data.goal : null;
    const loop = data?.loop && !data.loop.stoppedAt ? data.loop : null;
    if (!threadId || (!goal && !loop)) return null;

    const paused = !!goal?.pausedAt;

    const act = async (fn: () => Promise<unknown>) => {
        await fn();
        void mutate();
    };

    const saveEdit = async () => {
        const next = draft.trim();
        setEditing(false);
        if (!next || next === goal?.condition) return;
        await act(() => chatApiClient.editThreadGoal(threadId, next));
    };

    const iconBtn = 'rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground';
    const row = 'flex items-center gap-2 rounded-lg border border-border/60 bg-muted/40 px-3 py-2';

    return (
        <div className="mb-2 flex flex-col gap-1.5">
            {goal && (
                <div className={row}>
                    <Target size={15} className={cn('shrink-0 text-muted-foreground', !paused && 'animate-pulse')} />
                    <span className="shrink-0 text-sm font-medium">{paused ? '已暂停的目标' : '进行中的目标'}</span>
                    {editing ? (
                        <input
                            ref={inputRef}
                            value={draft}
                            onChange={e => setDraft(e.target.value)}
                            onBlur={() => void saveEdit()}
                            onKeyDown={e => {
                                if (e.key === 'Enter') void saveEdit();
                                if (e.key === 'Escape') setEditing(false);
                            }}
                            className="min-w-0 flex-1 rounded border border-border bg-background px-2 py-0.5 text-sm outline-none"
                        />
                    ) : (
                        <span className="min-w-0 flex-1 truncate text-left text-sm text-muted-foreground" title={goal.lastReason || goal.condition}>
                            {goal.condition}
                        </span>
                    )}
                    <div className="flex shrink-0 items-center gap-0.5">
                        <button
                            type="button"
                            title={paused ? '继续' : '暂停'}
                            onClick={() => void act(() => chatApiClient.setThreadGoalPaused(threadId, !paused))}
                            className={iconBtn}
                        >
                            {paused ? <Play size={15} /> : <Pause size={15} />}
                        </button>
                        <button
                            type="button"
                            title="编辑"
                            onClick={() => {
                                setDraft(goal.condition);
                                setEditing(true);
                            }}
                            className={iconBtn}
                        >
                            <Pencil size={15} />
                        </button>
                        <button type="button" title="删除" onClick={() => void act(() => chatApiClient.clearThreadGoal(threadId))} className={iconBtn}>
                            <Trash2 size={15} />
                        </button>
                    </div>
                </div>
            )}

            {loop && (
                <div className={row}>
                    <RefreshCw size={15} className="shrink-0 text-muted-foreground" />
                    <span className="shrink-0 text-sm font-medium">循环中</span>
                    <span className="min-w-0 flex-1 truncate text-left text-sm text-muted-foreground">{loop.prompt}</span>
                    <span className="shrink-0 text-xs text-muted-foreground">
                        每 {Math.round(loop.intervalMs / 60_000)} 分钟 · 第 {loop.iterations} 次
                    </span>
                    <button type="button" title="停止" onClick={() => void act(() => chatApiClient.stopThreadLoop(threadId))} className={iconBtn}>
                        <Trash2 size={15} />
                    </button>
                </div>
            )}
        </div>
    );
}
