import { Users, Target, Clock, ChevronRight } from 'lucide-react';
import { useTranslation } from 'react-i18next';

export interface MissionGoal {
    id: string;
    text: string;
    status: 'completed' | 'done' | 'active' | 'in-progress' | 'pending' | 'blocked';
    note?: string;
}

export interface MissionAgent {
    taskId: string;
    role: string;
    assignedAt: string;
    goalId?: number;
}

export interface MissionLog {
    text: string;
    at: string;
    type?: 'info' | 'progress' | 'warning' | 'error' | 'decision';
    agent?: string;
}

export interface MissionSource {
    type: 'user' | 'agent' | 'cron' | 'heartbeat' | 'group-chat' | 'dm';
    platform?: string; // telegram, discord, etc.
    chatId?: string;
    userId?: string;
    userName?: string;
    triggerMessage?: string;
    threadId?: string;
}

export interface ExecutionRecord {
    id: string;
    agent: string;
    action: string;
    status: 'running' | 'success' | 'failed' | 'skipped';
    startedAt: string;
    completedAt?: string;
    duration?: number; // ms
    output?: string;
    error?: string;
}

export interface CommsMessage {
    from: string;
    text: string;
    at: string;
}

export interface MissionReport {
    generatedAt?: string;
    summary?: string;
    findings?: string[];
    decisions?: string[];
    blockers?: string[];
    nextSteps?: string[];
    metrics?: Record<string, string | number>;
}

export interface Mission {
    id: string;
    description: string;
    status: 'pending' | 'active' | 'completed' | 'cancelled';
    goals: MissionGoal[];
    agents: MissionAgent[];
    logs: MissionLog[];
    source?: MissionSource;
    executions?: ExecutionRecord[];
    report?: MissionReport;
    comms?: CommsMessage[];
    createdAt: string;
    updatedAt: string;
    completedAt: string | null;
    summary: string | null;
}

const statusConfig = {
    pending: {
        labelKey: 'missionControl.status.pendingUpper',
        dotClass: 'bg-amber-400',
        badgeClass: 'border-amber-500/40 text-amber-400 bg-amber-500/10',
    },
    active: {
        labelKey: 'missionControl.status.activeUpper',
        dotClass: 'bg-cyan-400 animate-pulse',
        badgeClass: 'border-cyan-500/40 text-cyan-400 bg-cyan-500/10',
    },
    completed: {
        labelKey: 'missionControl.status.completedUpper',
        dotClass: 'bg-emerald-400',
        badgeClass: 'border-emerald-500/40 text-emerald-400 bg-emerald-500/10',
    },
    cancelled: {
        labelKey: 'missionControl.status.cancelledUpper',
        dotClass: 'bg-red-400',
        badgeClass: 'border-red-500/40 text-red-400 bg-red-500/10',
    },
};

function GoalProgress({ goals }: { goals: MissionGoal[] }) {
    const { t } = useTranslation();
    const completed = goals.filter(g => g.status === 'completed' || g.status === 'done').length;
    const total = goals.length;
    const pct = total > 0 ? (completed / total) * 100 : 0;

    return (
        <div className="space-y-1.5">
            <div className="flex items-center justify-between text-xs">
                <span className="text-slate-400">{t('missionControl.objectives')}</span>
                <span className="font-mono text-cyan-400">
                    {completed}/{total}
                </span>
            </div>
            <div className="h-1.5 rounded-full bg-slate-700/50 overflow-hidden">
                <div
                    className="h-full rounded-full bg-gradient-to-r from-cyan-500 to-cyan-400 transition-all duration-700"
                    style={{
                        width: `${pct}%`,
                        boxShadow: pct > 0 ? '0 0 8px rgba(6, 182, 212, 0.5)' : 'none',
                    }}
                />
            </div>
        </div>
    );
}

export function MissionCard({ mission, onClick }: { mission: Mission; onClick: (mission: Mission) => void }) {
    const { t } = useTranslation();
    const config = statusConfig[mission.status];
    const lastLog = mission.logs[mission.logs.length - 1];

    return (
        <button
            onClick={() => onClick(mission)}
            className="w-full text-left group relative rounded-xl border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl p-5 transition-all duration-300 hover:border-cyan-500/30 hover:bg-white/[0.06] hover:shadow-[0_0_30px_rgba(6,182,212,0.08)]"
        >
            {/* Status badge */}
            <div className="flex items-center justify-between mb-3">
                <span
                    className={`inline-flex items-center gap-1.5 rounded-full border px-2.5 py-0.5 text-[10px] font-semibold tracking-wider ${config.badgeClass}`}
                >
                    <span className={`w-1.5 h-1.5 rounded-full ${config.dotClass}`} />
                    {t(config.labelKey)}
                </span>
                <span className="font-mono text-[11px] text-slate-500">{mission.id}</span>
            </div>

            {/* Description */}
            <p className="text-sm text-slate-200 leading-relaxed mb-4 line-clamp-2">{mission.description}</p>

            {/* Progress bar */}
            <GoalProgress goals={mission.goals} />

            {/* Meta row */}
            <div className="flex items-center gap-4 mt-4 text-[11px] text-slate-500">
                <span className="inline-flex items-center gap-1">
                    <Users className="w-3 h-3" />
                    {mission.agents.length}
                </span>
                <span className="inline-flex items-center gap-1">
                    <Target className="w-3 h-3" />
                    {mission.goals.length}
                </span>
                <span className="inline-flex items-center gap-1">
                    <Clock className="w-3 h-3" />
                    {new Date(mission.updatedAt).toLocaleDateString()}
                </span>
                <ChevronRight className="w-3.5 h-3.5 ml-auto text-slate-600 group-hover:text-cyan-400 transition-colors" />
            </div>

            {/* Last log entry */}
            {lastLog && (
                <div className="mt-3 pt-3 border-t border-white/[0.04]">
                    <p className="text-[11px] text-slate-500 truncate">
                        <span className="text-slate-600 mr-1.5">{t('missionControl.latest')}</span>
                        {lastLog.text}
                    </p>
                </div>
            )}
        </button>
    );
}
