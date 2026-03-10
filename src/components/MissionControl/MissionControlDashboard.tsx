import { useState, useEffect, useCallback } from 'react';
import { Rocket, Activity, CheckCircle2, XCircle, Clock, Target, RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { MissionCard, type Mission } from './MissionCard';
import { MissionDetail } from './MissionDetail';

interface MissionStats {
    total: number;
    pending: number;
    active: number;
    completed: number;
    cancelled: number;
    totalGoals: number;
    completedGoals: number;
    totalAgents: number;
}

const REFRESH_INTERVAL = 10_000;

interface KanbanColumnDef {
    key: Mission['status'];
    labelKey: string;
    icon: React.ReactNode;
    dotClass: string;
    countKey: keyof MissionStats;
    emptyKey: string;
}

const columns: KanbanColumnDef[] = [
    {
        key: 'pending',
        labelKey: 'missionControl.status.pending',
        icon: <Clock className="w-3.5 h-3.5" />,
        dotClass: 'bg-amber-400',
        countKey: 'pending',
        emptyKey: 'missionControl.empty.pending',
    },
    {
        key: 'active',
        labelKey: 'missionControl.status.active',
        icon: <Activity className="w-3.5 h-3.5" />,
        dotClass: 'bg-cyan-400 animate-pulse',
        countKey: 'active',
        emptyKey: 'missionControl.empty.active',
    },
    {
        key: 'completed',
        labelKey: 'missionControl.status.completed',
        icon: <CheckCircle2 className="w-3.5 h-3.5" />,
        dotClass: 'bg-emerald-400',
        countKey: 'completed',
        emptyKey: 'missionControl.empty.completed',
    },
    {
        key: 'cancelled',
        labelKey: 'missionControl.status.cancelled',
        icon: <XCircle className="w-3.5 h-3.5" />,
        dotClass: 'bg-red-400',
        countKey: 'cancelled',
        emptyKey: 'missionControl.empty.cancelled',
    },
];

function StatPill({ icon, label, value }: { icon: React.ReactNode; label: string; value: number | string }) {
    return (
        <div className="flex items-center gap-2 rounded-lg border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl px-3 py-1.5">
            <span className="text-cyan-400/60">{icon}</span>
            <span className="text-[10px] uppercase tracking-wider text-slate-500">{label}</span>
            <span className="font-mono text-sm font-semibold text-slate-200">{value}</span>
        </div>
    );
}

function KanbanColumn({ col, missions, count, onSelect }: { col: KanbanColumnDef; missions: Mission[]; count: number; onSelect: (m: Mission) => void }) {
    const { t } = useTranslation();
    return (
        <div className="flex flex-col min-w-0 flex-1">
            {/* Column header */}
            <div className="flex items-center gap-2 px-1 mb-3">
                <span className={`w-2 h-2 rounded-full ${col.dotClass}`} />
                <span className="text-xs font-semibold text-slate-400 uppercase tracking-wider">{t(col.labelKey)}</span>
                <span className="ml-auto font-mono text-[11px] text-slate-600">{count}</span>
            </div>

            {/* Cards area */}
            <div className="flex-1 rounded-xl border border-white/[0.04] bg-white/[0.01] p-2 space-y-2 overflow-y-auto custom-scrollbar min-h-[200px]">
                {missions.length === 0 ? (
                    <div className="flex items-center justify-center h-32 text-[11px] text-slate-600">{t(col.emptyKey)}</div>
                ) : (
                    missions.map(m => <MissionCard key={m.id} mission={m} onClick={onSelect} />)
                )}
            </div>
        </div>
    );
}

export function MissionControlDashboard() {
    const [missions, setMissions] = useState<Mission[]>([]);
    const [stats, setStats] = useState<MissionStats | null>(null);
    const [selectedMission, setSelectedMission] = useState<Mission | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [baseURL, setBaseURL] = useState('');
    const [lastRefresh, setLastRefresh] = useState<Date>(new Date());

    const fetchData = useCallback(async (url: string) => {
        try {
            const [missionsRes, statsRes] = await Promise.all([fetch(`${url}/api/missions`), fetch(`${url}/api/missions/stats`)]);
            if (missionsRes.ok) {
                const data = await missionsRes.json();
                setMissions(Array.isArray(data) ? data : []);
            }
            if (statsRes.ok) setStats(await statsRes.json());
            setLastRefresh(new Date());
        } catch (err) {
            console.error('Failed to fetch missions:', err);
        } finally {
            setIsLoading(false);
        }
    }, []);

    useEffect(() => {
        const init = async () => {
            try {
                let url = '';
                if (window.apiServer?.getInfo) {
                    const info = await window.apiServer.getInfo();
                    url = info.baseURL || '';
                }
                // Fallback: try localhost API server
                if (!url) {
                    const candidates = ['http://localhost:23001', 'http://localhost:23002', 'http://localhost:23003'];
                    for (const c of candidates) {
                        try {
                            const r = await fetch(`${c}/api/health`, { signal: AbortSignal.timeout(2000) });
                            if (r.ok) {
                                const data = await r.json();
                                if (data?.status === 'ok') {
                                    url = c;
                                    break;
                                }
                            }
                        } catch {
                            /* try next */
                        }
                    }
                }
                if (url) {
                    setBaseURL(url);
                    fetchData(url);
                } else {
                    setIsLoading(false);
                }
            } catch (err) {
                console.error('Error initializing mission control:', err);
                setIsLoading(false);
            }
        };
        init();
    }, [fetchData]);

    useEffect(() => {
        if (!baseURL) return;
        const interval = setInterval(() => fetchData(baseURL), REFRESH_INTERVAL);
        return () => clearInterval(interval);
    }, [baseURL, fetchData]);

    const { t } = useTranslation();

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-full">
                <div className="text-center space-y-3">
                    <div className="w-10 h-10 rounded-full border-2 border-cyan-500/30 border-t-cyan-400 animate-spin mx-auto" />
                    <p className="text-xs text-slate-500 font-mono">{t('missionControl.loading')}</p>
                </div>
            </div>
        );
    }

    // Detail view
    if (selectedMission) {
        const latest = missions.find(m => m.id === selectedMission.id) || selectedMission;
        return (
            <div className="p-6 overflow-y-auto h-full custom-scrollbar">
                <MissionDetail mission={latest} onBack={() => setSelectedMission(null)} />
            </div>
        );
    }

    // Group missions by status
    const grouped: Record<Mission['status'], Mission[]> = { pending: [], active: [], completed: [], cancelled: [] };
    for (const m of missions ?? []) {
        if (grouped[m.status]) grouped[m.status].push(m);
    }

    return (
        <div className="flex flex-col h-full overflow-hidden">
            {/* Top stats bar */}
            <div className="flex items-center gap-3 px-6 py-3 border-b border-white/[0.04] flex-shrink-0 overflow-x-auto">
                {stats && (
                    <>
                        <StatPill icon={<Rocket className="w-3.5 h-3.5" />} label={t('missionControl.total')} value={stats.total} />
                        <StatPill
                            icon={<Target className="w-3.5 h-3.5" />}
                            label={t('missionControl.objectives')}
                            value={`${stats.completedGoals}/${stats.totalGoals}`}
                        />
                    </>
                )}
                <div className="ml-auto flex items-center gap-2 flex-shrink-0">
                    <span className="text-[10px] font-mono text-slate-600">{lastRefresh.toLocaleTimeString()}</span>
                    <button
                        onClick={() => baseURL && fetchData(baseURL)}
                        className="p-1.5 rounded-lg text-slate-500 hover:text-cyan-400 hover:bg-white/[0.04] transition-colors"
                    >
                        <RefreshCw className="w-3.5 h-3.5" />
                    </button>
                </div>
            </div>

            {/* Kanban columns */}
            <div className="flex-1 flex gap-4 p-6 overflow-hidden min-h-0">
                {columns.map(col => (
                    <KanbanColumn
                        key={col.key}
                        col={col}
                        missions={grouped[col.key]}
                        count={(stats?.[col.countKey] as number) ?? 0}
                        onSelect={setSelectedMission}
                    />
                ))}
            </div>
        </div>
    );
}
