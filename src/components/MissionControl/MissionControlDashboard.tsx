import { useState, useEffect, useCallback } from 'react';
import { Rocket, Activity, CheckCircle2, Target, RefreshCw } from 'lucide-react';
import { MissionCard, type Mission } from './MissionCard';
import { MissionDetail } from './MissionDetail';

interface MissionStats {
    total: number;
    active: number;
    completed: number;
    cancelled: number;
    totalGoals: number;
    completedGoals: number;
    totalAgents: number;
}

type FilterStatus = 'all' | 'active' | 'completed' | 'cancelled';

const REFRESH_INTERVAL = 10_000;

function StatCard({ icon, label, value, accent }: { icon: React.ReactNode; label: string; value: number | string; accent?: string }) {
    return (
        <div className="rounded-xl border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl p-4 flex items-center gap-3">
            <div className={`w-9 h-9 rounded-lg flex items-center justify-center ${accent ?? 'bg-cyan-500/10 text-cyan-400'}`}>{icon}</div>
            <div>
                <div className="text-lg font-mono font-semibold text-slate-100">{value}</div>
                <div className="text-[10px] uppercase tracking-wider text-slate-500">{label}</div>
            </div>
        </div>
    );
}

const filterButtons: { key: FilterStatus; label: string }[] = [
    { key: 'all', label: 'All' },
    { key: 'active', label: 'Active' },
    { key: 'completed', label: 'Completed' },
    { key: 'cancelled', label: 'Cancelled' },
];

export function MissionControlDashboard() {
    const [missions, setMissions] = useState<Mission[]>([]);
    const [stats, setStats] = useState<MissionStats | null>(null);
    const [selectedMission, setSelectedMission] = useState<Mission | null>(null);
    const [filter, setFilter] = useState<FilterStatus>('all');
    const [isLoading, setIsLoading] = useState(true);
    const [baseURL, setBaseURL] = useState('');
    const [lastRefresh, setLastRefresh] = useState<Date>(new Date());

    const fetchData = useCallback(async (url: string) => {
        try {
            const [missionsRes, statsRes] = await Promise.all([fetch(`${url}/api/missions`), fetch(`${url}/api/missions/stats`)]);
            if (missionsRes.ok) {
                const data = await missionsRes.json();
                setMissions(data);
            }
            if (statsRes.ok) {
                const data = await statsRes.json();
                setStats(data);
            }
            setLastRefresh(new Date());
        } catch (err) {
            console.error('Failed to fetch missions:', err);
        } finally {
            setIsLoading(false);
        }
    }, []);

    // Init
    useEffect(() => {
        const init = async () => {
            try {
                const info = await window.apiServer.getInfo();
                if (info.baseURL) {
                    setBaseURL(info.baseURL);
                    fetchData(info.baseURL);
                }
            } catch (err) {
                console.error('Error initializing mission control:', err);
                setIsLoading(false);
            }
        };
        init();
    }, [fetchData]);

    // Auto-refresh
    useEffect(() => {
        if (!baseURL) return;
        const interval = setInterval(() => fetchData(baseURL), REFRESH_INTERVAL);
        return () => clearInterval(interval);
    }, [baseURL, fetchData]);

    const filteredMissions = filter === 'all' ? missions : missions.filter(m => m.status === filter);

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-full">
                <div className="text-center space-y-3">
                    <div className="w-10 h-10 rounded-full border-2 border-cyan-500/30 border-t-cyan-400 animate-spin mx-auto" />
                    <p className="text-xs text-slate-500 font-mono">LOADING MISSIONS...</p>
                </div>
            </div>
        );
    }

    // Detail view
    if (selectedMission) {
        // Get latest version from missions array
        const latest = missions.find(m => m.id === selectedMission.id) || selectedMission;
        return (
            <div className="p-6 overflow-y-auto h-full custom-scrollbar">
                <MissionDetail mission={latest} onBack={() => setSelectedMission(null)} />
            </div>
        );
    }

    return (
        <div className="p-6 overflow-y-auto h-full custom-scrollbar space-y-6">
            {/* Stats row */}
            {stats && (
                <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
                    <StatCard icon={<Rocket className="w-4 h-4" />} label="Total Missions" value={stats.total} />
                    <StatCard icon={<Activity className="w-4 h-4" />} label="Active" value={stats.active} accent="bg-cyan-500/10 text-cyan-400" />
                    <StatCard
                        icon={<CheckCircle2 className="w-4 h-4" />}
                        label="Completed"
                        value={stats.completed}
                        accent="bg-emerald-500/10 text-emerald-400"
                    />
                    <StatCard icon={<Target className="w-4 h-4" />} label="Objectives" value={`${stats.completedGoals}/${stats.totalGoals}`} />
                </div>
            )}

            {/* Filter + refresh */}
            <div className="flex items-center justify-between">
                <div className="flex items-center gap-1 rounded-lg border border-white/[0.06] bg-white/[0.02] p-0.5">
                    {filterButtons.map(btn => (
                        <button
                            key={btn.key}
                            onClick={() => setFilter(btn.key)}
                            className={`px-3 py-1 text-[11px] font-medium rounded-md transition-all ${
                                filter === btn.key ? 'bg-cyan-500/15 text-cyan-400' : 'text-slate-500 hover:text-slate-300'
                            }`}
                        >
                            {btn.label}
                        </button>
                    ))}
                </div>

                <div className="flex items-center gap-2">
                    <span className="text-[10px] font-mono text-slate-600">{lastRefresh.toLocaleTimeString()}</span>
                    <button
                        onClick={() => baseURL && fetchData(baseURL)}
                        className="p-1.5 rounded-lg text-slate-500 hover:text-cyan-400 hover:bg-white/[0.04] transition-colors"
                    >
                        <RefreshCw className="w-3.5 h-3.5" />
                    </button>
                </div>
            </div>

            {/* Missions grid */}
            {filteredMissions.length === 0 ? (
                <div className="flex flex-col items-center justify-center py-16 text-center">
                    <Rocket className="w-10 h-10 text-slate-700 mb-3" />
                    <p className="text-sm text-slate-500">No missions found</p>
                    <p className="text-[11px] text-slate-600 mt-1">{filter !== 'all' ? 'Try a different filter' : 'Missions will appear here'}</p>
                </div>
            ) : (
                <div className="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-4">
                    {filteredMissions.map(mission => (
                        <MissionCard key={mission.id} mission={mission} onClick={setSelectedMission} />
                    ))}
                </div>
            )}
        </div>
    );
}
