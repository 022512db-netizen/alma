import { useState, useEffect, useCallback } from 'react';
import { Target, CheckCircle2, Circle, AlertTriangle, Loader2, ChevronDown, ExternalLink } from 'lucide-react';
import { useTranslation } from 'react-i18next';

interface MissionGoal {
    id: string | number;
    text: string;
    status: string;
}

interface MissionData {
    id: string;
    description: string;
    status: string;
    goals: MissionGoal[];
    agents: Array<{ taskId: string; role: string; goalId?: number }>;
    completedAt?: string;
}

const goalIcon: Record<string, React.ReactNode> = {
    done: <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400" />,
    completed: <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400" />,
    'in-progress': <Loader2 className="w-3.5 h-3.5 text-cyan-400 animate-spin" />,
    active: <Loader2 className="w-3.5 h-3.5 text-cyan-400 animate-spin" />,
    pending: <Circle className="w-3.5 h-3.5 text-slate-500" />,
    blocked: <AlertTriangle className="w-3.5 h-3.5 text-amber-400" />,
};

const statusConfig: Record<string, { labelKey: string; color: string; bg: string; glow: string }> = {
    active: {
        labelKey: 'missionControl.status.activeUpper',
        color: 'text-cyan-400',
        bg: 'bg-cyan-500/10 border-cyan-500/30',
        glow: 'shadow-[0_0_15px_rgba(6,182,212,0.15)]',
    },
    completed: {
        labelKey: 'missionControl.status.completedUpper',
        color: 'text-emerald-400',
        bg: 'bg-emerald-500/10 border-emerald-500/30',
        glow: 'shadow-[0_0_15px_rgba(16,185,129,0.15)]',
    },
    pending: { labelKey: 'missionControl.status.pendingUpper', color: 'text-amber-400', bg: 'bg-amber-500/10 border-amber-500/30', glow: '' },
    cancelled: { labelKey: 'missionControl.status.cancelledUpper', color: 'text-red-400', bg: 'bg-red-500/10 border-red-500/30', glow: '' },
};

export function MissionProgressCard({ missionId, initialText }: { missionId: string; initialText?: string }) {
    const { t } = useTranslation();
    const [mission, setMission] = useState<MissionData | null>(null);
    const [expanded, setExpanded] = useState(false);
    const [error, setError] = useState(false);

    const fetchMission = useCallback(async () => {
        try {
            let baseURL = '';
            if (window.apiServer?.getInfo) {
                const info = await window.apiServer.getInfo();
                baseURL = info.baseURL || '';
            }
            if (!baseURL) baseURL = 'http://localhost:23001';
            const res = await fetch(`${baseURL}/api/missions/${missionId}`, { signal: AbortSignal.timeout(3000) });
            if (res.ok) {
                const data = await res.json();
                setMission(data);
                setError(false);
            }
        } catch {
            setError(true);
        }
    }, [missionId]);

    useEffect(() => {
        fetchMission();
        // Poll for updates while mission is active
        const interval = setInterval(fetchMission, 8_000);
        return () => clearInterval(interval);
    }, [fetchMission]);

    if (error || !mission) {
        // Fallback: render as plain text
        if (initialText) return <div className="text-sm whitespace-pre-wrap">{initialText}</div>;
        return null;
    }

    const doneCount = mission.goals.filter(g => g.status === 'done' || g.status === 'completed').length;
    const total = mission.goals.length;
    const pct = total > 0 ? (doneCount / total) * 100 : 0;
    const cfg = statusConfig[mission.status] ?? statusConfig.pending;
    const isActive = mission.status === 'active';
    const isDone = mission.status === 'completed';

    return (
        <div
            className={`
                my-2 rounded-xl border backdrop-blur-xl overflow-hidden
                transition-all duration-500 ease-out
                ${cfg.bg} ${cfg.glow}
                hover:scale-[1.005] hover:border-opacity-60
            `}
        >
            {/* Header */}
            <button onClick={() => setExpanded(!expanded)} className="w-full text-left px-4 py-3 flex items-center gap-3">
                {/* Status indicator */}
                <div className="relative flex-shrink-0">
                    <div
                        className={`w-8 h-8 rounded-lg flex items-center justify-center ${
                            isDone ? 'bg-emerald-500/20' : isActive ? 'bg-cyan-500/20' : 'bg-slate-500/20'
                        }`}
                    >
                        <Target className={`w-4 h-4 ${isDone ? 'text-emerald-400' : isActive ? 'text-cyan-400' : 'text-slate-400'}`} />
                    </div>
                    {isActive && (
                        <span className="absolute -top-0.5 -right-0.5 flex h-2.5 w-2.5">
                            <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-cyan-400 opacity-75" />
                            <span className="relative inline-flex rounded-full h-2.5 w-2.5 bg-cyan-400" />
                        </span>
                    )}
                </div>

                {/* Title + status */}
                <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-2">
                        <span className="text-xs font-medium text-slate-200 truncate">{mission.description}</span>
                        <span className={`text-[9px] font-bold tracking-widest ${cfg.color}`}>{t(cfg.labelKey)}</span>
                    </div>
                    <div className="flex items-center gap-3 mt-1">
                        {/* Mini progress bar */}
                        <div className="flex-1 h-1.5 rounded-full bg-slate-700/50 overflow-hidden max-w-[120px]">
                            <div
                                className={`h-full rounded-full transition-all duration-1000 ease-out ${
                                    isDone ? 'bg-emerald-400' : 'bg-gradient-to-r from-cyan-500 to-cyan-400'
                                }`}
                                style={{ width: `${pct}%` }}
                            />
                        </div>
                        <span className="text-[10px] font-mono text-slate-400">
                            {doneCount}/{total}
                        </span>
                        {mission.agents.length > 0 && (
                            <span className="text-[10px] text-slate-500">
                                {mission.agents.filter(a => a.role?.includes('Claude')).length > 0 ? '🤖' : '👤'} {mission.agents.length}
                            </span>
                        )}
                    </div>
                </div>

                {/* Expand chevron */}
                <ChevronDown className={`w-4 h-4 text-slate-500 transition-transform duration-300 ${expanded ? 'rotate-180' : ''}`} />
            </button>

            {/* Expanded: Goal list */}
            <div
                className={`
                    overflow-hidden transition-all duration-300 ease-out
                    ${expanded ? 'max-h-96 opacity-100' : 'max-h-0 opacity-0'}
                `}
            >
                <div className="px-4 pb-3 space-y-1.5 border-t border-white/[0.06]">
                    <div className="pt-2.5">
                        {mission.goals.map(goal => (
                            <div key={goal.id} className="flex items-center gap-2 py-1">
                                {goalIcon[goal.status] ?? goalIcon.pending}
                                <span
                                    className={`text-xs ${
                                        goal.status === 'done' || goal.status === 'completed'
                                            ? 'text-slate-500 line-through'
                                            : goal.status === 'in-progress' || goal.status === 'active'
                                              ? 'text-slate-200'
                                              : goal.status === 'blocked'
                                                ? 'text-amber-400/80'
                                                : 'text-slate-400'
                                    }`}
                                >
                                    {goal.text}
                                </span>
                            </div>
                        ))}
                    </div>

                    {/* Open in Mission Control */}
                    <button
                        onClick={e => {
                            e.stopPropagation();
                            // Open Mission Control window focused on this mission
                            window.apiServer?.openMissionControl?.(mission.id);
                        }}
                        className="flex items-center gap-1.5 text-[10px] text-cyan-400/60 hover:text-cyan-400 transition-colors pt-1"
                    >
                        <ExternalLink className="w-3 h-3" />
                        {t('missionControl.openInMissionControl')}
                    </button>
                </div>
            </div>
        </div>
    );
}
