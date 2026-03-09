import { useState, useEffect, useCallback } from 'react';
import { Bot, CheckCircle2, XCircle, Loader2, Clock, Terminal, Cpu, RefreshCw, Zap, ChevronDown } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { AgentLogo } from './AgentLogos';

interface DiscoveredAgent {
    name: string;
    bin: string;
    type: string;
    icon: string;
    installed: boolean;
    path: string | null;
    version: string | null;
}

interface RunningTask {
    id: string;
    description: string;
    type: string;
    model?: string;
    status: string;
    createdAt: string;
    updatedAt: string;
    runMinutes: number;
}

interface RecentTask {
    id: string;
    description: string;
    type: string;
    model?: string;
    status: string;
    success?: boolean;
    createdAt: string;
    completedAt?: string;
    error?: string;
}

interface AgentStats {
    totalDiscovered: number;
    totalRunning: number;
    totalCompleted: number;
    totalFailed: number;
}

interface AgentsData {
    discovered: DiscoveredAgent[];
    running: RunningTask[];
    recent: RecentTask[];
    stats: AgentStats;
}

function formatTimestamp(iso: string): string {
    return new Date(iso).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
}

function StatBadge({ icon, label, value, accent }: { icon: React.ReactNode; label: string; value: number; accent?: string }) {
    return (
        <div className="flex items-center gap-2 rounded-lg border border-white/[0.06] bg-white/[0.03] px-3 py-2">
            <span className={accent ?? 'text-cyan-400/60'}>{icon}</span>
            <span className="text-[10px] uppercase tracking-wider text-slate-500">{label}</span>
            <span className="font-mono text-sm font-semibold text-slate-200">{value}</span>
        </div>
    );
}

function DiscoveredAgentCard({ agent }: { agent: DiscoveredAgent }) {
    const { t } = useTranslation();
    return (
        <div
            className={`rounded-xl border p-4 transition-all ${
                agent.installed ? 'border-emerald-500/20 bg-emerald-500/5 hover:border-emerald-500/30' : 'border-white/[0.04] bg-white/[0.02] opacity-50'
            }`}
        >
            <div className="flex items-center gap-3 mb-2">
                <div
                    className={`w-10 h-10 rounded-xl flex items-center justify-center ${
                        agent.installed ? 'bg-white/[0.06] border border-white/[0.1]' : 'bg-slate-500/10 border border-slate-500/20 opacity-40'
                    }`}
                >
                    <AgentLogo bin={agent.bin} className="w-6 h-6" />
                </div>
                <div className="flex-1 min-w-0">
                    <div className="flex items-center gap-2">
                        <span className="text-sm font-medium text-slate-200">{agent.name}</span>
                        {agent.installed ? (
                            <span className="inline-flex items-center gap-1 text-[9px] px-1.5 py-0.5 rounded-full border border-emerald-500/30 text-emerald-400 bg-emerald-500/10">
                                <CheckCircle2 className="w-2.5 h-2.5" /> {t('missionControl.agents.online')}
                            </span>
                        ) : (
                            <span className="inline-flex items-center gap-1 text-[9px] px-1.5 py-0.5 rounded-full border border-slate-500/30 text-slate-500">
                                {t('missionControl.agents.notFound')}
                            </span>
                        )}
                    </div>
                    <div className="font-mono text-[10px] text-slate-500 truncate">{agent.installed ? agent.path : `$ ${agent.bin}`}</div>
                </div>
            </div>
            {agent.installed && agent.version && (
                <div className="text-[10px] text-slate-500 mt-1">
                    <span className="text-slate-600">{t('missionControl.agents.version')}</span>
                    <span className="font-mono">{agent.version}</span>
                </div>
            )}
            <div className="mt-2 text-[10px] text-slate-600">
                {t('missionControl.agents.type')} <span className="text-slate-400 capitalize">{agent.type}</span>
            </div>
        </div>
    );
}

interface TaskMessage {
    role: string;
    content: string;
    createdAt?: string;
}

function TaskDetailPanel({ taskId }: { taskId: string }) {
    const { t } = useTranslation();
    const [messages, setMessages] = useState<TaskMessage[]>([]);
    const [prompt, setPrompt] = useState('');
    const [loading, setLoading] = useState(true);

    useEffect(() => {
        let cancelled = false;
        const load = async () => {
            try {
                const info = await window.apiServer.getInfo();
                if (!info.baseURL || cancelled) return;
                const res = await fetch(`${info.baseURL}/api/agents/tasks/${taskId}`);
                if (res.ok) {
                    const data = await res.json();
                    if (!cancelled) {
                        setMessages(data.messages ?? []);
                        setPrompt(data.task?.prompt ?? '');
                    }
                }
            } catch {
                /* ignore */
            } finally {
                if (!cancelled) setLoading(false);
            }
        };
        load();
        const interval = setInterval(load, 5000);
        return () => {
            cancelled = true;
            clearInterval(interval);
        };
    }, [taskId]);

    if (loading) {
        return (
            <div className="py-3 text-center">
                <Loader2 className="w-4 h-4 text-cyan-400 animate-spin mx-auto" />
            </div>
        );
    }

    return (
        <div className="mt-3 space-y-2">
            {prompt && (
                <div className="rounded-lg border border-white/[0.04] bg-white/[0.02] p-3">
                    <div className="text-[9px] text-slate-500 uppercase tracking-wider mb-1">{t('missionControl.agents.taskPrompt')}</div>
                    <p className="text-[11px] text-slate-400 leading-relaxed whitespace-pre-wrap">{prompt}</p>
                </div>
            )}
            {messages.length > 0 ? (
                <div className="space-y-1.5 max-h-64 overflow-y-auto custom-scrollbar">
                    {messages.map((msg, i) => (
                        <div
                            key={i}
                            className={`rounded-lg px-3 py-2 text-[11px] leading-relaxed ${
                                msg.role === 'assistant'
                                    ? 'border border-cyan-500/10 bg-cyan-500/5 text-slate-300'
                                    : msg.role === 'user'
                                      ? 'border border-white/[0.04] bg-white/[0.02] text-slate-400'
                                      : 'border border-amber-500/10 bg-amber-500/5 text-slate-400'
                            }`}
                        >
                            <div className="flex items-center gap-2 mb-1">
                                <span className="font-mono text-[9px] text-slate-500 uppercase">
                                    {t(`missionControl.roles.${msg.role}`, { defaultValue: msg.role })}
                                </span>
                                {msg.createdAt && <span className="font-mono text-[9px] text-slate-600">{new Date(msg.createdAt).toLocaleTimeString()}</span>}
                            </div>
                            <p className="whitespace-pre-wrap break-words">{msg.content || t('missionControl.emptyContent')}</p>
                        </div>
                    ))}
                </div>
            ) : (
                <div className="text-[11px] text-slate-600 italic py-2">{t('missionControl.agents.noMessagesRecorded')}</div>
            )}
        </div>
    );
}

function RunningAgentRow({ task }: { task: RunningTask }) {
    const { t } = useTranslation();
    const [expanded, setExpanded] = useState(false);
    return (
        <div className="rounded-lg border border-cyan-500/15 bg-cyan-500/5 px-4 py-3">
            <button onClick={() => setExpanded(!expanded)} className="w-full flex items-center gap-3 text-left">
                <Loader2 className="w-4 h-4 text-cyan-400 animate-spin flex-shrink-0" />
                <div className="flex-1 min-w-0">
                    <p className="text-xs text-slate-200 truncate">{task.description}</p>
                    <div className="flex items-center gap-3 mt-1 text-[10px] text-slate-500">
                        <span className="font-mono">{task.id.substring(0, 8)}</span>
                        <span className="capitalize">{task.type}</span>
                        {task.model && <span className="font-mono">{task.model}</span>}
                        <span className="flex items-center gap-1">
                            <Clock className="w-3 h-3" />
                            {t('missionControl.minutesSuffix', { value: task.runMinutes })}
                        </span>
                        {task.runMinutes > 10 && <span className="text-amber-400">⚠️ {t('missionControl.agents.mayBeStuck')}</span>}
                    </div>
                </div>
                <ChevronDown className={`w-4 h-4 text-slate-500 transition-transform ${expanded ? 'rotate-180' : ''}`} />
            </button>
            {expanded && <TaskDetailPanel taskId={task.id} />}
        </div>
    );
}

function RecentAgentRow({ task }: { task: RecentTask }) {
    const [expanded, setExpanded] = useState(false);
    const isSuccess = task.status === 'completed' && task.success !== false;
    return (
        <div className={`rounded-lg border px-4 py-3 ${isSuccess ? 'border-white/[0.04] bg-white/[0.02]' : 'border-red-500/15 bg-red-500/5'}`}>
            <button onClick={() => setExpanded(!expanded)} className="w-full flex items-center gap-3 text-left">
                {isSuccess ? <CheckCircle2 className="w-4 h-4 text-emerald-400 flex-shrink-0" /> : <XCircle className="w-4 h-4 text-red-400 flex-shrink-0" />}
                <div className="flex-1 min-w-0">
                    <p className="text-xs text-slate-300 truncate">{task.description}</p>
                    <div className="flex items-center gap-3 mt-1 text-[10px] text-slate-500">
                        <span className="font-mono">{task.id.substring(0, 8)}</span>
                        <span className="capitalize">{task.type}</span>
                        {task.model && <span className="font-mono">{task.model}</span>}
                        {task.completedAt && <span>{formatTimestamp(task.completedAt)}</span>}
                    </div>
                    {task.error && <p className="text-[10px] text-red-400/70 mt-1 truncate">{task.error}</p>}
                </div>
                <ChevronDown className={`w-4 h-4 text-slate-500 transition-transform ${expanded ? 'rotate-180' : ''}`} />
            </button>
            {expanded && <TaskDetailPanel taskId={task.id} />}
        </div>
    );
}

export function AgentsPanel() {
    const { t } = useTranslation();
    const [data, setData] = useState<AgentsData | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const [lastRefresh, setLastRefresh] = useState(new Date());

    const [baseURL, setBaseURL] = useState('');

    const resolveBaseURL = useCallback(async (): Promise<string> => {
        if (baseURL) return baseURL;
        try {
            if (window.apiServer?.getInfo) {
                const info = await window.apiServer.getInfo();
                if (info.baseURL) {
                    setBaseURL(info.baseURL);
                    return info.baseURL;
                }
            }
        } catch {
            /* ignore */
        }
        // Fallback
        const candidates = ['http://localhost:23001', 'http://localhost:23002', 'http://localhost:23003'];
        for (const c of candidates) {
            try {
                const r = await fetch(`${c}/api/health`, { signal: AbortSignal.timeout(2000) });
                if (r.ok) {
                    const data = await r.json();
                    if (data?.status === 'ok') {
                        setBaseURL(c);
                        return c;
                    }
                }
            } catch {
                /* try next */
            }
        }
        return '';
    }, [baseURL]);

    const fetchData = useCallback(async () => {
        try {
            const url = await resolveBaseURL();
            if (!url) return;
            const res = await fetch(`${url}/api/agents`);
            if (res.ok) {
                setData(await res.json());
                setLastRefresh(new Date());
            }
        } catch (err) {
            console.error('Failed to fetch agents:', err);
        } finally {
            setIsLoading(false);
        }
    }, [resolveBaseURL]);

    useEffect(() => {
        fetchData();
        const interval = setInterval(fetchData, 10_000);
        return () => clearInterval(interval);
    }, [fetchData]);

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-full">
                <div className="text-center space-y-3">
                    <div className="w-10 h-10 rounded-full border-2 border-cyan-500/30 border-t-cyan-400 animate-spin mx-auto" />
                    <p className="text-xs text-slate-500 font-mono">{t('missionControl.agents.scanning')}</p>
                </div>
            </div>
        );
    }

    if (!data) {
        return (
            <div className="flex items-center justify-center h-full">
                <p className="text-sm text-slate-500">{t('missionControl.agents.failedToLoad')}</p>
            </div>
        );
    }

    return (
        <div className="p-6 overflow-y-auto h-full custom-scrollbar space-y-6">
            {/* Stats */}
            <div className="flex items-center gap-3 flex-wrap">
                <StatBadge icon={<Cpu className="w-3.5 h-3.5" />} label={t('missionControl.agents.discovered')} value={data.stats.totalDiscovered} />
                <StatBadge
                    icon={<Loader2 className="w-3.5 h-3.5" />}
                    label={t('missionControl.agents.running')}
                    value={data.stats.totalRunning}
                    accent="text-cyan-400"
                />
                <StatBadge
                    icon={<CheckCircle2 className="w-3.5 h-3.5" />}
                    label={t('missionControl.agents.completed')}
                    value={data.stats.totalCompleted}
                    accent="text-emerald-400"
                />
                <StatBadge
                    icon={<XCircle className="w-3.5 h-3.5" />}
                    label={t('missionControl.agents.failed')}
                    value={data.stats.totalFailed}
                    accent="text-red-400"
                />
                <div className="ml-auto flex items-center gap-2">
                    <span className="text-[10px] font-mono text-slate-600">{lastRefresh.toLocaleTimeString()}</span>
                    <button onClick={fetchData} className="p-1.5 rounded-lg text-slate-500 hover:text-cyan-400 hover:bg-white/[0.04] transition-colors">
                        <RefreshCw className="w-3.5 h-3.5" />
                    </button>
                </div>
            </div>

            {/* Discovered Agents */}
            <div>
                <h3 className="flex items-center gap-2 text-xs font-semibold text-slate-400 uppercase tracking-wider mb-3">
                    <Terminal className="w-4 h-4 text-cyan-400/60" />
                    {t('missionControl.agents.discoveredAgents')}
                </h3>
                <div className="grid grid-cols-2 gap-3">
                    {data.discovered.map(agent => (
                        <DiscoveredAgentCard key={agent.bin} agent={agent} />
                    ))}
                </div>
            </div>

            {/* Running Agents */}
            <div>
                <h3 className="flex items-center gap-2 text-xs font-semibold text-slate-400 uppercase tracking-wider mb-3">
                    <Zap className="w-4 h-4 text-cyan-400/60" />
                    {t('missionControl.agents.runningAgents')}
                    {data.running.length > 0 && <span className="w-2 h-2 rounded-full bg-cyan-400 animate-pulse" />}
                </h3>
                {data.running.length > 0 ? (
                    <div className="space-y-2">
                        {data.running.map(task => (
                            <RunningAgentRow key={task.id} task={task} />
                        ))}
                    </div>
                ) : (
                    <div className="rounded-xl border border-white/[0.04] bg-white/[0.02] py-8 text-center">
                        <Bot className="w-8 h-8 text-slate-700 mx-auto mb-2" />
                        <p className="text-xs text-slate-600">{t('missionControl.agents.noRunning')}</p>
                    </div>
                )}
            </div>

            {/* Recent Tasks */}
            <div>
                <h3 className="flex items-center gap-2 text-xs font-semibold text-slate-400 uppercase tracking-wider mb-3">
                    <Clock className="w-4 h-4 text-cyan-400/60" />
                    {t('missionControl.agents.recentActivity')}
                </h3>
                {data.recent.length > 0 ? (
                    <div className="space-y-2">
                        {data.recent.map(task => (
                            <RecentAgentRow key={task.id} task={task} />
                        ))}
                    </div>
                ) : (
                    <div className="rounded-xl border border-white/[0.04] bg-white/[0.02] py-8 text-center">
                        <p className="text-xs text-slate-600">{t('missionControl.agents.noRecentActivity')}</p>
                    </div>
                )}
            </div>
        </div>
    );
}
