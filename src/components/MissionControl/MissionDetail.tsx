import { ArrowLeft, Users, Target, Clock, CheckCircle2, Circle, AlertCircle } from 'lucide-react';
import type { Mission } from './MissionCard';

const goalStatusIcon = {
    completed: <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400" />,
    active: <AlertCircle className="w-3.5 h-3.5 text-cyan-400 animate-pulse" />,
    pending: <Circle className="w-3.5 h-3.5 text-slate-600" />,
};

const statusBadge = {
    pending: 'border-amber-500/40 text-amber-400 bg-amber-500/10',
    active: 'border-cyan-500/40 text-cyan-400 bg-cyan-500/10',
    completed: 'border-emerald-500/40 text-emerald-400 bg-emerald-500/10',
    cancelled: 'border-red-500/40 text-red-400 bg-red-500/10',
};

function formatTimestamp(iso: string): string {
    const d = new Date(iso);
    return d.toLocaleString(undefined, {
        month: 'short',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
    });
}

function TimelineEvent({ log, isLast }: { log: { text: string; at: string }; isLast: boolean }) {
    return (
        <div className="relative flex gap-3 pb-6 last:pb-0">
            {/* Vertical line */}
            {!isLast && <div className="absolute left-[5px] top-3 bottom-0 w-px bg-gradient-to-b from-cyan-500/30 to-transparent" />}
            {/* Dot */}
            <div className="relative z-10 mt-1.5 w-[11px] h-[11px] rounded-full border-2 border-cyan-500/50 bg-[#0a0e17] flex-shrink-0" />
            {/* Content */}
            <div className="min-w-0 flex-1">
                <p className="text-xs text-slate-300 leading-relaxed">{log.text}</p>
                <span className="text-[10px] font-mono text-slate-600 mt-0.5 block">{formatTimestamp(log.at)}</span>
            </div>
        </div>
    );
}

export function MissionDetail({ mission, onBack }: { mission: Mission; onBack: () => void }) {
    const completedGoals = mission.goals.filter(g => g.status === 'completed').length;
    const pct = mission.goals.length > 0 ? (completedGoals / mission.goals.length) * 100 : 0;

    return (
        <div className="space-y-6">
            {/* Back button + header */}
            <div>
                <button onClick={onBack} className="inline-flex items-center gap-1.5 text-xs text-slate-500 hover:text-cyan-400 transition-colors mb-4">
                    <ArrowLeft className="w-3.5 h-3.5" />
                    All Missions
                </button>

                <div className="flex items-start justify-between gap-4">
                    <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2 mb-2">
                            <span className="font-mono text-xs text-slate-500">{mission.id}</span>
                            <span
                                className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold tracking-wider ${statusBadge[mission.status]}`}
                            >
                                {mission.status.toUpperCase()}
                            </span>
                        </div>
                        <h2 className="text-base text-slate-100 leading-relaxed">{mission.description}</h2>
                    </div>
                </div>
            </div>

            {/* Stats row */}
            <div className="grid grid-cols-3 gap-3">
                {[
                    { icon: <Target className="w-4 h-4" />, label: 'Objectives', value: `${completedGoals}/${mission.goals.length}` },
                    { icon: <Users className="w-4 h-4" />, label: 'Agents', value: String(mission.agents.length) },
                    { icon: <Clock className="w-4 h-4" />, label: 'Created', value: formatTimestamp(mission.createdAt) },
                ].map(stat => (
                    <div key={stat.label} className="rounded-lg border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl p-3 text-center">
                        <div className="flex justify-center text-cyan-400/60 mb-1">{stat.icon}</div>
                        <div className="text-sm font-mono text-slate-200">{stat.value}</div>
                        <div className="text-[10px] text-slate-500 mt-0.5">{stat.label}</div>
                    </div>
                ))}
            </div>

            {/* Progress */}
            <div className="rounded-xl border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl p-4">
                <div className="flex items-center justify-between text-xs mb-2">
                    <span className="text-slate-400">Mission Progress</span>
                    <span className="font-mono text-cyan-400">{Math.round(pct)}%</span>
                </div>
                <div className="h-2 rounded-full bg-slate-700/50 overflow-hidden">
                    <div
                        className="h-full rounded-full bg-gradient-to-r from-cyan-500 to-cyan-400 transition-all duration-700"
                        style={{
                            width: `${pct}%`,
                            boxShadow: pct > 0 ? '0 0 12px rgba(6, 182, 212, 0.4)' : 'none',
                        }}
                    />
                </div>
            </div>

            {/* Objectives */}
            <div className="rounded-xl border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl p-4">
                <h3 className="text-xs font-semibold text-slate-400 uppercase tracking-wider mb-3">Objectives</h3>
                <div className="space-y-2.5">
                    {mission.goals.map(goal => (
                        <div key={goal.id} className="flex items-start gap-2.5">
                            <div className="mt-0.5">{goalStatusIcon[goal.status]}</div>
                            <div className="min-w-0 flex-1">
                                <p
                                    className={`text-xs leading-relaxed ${goal.status === 'completed' ? 'text-slate-500 line-through' : goal.status === 'active' ? 'text-slate-200' : 'text-slate-400'}`}
                                >
                                    {goal.text}
                                </p>
                            </div>
                            <span className="font-mono text-[10px] text-slate-600 flex-shrink-0">{goal.id}</span>
                        </div>
                    ))}
                </div>
            </div>

            {/* Agents */}
            <div className="rounded-xl border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl p-4">
                <h3 className="text-xs font-semibold text-slate-400 uppercase tracking-wider mb-3">Assigned Agents</h3>
                <div className="space-y-2">
                    {mission.agents.map(agent => (
                        <div key={agent.taskId} className="flex items-center justify-between rounded-lg border border-white/[0.04] bg-white/[0.02] px-3 py-2">
                            <div className="flex items-center gap-2">
                                <div className="w-6 h-6 rounded-full bg-cyan-500/10 border border-cyan-500/20 flex items-center justify-center">
                                    <Users className="w-3 h-3 text-cyan-400" />
                                </div>
                                <span className="text-xs text-slate-300">{agent.role}</span>
                            </div>
                            <span className="font-mono text-[10px] text-slate-600">{agent.taskId}</span>
                        </div>
                    ))}
                </div>
            </div>

            {/* Timeline */}
            <div className="rounded-xl border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl p-4">
                <h3 className="text-xs font-semibold text-slate-400 uppercase tracking-wider mb-4">Mission Log</h3>
                <div>
                    {[...mission.logs].reverse().map((log, i) => (
                        <TimelineEvent key={`${log.at}-${i}`} log={log} isLast={i === mission.logs.length - 1} />
                    ))}
                </div>
            </div>

            {/* Summary */}
            {mission.summary && (
                <div className="rounded-xl border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl p-4">
                    <h3 className="text-xs font-semibold text-slate-400 uppercase tracking-wider mb-2">Summary</h3>
                    <p className="text-xs text-slate-300 leading-relaxed">{mission.summary}</p>
                </div>
            )}
        </div>
    );
}
