import { useState, useEffect, useCallback, useMemo, useRef } from 'react';
import { Target, CheckCircle2, Circle, AlertTriangle, Loader2, ChevronDown, ExternalLink, RotateCcw, XCircle, Clock, Zap } from 'lucide-react';
import { useTranslation } from 'react-i18next';

interface MissionGoal {
    id: string | number;
    text: string;
    status: string;
    note?: string;
}

interface MissionData {
    id: string;
    description: string;
    status: string;
    goals: MissionGoal[];
    agents: Array<{ taskId: string; role: string; goalId?: number }>;
    completedAt?: string;
    createdAt?: string;
}

// --- Status config ---

const statusConfig: Record<string, { labelKey: string; color: string; bg: string; border: string; icon: string; pulse?: boolean }> = {
    active: {
        labelKey: 'missionControl.status.activeUpper',
        color: 'text-cyan-400',
        bg: 'bg-cyan-500/8',
        border: 'border-cyan-500/20',
        icon: 'text-cyan-400',
        pulse: true,
    },
    completed: {
        labelKey: 'missionControl.status.completedUpper',
        color: 'text-emerald-400',
        bg: 'bg-emerald-500/8',
        border: 'border-emerald-500/20',
        icon: 'text-emerald-400',
    },
    pending: {
        labelKey: 'missionControl.status.pendingUpper',
        color: 'text-amber-400',
        bg: 'bg-amber-500/8',
        border: 'border-amber-500/20',
        icon: 'text-amber-400',
    },
    cancelled: {
        labelKey: 'missionControl.status.cancelledUpper',
        color: 'text-red-400',
        bg: 'bg-red-500/8',
        border: 'border-red-500/20',
        icon: 'text-red-400',
    },
};

// --- Goal status icons ---

function GoalStatusIcon({ status }: { status: string }) {
    switch (status) {
        case 'done':
        case 'completed':
            return <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400 flex-shrink-0" />;
        case 'in-progress':
        case 'active':
            return <Loader2 className="w-3.5 h-3.5 text-cyan-400 animate-spin flex-shrink-0" />;
        case 'blocked':
            return <AlertTriangle className="w-3.5 h-3.5 text-amber-400 flex-shrink-0" />;
        default:
            return <Circle className="w-3.5 h-3.5 text-muted-foreground/40 flex-shrink-0" />;
    }
}

// --- Elapsed time helper ---

function useElapsedTime(startTime: string | undefined, isRunning: boolean) {
    const [elapsed, setElapsed] = useState('');

    useEffect(() => {
        if (!startTime) return;

        const update = () => {
            const start = new Date(startTime).getTime();
            const now = Date.now();
            const diffMs = now - start;
            const mins = Math.floor(diffMs / 60000);
            const hrs = Math.floor(mins / 60);
            if (hrs > 0) {
                setElapsed(`${hrs}h ${mins % 60}m`);
            } else if (mins > 0) {
                setElapsed(`${mins}m`);
            } else {
                setElapsed('<1m');
            }
        };

        update();
        if (!isRunning) return;

        const interval = setInterval(update, 30_000);
        return () => clearInterval(interval);
    }, [startTime, isRunning]);

    return elapsed;
}

// --- API helper ---

async function getBaseURL(): Promise<string> {
    if (window.apiServer?.getInfo) {
        const info = await window.apiServer.getInfo();
        if (info.baseURL) return info.baseURL;
    }
    return 'http://localhost:23001';
}

// --- Progress ring ---

function ProgressRing({ pct, size = 32, strokeWidth = 3, className = '' }: { pct: number; size?: number; strokeWidth?: number; className?: string }) {
    const radius = (size - strokeWidth) / 2;
    const circumference = 2 * Math.PI * radius;
    const offset = circumference - (pct / 100) * circumference;

    return (
        <svg width={size} height={size} className={className}>
            <circle cx={size / 2} cy={size / 2} r={radius} fill="none" stroke="currentColor" strokeWidth={strokeWidth} className="text-muted-foreground/10" />
            <circle
                cx={size / 2}
                cy={size / 2}
                r={radius}
                fill="none"
                stroke="currentColor"
                strokeWidth={strokeWidth}
                strokeDasharray={circumference}
                strokeDashoffset={offset}
                strokeLinecap="round"
                className="text-cyan-400 transition-all duration-1000 ease-out"
                transform={`rotate(-90 ${size / 2} ${size / 2})`}
            />
        </svg>
    );
}

// --- Main component ---

export function MissionProgressCard({ missionId, initialText }: { missionId: string; initialText?: string }) {
    const { t } = useTranslation();
    const [mission, setMission] = useState<MissionData | null>(null);
    const [expanded, setExpanded] = useState(false);
    const [error, setError] = useState(false);
    const [retryingGoalId, setRetryingGoalId] = useState<string | number | null>(null);
    const [cancelling, setCancelling] = useState(false);
    const [mounted, setMounted] = useState(false);
    const baseURLRef = useRef<string>('');

    const fetchMission = useCallback(async () => {
        try {
            if (!baseURLRef.current) {
                baseURLRef.current = await getBaseURL();
            }
            const res = await fetch(`${baseURLRef.current}/api/missions/${missionId}`, {
                signal: AbortSignal.timeout(3000),
            });
            if (res.ok) {
                const data = await res.json();
                setMission(data);
                setError(false);
            }
        } catch {
            setError(true);
        }
    }, [missionId]);

    // Initial fetch + polling
    useEffect(() => {
        fetchMission();
        setMounted(true);
    }, [fetchMission]);

    useEffect(() => {
        if (!mission) return;
        // Poll faster for active missions, slower for terminal states
        const isTerminal = mission.status === 'completed' || mission.status === 'cancelled';
        if (isTerminal) return; // No polling needed

        const interval = setInterval(fetchMission, mission.status === 'active' ? 4_000 : 8_000);
        return () => clearInterval(interval);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [fetchMission, mission?.status]);

    const isActive = mission?.status === 'active';
    const isDone = mission?.status === 'completed';
    const isPending = mission?.status === 'pending';
    const isTerminal = isDone || mission?.status === 'cancelled';
    const elapsed = useElapsedTime(mission?.createdAt, !isTerminal);

    const { doneCount, total, pct, hasBlockedGoals } = useMemo(() => {
        if (!mission) return { doneCount: 0, total: 0, pct: 0, hasBlockedGoals: false };
        const done = mission.goals.filter(g => g.status === 'done' || g.status === 'completed').length;
        const tot = mission.goals.length;
        return {
            doneCount: done,
            total: tot,
            pct: tot > 0 ? (done / tot) * 100 : 0,
            hasBlockedGoals: mission.goals.some(g => g.status === 'blocked'),
        };
    }, [mission]);

    const handleRetryGoal = useCallback(
        async (goalId: string | number) => {
            setRetryingGoalId(goalId);
            try {
                if (!baseURLRef.current) {
                    baseURLRef.current = await getBaseURL();
                }
                await fetch(`${baseURLRef.current}/api/missions/${missionId}/goals/${goalId}/retry`, {
                    method: 'POST',
                });
                // Refetch after a short delay to pick up changes
                setTimeout(fetchMission, 500);
            } catch (err) {
                console.error('Failed to retry goal:', err);
            } finally {
                setRetryingGoalId(null);
            }
        },
        [missionId, fetchMission]
    );

    const handleCancelMission = useCallback(async () => {
        setCancelling(true);
        try {
            if (!baseURLRef.current) {
                baseURLRef.current = await getBaseURL();
            }
            // Cancel = reactivate with cancelled intent — use the missions file API
            await fetch(`${baseURLRef.current}/api/missions/${missionId}/cancel`, {
                method: 'POST',
            });
            setTimeout(fetchMission, 500);
        } catch (err) {
            console.error('Failed to cancel mission:', err);
        } finally {
            setCancelling(false);
        }
    }, [missionId, fetchMission]);

    // Fallback
    if (error && !mission) {
        if (initialText) return <div className="text-sm whitespace-pre-wrap">{initialText}</div>;
        return null;
    }
    if (!mission) return null;

    const cfg = statusConfig[mission.status] ?? statusConfig.pending;
    const hasAgents = mission.agents.length > 0;
    const activeAgent = mission.agents.find(a => {
        const goal = mission.goals.find(g => g.id === a.goalId);
        return goal && (goal.status === 'in-progress' || goal.status === 'active');
    });

    return (
        <div
            className={`
                my-3 rounded-xl border overflow-hidden
                transition-all duration-500 ease-out
                ${cfg.bg} ${cfg.border}
                ${mounted ? 'opacity-100 translate-y-0' : 'opacity-0 translate-y-2'}
            `}
        >
            {/* Header */}
            <button onClick={() => setExpanded(!expanded)} className="w-full text-left px-4 py-3 flex items-center gap-3 group">
                {/* Progress ring + status icon */}
                <div className="relative flex-shrink-0">
                    {isActive || isPending ? (
                        <div className="relative">
                            <ProgressRing pct={pct} size={34} strokeWidth={2.5} />
                            <div className="absolute inset-0 flex items-center justify-center">
                                <Target className={`w-3.5 h-3.5 ${cfg.icon}`} />
                            </div>
                        </div>
                    ) : (
                        <div className={`w-[34px] h-[34px] rounded-full flex items-center justify-center ${isDone ? 'bg-emerald-500/15' : 'bg-red-500/15'}`}>
                            {isDone ? <CheckCircle2 className="w-4 h-4 text-emerald-400" /> : <XCircle className="w-4 h-4 text-red-400" />}
                        </div>
                    )}
                    {/* Active pulse dot */}
                    {cfg.pulse && isActive && (
                        <span className="absolute -top-0.5 -right-0.5 flex h-2 w-2">
                            <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-cyan-400 opacity-75" />
                            <span className="relative inline-flex rounded-full h-2 w-2 bg-cyan-400" />
                        </span>
                    )}
                </div>

                {/* Title + meta */}
                <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-2">
                        <span className="text-[13px] font-medium text-foreground/90 truncate">{mission.description}</span>
                    </div>
                    <div className="flex items-center gap-2.5 mt-1">
                        <span className={`text-[9px] font-semibold tracking-wider uppercase ${cfg.color}`}>{t(cfg.labelKey)}</span>
                        <span className="text-muted-foreground/30">·</span>
                        <span className="text-[10px] font-mono text-muted-foreground/60">{t('missionControl.goalsCompleted', { done: doneCount, total })}</span>
                        {elapsed && (
                            <>
                                <span className="text-muted-foreground/30">·</span>
                                <span className="flex items-center gap-1 text-[10px] text-muted-foreground/50">
                                    <Clock className="w-2.5 h-2.5" />
                                    {elapsed}
                                </span>
                            </>
                        )}
                        {activeAgent && (
                            <>
                                <span className="text-muted-foreground/30">·</span>
                                <span className="flex items-center gap-1 text-[10px] text-cyan-400/70">
                                    <Zap className="w-2.5 h-2.5" />
                                    {t('missionControl.agentActive')}
                                </span>
                            </>
                        )}
                    </div>
                </div>

                {/* Expand chevron */}
                <ChevronDown
                    className={`w-4 h-4 text-muted-foreground/40 transition-transform duration-300 group-hover:text-muted-foreground/60 ${
                        expanded ? 'rotate-180' : ''
                    }`}
                />
            </button>

            {/* Expanded content */}
            <div
                className={`
                    overflow-hidden transition-all duration-300 ease-out
                    ${expanded ? 'max-h-[500px] opacity-100' : 'max-h-0 opacity-0'}
                `}
            >
                <div className="px-4 pb-3 border-t border-foreground/[0.04]">
                    {/* Goal list */}
                    <div className="pt-2.5 space-y-0.5">
                        {mission.goals.map((goal, idx) => {
                            const goalDone = goal.status === 'done' || goal.status === 'completed';
                            const goalBlocked = goal.status === 'blocked';
                            const goalActive = goal.status === 'in-progress' || goal.status === 'active';
                            const isRetrying = retryingGoalId === goal.id;

                            return (
                                <div
                                    key={goal.id}
                                    className={`
                                        flex items-start gap-2 py-1.5 px-2 rounded-lg
                                        transition-colors duration-200
                                        ${goalActive ? 'bg-cyan-500/5' : ''}
                                        ${goalBlocked ? 'bg-amber-500/5' : ''}
                                    `}
                                >
                                    <div className="mt-0.5">
                                        <GoalStatusIcon status={goal.status} />
                                    </div>
                                    <div className="flex-1 min-w-0">
                                        <span
                                            className={`text-xs leading-relaxed ${
                                                goalDone
                                                    ? 'text-muted-foreground/40 line-through'
                                                    : goalActive
                                                      ? 'text-foreground/80'
                                                      : goalBlocked
                                                        ? 'text-amber-400/80'
                                                        : 'text-muted-foreground/70'
                                            }`}
                                        >
                                            <span className="text-muted-foreground/30 mr-1.5 font-mono text-[10px]">{idx + 1}.</span>
                                            {goal.text}
                                        </span>
                                        {goal.note && goalBlocked && <p className="text-[10px] text-amber-400/50 mt-0.5 leading-snug">{goal.note}</p>}
                                    </div>
                                    {/* Retry button for blocked goals */}
                                    {goalBlocked && !isTerminal && (
                                        <button
                                            onClick={e => {
                                                e.stopPropagation();
                                                handleRetryGoal(goal.id);
                                            }}
                                            disabled={isRetrying}
                                            className="flex-shrink-0 flex items-center gap-1 px-2 py-0.5 rounded-md
                                                text-[10px] font-medium
                                                text-amber-400/70 hover:text-amber-300 hover:bg-amber-500/10
                                                transition-colors duration-200
                                                disabled:opacity-50"
                                            title={t('missionControl.retryGoal')}
                                        >
                                            <RotateCcw className={`w-3 h-3 ${isRetrying ? 'animate-spin' : ''}`} />
                                            {isRetrying ? t('missionControl.retrying') : t('missionControl.retry')}
                                        </button>
                                    )}
                                </div>
                            );
                        })}
                    </div>

                    {/* Progress bar (full width) */}
                    <div className="mt-3 h-1 rounded-full bg-muted-foreground/10 overflow-hidden">
                        <div
                            className={`h-full rounded-full transition-all duration-1000 ease-out ${
                                isDone
                                    ? 'bg-emerald-400'
                                    : hasBlockedGoals
                                      ? 'bg-gradient-to-r from-cyan-500 to-amber-400'
                                      : 'bg-gradient-to-r from-cyan-500 to-cyan-400'
                            }`}
                            style={{ width: `${pct}%` }}
                        />
                    </div>

                    {/* Action bar */}
                    <div className="mt-2.5 flex items-center justify-between">
                        <button
                            onClick={e => {
                                e.stopPropagation();
                                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                                (window as any).apiServer?.openMissionControl?.(mission.id);
                            }}
                            className="flex items-center gap-1.5 text-[10px] text-muted-foreground/50 hover:text-foreground/70 transition-colors"
                        >
                            <ExternalLink className="w-3 h-3" />
                            {t('missionControl.openInMissionControl')}
                        </button>

                        {/* Cancel button for active/pending missions */}
                        {!isTerminal && (
                            <button
                                onClick={e => {
                                    e.stopPropagation();
                                    handleCancelMission();
                                }}
                                disabled={cancelling}
                                className="flex items-center gap-1 text-[10px] text-red-400/50 hover:text-red-400 transition-colors disabled:opacity-50"
                            >
                                <XCircle className="w-3 h-3" />
                                {cancelling ? t('missionControl.cancelling') : t('missionControl.cancelMission')}
                            </button>
                        )}

                        {/* Agent count badge */}
                        {hasAgents && (
                            <span className="text-[10px] text-muted-foreground/40 font-mono">
                                {mission.agents.length} {mission.agents.length === 1 ? 'agent' : 'agents'}
                            </span>
                        )}
                    </div>
                </div>
            </div>
        </div>
    );
}
