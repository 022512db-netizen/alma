import { useState, useEffect, useCallback } from 'react';
import {
    ArrowLeft,
    Users,
    Target,
    Clock,
    CheckCircle2,
    Circle,
    AlertCircle,
    MessageSquare,
    FileText,
    Zap,
    Globe,
    Bot,
    Timer,
    AlertTriangle,
    ChevronDown,
    ChevronRight,
    XCircle,
    Loader2,
    CheckCheck,
    SkipForward,
    RotateCcw,
} from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { Mission, MissionLog, ExecutionRecord, CommsMessage } from './MissionCard';

// ─── Helpers ────────────────────────────────────────────────

const statusBadge: Record<string, string> = {
    pending: 'border-amber-500/40 text-amber-400 bg-amber-500/10',
    active: 'border-cyan-500/40 text-cyan-400 bg-cyan-500/10',
    completed: 'border-emerald-500/40 text-emerald-400 bg-emerald-500/10',
    cancelled: 'border-red-500/40 text-red-400 bg-red-500/10',
};

const goalStatusIcon: Record<string, React.ReactNode> = {
    completed: <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400" />,
    done: <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400" />,
    active: <AlertCircle className="w-3.5 h-3.5 text-cyan-400 animate-pulse" />,
    'in-progress': <AlertCircle className="w-3.5 h-3.5 text-cyan-400 animate-pulse" />,
    pending: <Circle className="w-3.5 h-3.5 text-slate-600" />,
    blocked: <AlertTriangle className="w-3.5 h-3.5 text-amber-400" />,
};

const execStatusIcon: Record<string, React.ReactNode> = {
    running: <Loader2 className="w-3.5 h-3.5 text-cyan-400 animate-spin" />,
    success: <CheckCheck className="w-3.5 h-3.5 text-emerald-400" />,
    failed: <XCircle className="w-3.5 h-3.5 text-red-400" />,
    skipped: <SkipForward className="w-3.5 h-3.5 text-slate-500" />,
};

const execStatusColor: Record<string, string> = {
    running: 'border-cyan-500/20 bg-cyan-500/5',
    success: 'border-emerald-500/20 bg-emerald-500/5',
    failed: 'border-red-500/20 bg-red-500/5',
    skipped: 'border-slate-500/20 bg-slate-500/5',
};

const logTypeColor: Record<string, string> = {
    info: 'border-cyan-500/50',
    progress: 'border-emerald-500/50',
    warning: 'border-amber-500/50',
    error: 'border-red-500/50',
    decision: 'border-purple-500/50',
};

const sourceTypeIcon: Record<string, React.ReactNode> = {
    user: <Users className="w-4 h-4" />,
    agent: <Bot className="w-4 h-4" />,
    cron: <Timer className="w-4 h-4" />,
    heartbeat: <Zap className="w-4 h-4" />,
    'group-chat': <MessageSquare className="w-4 h-4" />,
    dm: <MessageSquare className="w-4 h-4" />,
};

function formatTimestamp(iso: string): string {
    const d = new Date(iso);
    return d.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

function formatDuration(ms: number, t: (key: string, opts?: Record<string, unknown>) => string): string {
    if (ms < 1000) return t('missionControl.duration.ms', { value: ms });
    if (ms < 60_000) return t('missionControl.duration.seconds', { value: (ms / 1000).toFixed(1) });
    return t('missionControl.duration.minutesSeconds', { minutes: Math.floor(ms / 60_000), seconds: Math.round((ms % 60_000) / 1000) });
}

// ─── Section wrapper ────────────────────────────────────────

function Section({ title, icon, children, defaultOpen = true }: { title: string; icon: React.ReactNode; children: React.ReactNode; defaultOpen?: boolean }) {
    const [open, setOpen] = useState(defaultOpen);
    return (
        <div className="rounded-xl border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl overflow-hidden">
            <button onClick={() => setOpen(!open)} className="w-full flex items-center gap-2 px-4 py-3 text-left hover:bg-white/[0.02] transition-colors">
                <span className="text-cyan-400/60">{icon}</span>
                <h3 className="text-xs font-semibold text-slate-400 uppercase tracking-wider flex-1">{title}</h3>
                {open ? <ChevronDown className="w-3.5 h-3.5 text-slate-600" /> : <ChevronRight className="w-3.5 h-3.5 text-slate-600" />}
            </button>
            {open && <div className="px-4 pb-4 pt-1">{children}</div>}
        </div>
    );
}

// ─── Source Card ─────────────────────────────────────────────

function SourceCard({ mission }: { mission: Mission }) {
    const { t } = useTranslation();
    const src = mission.source;
    return (
        <Section title={t('missionControl.missionOrigin')} icon={<Globe className="w-4 h-4" />}>
            {src ? (
                <div className="space-y-3">
                    <div className="flex items-center gap-3">
                        <div className="w-9 h-9 rounded-lg bg-cyan-500/10 border border-cyan-500/20 flex items-center justify-center text-cyan-400">
                            {sourceTypeIcon[src.type] || <Globe className="w-4 h-4" />}
                        </div>
                        <div>
                            <div className="text-xs text-slate-200 font-medium capitalize">
                                {t(`missionControl.sourceTypes.${src.type}`, { defaultValue: src.type.replace('-', ' ') })}
                            </div>
                            {src.platform && <div className="text-[10px] text-slate-500 font-mono">{src.platform}</div>}
                        </div>
                    </div>
                    <div className="grid grid-cols-2 gap-2 text-[11px]">
                        {src.userName && (
                            <div>
                                <span className="text-slate-500">{t('missionControl.initiatedBy')}</span>
                                <span className="text-slate-300">{src.userName}</span>
                            </div>
                        )}
                        {src.userId && (
                            <div>
                                <span className="text-slate-500">{t('missionControl.userId')}</span>
                                <span className="font-mono text-slate-400">{src.userId}</span>
                            </div>
                        )}
                        {src.chatId && (
                            <div>
                                <span className="text-slate-500">{t('missionControl.chat')}</span>
                                <span className="font-mono text-slate-400">{src.chatId}</span>
                            </div>
                        )}
                        {src.threadId && (
                            <div>
                                <span className="text-slate-500">{t('missionControl.thread')}</span>
                                <span className="font-mono text-slate-400">{src.threadId}</span>
                            </div>
                        )}
                    </div>
                    {src.triggerMessage && (
                        <div className="rounded-lg border border-white/[0.04] bg-white/[0.02] p-3">
                            <div className="text-[10px] text-slate-500 uppercase tracking-wider mb-1">{t('missionControl.triggerMessage')}</div>
                            <p className="text-xs text-slate-300 leading-relaxed italic">&ldquo;{src.triggerMessage}&rdquo;</p>
                        </div>
                    )}
                </div>
            ) : (
                <div className="text-xs text-slate-500 italic">
                    <div className="flex items-center gap-2">
                        <span className="text-slate-600">{t('missionControl.created')}</span>
                        <span className="font-mono text-slate-400">{formatTimestamp(mission.createdAt)}</span>
                    </div>
                    <div className="mt-1 text-[10px] text-slate-600">{t('missionControl.noSourceInfo')}</div>
                </div>
            )}
        </Section>
    );
}

// ─── Execution Records ──────────────────────────────────────

function ExecutionRecords({ executions }: { executions?: ExecutionRecord[] }) {
    const { t } = useTranslation();
    return (
        <Section title={t('missionControl.executionRecords')} icon={<Zap className="w-4 h-4" />}>
            {executions && executions.length > 0 ? (
                <div className="space-y-2">
                    {executions.map(exec => (
                        <div key={exec.id} className={`rounded-lg border p-3 ${execStatusColor[exec.status] || 'border-white/[0.04]'}`}>
                            <div className="flex items-center justify-between mb-2">
                                <div className="flex items-center gap-2">
                                    {execStatusIcon[exec.status]}
                                    <span className="text-xs font-medium text-slate-200">{exec.action}</span>
                                </div>
                                <div className="flex items-center gap-2">
                                    {exec.duration != null && <span className="font-mono text-[10px] text-slate-500">{formatDuration(exec.duration, t)}</span>}
                                    <span className="font-mono text-[10px] text-slate-600">{exec.id}</span>
                                </div>
                            </div>
                            <div className="flex items-center gap-3 text-[10px] text-slate-500">
                                <span>
                                    <Bot className="w-3 h-3 inline mr-1" />
                                    {exec.agent}
                                </span>
                                <span>{formatTimestamp(exec.startedAt)}</span>
                                {exec.completedAt && <span>→ {formatTimestamp(exec.completedAt)}</span>}
                            </div>
                            {exec.output && (
                                <pre className="mt-2 text-[10px] text-slate-400 bg-black/20 rounded p-2 overflow-x-auto font-mono whitespace-pre-wrap max-h-32 overflow-y-auto custom-scrollbar">
                                    {exec.output}
                                </pre>
                            )}
                            {exec.error && (
                                <pre className="mt-2 text-[10px] text-red-400/80 bg-red-500/5 border border-red-500/10 rounded p-2 overflow-x-auto font-mono whitespace-pre-wrap max-h-32 overflow-y-auto custom-scrollbar">
                                    {exec.error}
                                </pre>
                            )}
                        </div>
                    ))}
                </div>
            ) : (
                <div className="text-xs text-slate-600 italic">{t('missionControl.noExecutionRecords')}</div>
            )}
        </Section>
    );
}

// ─── Mission Report ─────────────────────────────────────────

function ReportSection({ mission }: { mission: Mission }) {
    const { t } = useTranslation();
    const report = mission.report;
    return (
        <Section title={t('missionControl.executionReport')} icon={<FileText className="w-4 h-4" />} defaultOpen={!!report}>
            {report ? (
                <div className="space-y-4">
                    {report.generatedAt && (
                        <div className="text-[10px] text-slate-500 font-mono">
                            {t('missionControl.reportGenerated')}
                            {formatTimestamp(report.generatedAt)}
                        </div>
                    )}
                    {report.summary && (
                        <div>
                            <div className="text-[10px] text-slate-500 uppercase tracking-wider mb-1">{t('missionControl.summary')}</div>
                            <p className="text-xs text-slate-300 leading-relaxed">{report.summary}</p>
                        </div>
                    )}
                    {report.findings && report.findings.length > 0 && (
                        <div>
                            <div className="text-[10px] text-slate-500 uppercase tracking-wider mb-1">{t('missionControl.keyFindings')}</div>
                            <ul className="space-y-1">
                                {report.findings.map((f, i) => (
                                    <li key={i} className="flex items-start gap-2 text-xs text-slate-300">
                                        <span className="text-cyan-400 mt-0.5">▸</span>
                                        {f}
                                    </li>
                                ))}
                            </ul>
                        </div>
                    )}
                    {report.decisions && report.decisions.length > 0 && (
                        <div>
                            <div className="text-[10px] text-slate-500 uppercase tracking-wider mb-1">{t('missionControl.decisionsMade')}</div>
                            <ul className="space-y-1">
                                {report.decisions.map((d, i) => (
                                    <li key={i} className="flex items-start gap-2 text-xs text-slate-300">
                                        <span className="text-purple-400 mt-0.5">◆</span>
                                        {d}
                                    </li>
                                ))}
                            </ul>
                        </div>
                    )}
                    {report.blockers && report.blockers.length > 0 && (
                        <div>
                            <div className="text-[10px] text-slate-500 uppercase tracking-wider mb-1">{t('missionControl.blockers')}</div>
                            <ul className="space-y-1">
                                {report.blockers.map((b, i) => (
                                    <li key={i} className="flex items-start gap-2 text-xs text-red-400/80">
                                        <span className="text-red-400 mt-0.5">⚠</span>
                                        {b}
                                    </li>
                                ))}
                            </ul>
                        </div>
                    )}
                    {report.nextSteps && report.nextSteps.length > 0 && (
                        <div>
                            <div className="text-[10px] text-slate-500 uppercase tracking-wider mb-1">{t('missionControl.nextSteps')}</div>
                            <ul className="space-y-1">
                                {report.nextSteps.map((s, i) => (
                                    <li key={i} className="flex items-start gap-2 text-xs text-slate-300">
                                        <span className="text-amber-400 mt-0.5">→</span>
                                        {s}
                                    </li>
                                ))}
                            </ul>
                        </div>
                    )}
                    {report.metrics && Object.keys(report.metrics).length > 0 && (
                        <div>
                            <div className="text-[10px] text-slate-500 uppercase tracking-wider mb-1">{t('missionControl.metrics')}</div>
                            <div className="grid grid-cols-2 gap-2">
                                {Object.entries(report.metrics).map(([k, v]) => (
                                    <div key={k} className="rounded-lg border border-white/[0.04] bg-white/[0.02] px-3 py-2">
                                        <div className="text-[10px] text-slate-500">{k}</div>
                                        <div className="font-mono text-sm text-slate-200">{v}</div>
                                    </div>
                                ))}
                            </div>
                        </div>
                    )}
                </div>
            ) : (
                <div className="text-xs text-slate-600 italic">
                    {mission.summary ? <p className="text-xs text-slate-300 leading-relaxed">{mission.summary}</p> : t('missionControl.noReport')}
                </div>
            )}
        </Section>
    );
}

// ─── Comms / Sync Logs ──────────────────────────────────────

function CommsSection({ missionId, comms: initialComms }: { missionId: string; comms?: CommsMessage[] }) {
    const [comms, setComms] = useState<CommsMessage[]>(initialComms ?? []);

    const fetchComms = useCallback(async () => {
        try {
            const info = await window.apiServer.getInfo();
            if (!info.baseURL) return;
            const res = await fetch(`${info.baseURL}/api/missions/${missionId}/comms`);
            if (res.ok) {
                const data = await res.json();
                if (Array.isArray(data) && data.length > 0) setComms(data);
            }
        } catch {
            /* ignore */
        }
    }, [missionId]);

    useEffect(() => {
        fetchComms();
        const interval = setInterval(fetchComms, 15_000);
        return () => clearInterval(interval);
    }, [fetchComms]);

    const { t } = useTranslation();
    return (
        <Section title={t('missionControl.syncLogs')} icon={<MessageSquare className="w-4 h-4" />} defaultOpen={comms.length > 0}>
            {comms.length > 0 ? (
                <div className="space-y-2 max-h-64 overflow-y-auto custom-scrollbar">
                    {comms.map((msg, i) => (
                        <div key={`${msg.at}-${i}`} className="flex gap-3 rounded-lg border border-white/[0.04] bg-white/[0.02] px-3 py-2">
                            <div className="w-6 h-6 rounded-full bg-cyan-500/10 border border-cyan-500/20 flex items-center justify-center flex-shrink-0 mt-0.5">
                                <Bot className="w-3 h-3 text-cyan-400" />
                            </div>
                            <div className="min-w-0 flex-1">
                                <div className="flex items-center gap-2 mb-0.5">
                                    <span className="text-[10px] font-medium text-cyan-400">{msg.from}</span>
                                    <span className="text-[9px] font-mono text-slate-600">{formatTimestamp(msg.at)}</span>
                                </div>
                                <p className="text-xs text-slate-300 leading-relaxed whitespace-pre-wrap">{msg.text}</p>
                            </div>
                        </div>
                    ))}
                </div>
            ) : (
                <div className="text-xs text-slate-600 italic">{t('missionControl.noCommunications')}</div>
            )}
        </Section>
    );
}

// ─── Activity Timeline (logs) ───────────────────────────────

function ActivityTimeline({ logs }: { logs: MissionLog[] }) {
    const { t } = useTranslation();
    const reversed = [...logs].reverse();
    return (
        <Section title={t('missionControl.activityTimeline')} icon={<Clock className="w-4 h-4" />}>
            {reversed.length > 0 ? (
                <div className="space-y-0">
                    {reversed.map((log, i) => (
                        <div key={`${log.at}-${i}`} className="relative flex gap-3 pb-5 last:pb-0">
                            {i < reversed.length - 1 && (
                                <div className="absolute left-[5px] top-3 bottom-0 w-px bg-gradient-to-b from-cyan-500/30 to-transparent" />
                            )}
                            <div
                                className={`relative z-10 mt-1.5 w-[11px] h-[11px] rounded-full border-2 bg-[#0a0e17] flex-shrink-0 ${logTypeColor[log.type ?? 'info'] ?? 'border-cyan-500/50'}`}
                            />
                            <div className="min-w-0 flex-1">
                                <p className="text-xs text-slate-300 leading-relaxed">{log.text}</p>
                                <div className="flex items-center gap-2 mt-0.5">
                                    <span className="text-[10px] font-mono text-slate-600">{formatTimestamp(log.at)}</span>
                                    {log.agent && (
                                        <span className="text-[9px] text-slate-500">
                                            <Bot className="w-3 h-3 inline mr-0.5" />
                                            {log.agent}
                                        </span>
                                    )}
                                    {log.type && log.type !== 'info' && (
                                        <span className="text-[9px] px-1.5 py-0.5 rounded border border-white/[0.06] text-slate-500 capitalize">
                                            {t(`missionControl.logTypes.${log.type}`, { defaultValue: log.type })}
                                        </span>
                                    )}
                                </div>
                            </div>
                        </div>
                    ))}
                </div>
            ) : (
                <div className="text-xs text-slate-600 italic">{t('missionControl.noActivity')}</div>
            )}
        </Section>
    );
}

// ─── Agent Result Card (structured display) ────────────────

/** Extract actionable items from raw agent result text */
function parseAgentResult(text: string): {
    links: Array<{ url: string; label: string }>;
    commits: string[];
    files: string[];
    summary: string;
} {
    const links: Array<{ url: string; label: string }> = [];
    const commits: string[] = [];
    const files: string[] = [];

    // Extract URLs (PR links, issue links, etc.)
    const urlRegex = /https?:\/\/[^\s<>")\]]+/g;
    for (const match of text.matchAll(urlRegex)) {
        const url = match[0].replace(/[.,;:!?]+$/, ''); // Trim trailing punctuation
        if (url.includes('github.com') && url.includes('/pull/')) {
            links.push({ url, label: `PR ${url.match(/\/pull\/(\d+)/)?.[1] || ''}` });
        } else if (url.includes('github.com') && url.includes('/issues/')) {
            links.push({ url, label: `Issue ${url.match(/\/issues\/(\d+)/)?.[1] || ''}` });
        } else if (url.includes('github.com') && url.includes('/commit/')) {
            links.push({ url, label: `Commit ${url.match(/\/commit\/([a-f0-9]{7,})/)?.[1]?.substring(0, 7) || ''}` });
        } else if (!url.includes('localhost') && !url.includes('127.0.0.1')) {
            links.push({ url, label: url.length > 60 ? url.substring(0, 57) + '...' : url });
        }
    }

    // Extract commit hashes (7+ hex chars, often prefixed by "commit" or standalone)
    const commitRegex = /\b(?:commit\s+)?([a-f0-9]{7,40})\b/gi;
    for (const match of text.matchAll(commitRegex)) {
        const hash = match[1];
        // Skip if it's already part of a URL
        if (!links.some(l => l.url.includes(hash)) && commits.length < 5) {
            commits.push(hash.substring(0, 7));
        }
    }

    // Extract file paths (common patterns)
    const fileRegex = /(?:created?|modified?|edited?|updated?|changed?|wrote|deleted?)\s+[`"]?([a-zA-Z0-9_\-/.]+\.[a-zA-Z]{1,10})[`"]?/gi;
    for (const match of text.matchAll(fileRegex)) {
        if (files.length < 8) files.push(match[1]);
    }

    // Build a clean summary: first meaningful sentence(s), max 200 chars
    const cleaned = text
        .replace(/```[\s\S]*?```/g, '') // Remove code blocks
        .replace(/https?:\/\/[^\s]+/g, '') // Remove URLs (shown separately)
        .replace(/\n{2,}/g, '\n') // Collapse blank lines
        .trim();
    const firstLines = cleaned.split('\n').filter(l => l.trim().length > 5);
    const summary = firstLines.slice(0, 3).join(' ').substring(0, 300);

    return { links, commits, files, summary };
}

function AgentResultCard({ result }: { result: { success: boolean; result: string; error?: string } }) {
    const [expanded, setExpanded] = useState(false);
    const text = result.result || result.error || '';
    const parsed = parseAgentResult(text);
    const isLong = text.length > 200;
    const hasStructured = parsed.links.length > 0 || parsed.commits.length > 0 || parsed.files.length > 0;

    return (
        <div
            className={`ml-5.5 rounded border px-2.5 py-2 text-[11px] leading-relaxed ${
                result.success ? 'border-emerald-500/20 bg-emerald-500/5' : 'border-red-500/20 bg-red-500/5'
            }`}
        >
            {/* Status + summary */}
            <div className={result.success ? 'text-emerald-300/90' : 'text-red-300/90'}>
                <span className="font-semibold">{result.success ? '✅ ' : '❌ '}</span>
                {parsed.summary || text.substring(0, 200)}
            </div>

            {/* Actionable items */}
            {hasStructured && (
                <div className="mt-2 space-y-1.5">
                    {parsed.links.length > 0 && (
                        <div className="flex flex-wrap gap-1.5">
                            {parsed.links.map((link, i) => (
                                <a
                                    key={i}
                                    href={link.url}
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    className="inline-flex items-center gap-1 rounded border border-cyan-500/30 bg-cyan-500/10 px-2 py-0.5 text-[10px] text-cyan-400 hover:bg-cyan-500/20 transition-colors"
                                >
                                    🔗 {link.label}
                                </a>
                            ))}
                        </div>
                    )}
                    {parsed.commits.length > 0 && (
                        <div className="flex items-center gap-1.5 text-[10px] text-slate-400">
                            <span className="text-slate-500">Commits:</span>
                            {parsed.commits.map((c, i) => (
                                <code key={i} className="rounded bg-white/5 px-1.5 py-0.5 font-mono text-amber-400/80">
                                    {c}
                                </code>
                            ))}
                        </div>
                    )}
                    {parsed.files.length > 0 && (
                        <div className="text-[10px] text-slate-500">
                            Files:{' '}
                            {parsed.files.map((f, i) => (
                                <code key={i} className="mx-0.5 text-slate-400">
                                    {f}
                                </code>
                            ))}
                        </div>
                    )}
                </div>
            )}

            {/* Expand/collapse for long text */}
            {isLong && (
                <button onClick={() => setExpanded(!expanded)} className="mt-1.5 text-[10px] text-slate-500 hover:text-slate-300 transition-colors">
                    {expanded ? '▲ Collapse' : '▼ Show full output'}
                </button>
            )}
            {expanded && (
                <pre className="mt-1.5 max-h-48 overflow-y-auto rounded bg-black/30 p-2 text-[10px] text-slate-400 whitespace-pre-wrap custom-scrollbar">
                    {text}
                </pre>
            )}
        </div>
    );
}

// ─── Mission Outcome ────────────────────────────────────────

function OutcomeSection({ mission }: { mission: Mission }) {
    const { t } = useTranslation();
    const [goalResults, setGoalResults] = useState<
        Array<{
            goalId: string;
            goalText: string;
            goalStatus: string;
            agentResult?: { success: boolean; result: string; error?: string };
            agentStatus?: string;
        }>
    >([]);
    const [loading, setLoading] = useState(true);

    useEffect(() => {
        let cancelled = false;
        const fetchResults = async () => {
            try {
                let baseURL = '';
                if (window.apiServer?.getInfo) {
                    const info = await window.apiServer.getInfo();
                    baseURL = info.baseURL || '';
                }
                if (!baseURL) baseURL = 'http://localhost:23001';

                const results = await Promise.all(
                    mission.goals.map(async goal => {
                        // Find the agent assigned to this goal
                        const agent = mission.agents.find(a => a.goalId !== undefined && String(a.goalId) === String(goal.id));
                        let agentResult: { success: boolean; result: string; error?: string } | undefined;
                        let agentStatus: string | undefined;

                        if (agent) {
                            try {
                                const res = await fetch(`${baseURL}/api/agents/tasks/${agent.taskId}`);
                                if (res.ok) {
                                    const data = (await res.json()) as AgentTaskDetail;
                                    agentResult = data.task?.result;
                                    agentStatus = data.task?.status;
                                }
                            } catch {
                                /* ignore */
                            }
                        }

                        return {
                            goalId: String(goal.id),
                            goalText: goal.text,
                            goalStatus: goal.status,
                            agentResult,
                            agentStatus,
                        };
                    })
                );

                if (!cancelled) {
                    setGoalResults(results);
                    setLoading(false);
                }
            } catch {
                if (!cancelled) setLoading(false);
            }
        };
        fetchResults();
        // Refresh every 10s for running missions
        const interval =
            mission.status === 'active'
                ? setInterval(fetchResults, 10_000)
                : // Completed/cancelled: fetch once more after 2s then stop
                  setTimeout(fetchResults, 2_000);
        return () => {
            cancelled = true;
            if (mission.status === 'active') clearInterval(interval as ReturnType<typeof setInterval>);
            else clearTimeout(interval as ReturnType<typeof setTimeout>);
        };
    }, [mission.goals, mission.agents, mission.status, mission.id]);

    const isTerminal = mission.status === 'completed' || mission.status === 'cancelled';
    const hasAnyResult = goalResults.some(g => g.agentResult);
    const successCount = goalResults.filter(g => g.agentResult?.success).length;
    const failCount = goalResults.filter(g => g.agentResult && !g.agentResult.success).length;

    // Don't show if no results and mission is still pending
    if (!isTerminal && !hasAnyResult && mission.status === 'pending') return null;

    const outcomeIcon =
        mission.status === 'completed' ? (
            <CheckCircle2 className="w-5 h-5 text-emerald-400" />
        ) : mission.status === 'cancelled' ? (
            <XCircle className="w-5 h-5 text-red-400" />
        ) : (
            <Loader2 className="w-5 h-5 text-cyan-400 animate-spin" />
        );

    const outcomeBorder =
        mission.status === 'completed'
            ? 'border-emerald-500/20 bg-emerald-500/[0.03]'
            : mission.status === 'cancelled'
              ? 'border-red-500/20 bg-red-500/[0.03]'
              : 'border-cyan-500/20 bg-cyan-500/[0.03]';

    return (
        <div className={`rounded-xl border ${outcomeBorder} backdrop-blur-xl overflow-hidden`}>
            <div className="px-4 py-3 flex items-center gap-2 border-b border-white/[0.04]">
                {outcomeIcon}
                <h3 className="text-xs font-semibold text-slate-300 uppercase tracking-wider flex-1">
                    {isTerminal ? t('missionControl.missionOutcome') : t('missionControl.currentResults')}
                </h3>
                {hasAnyResult && (
                    <div className="flex items-center gap-2 text-[10px] font-mono">
                        {successCount > 0 && <span className="text-emerald-400">✓ {successCount}</span>}
                        {failCount > 0 && <span className="text-red-400">✗ {failCount}</span>}
                    </div>
                )}
            </div>
            <div className="px-4 py-3 space-y-3">
                {/* Mission summary */}
                {mission.summary && (
                    <div className="rounded-lg border border-white/[0.06] bg-white/[0.02] p-3">
                        <div className="text-[10px] text-slate-500 uppercase tracking-wider mb-1.5">{t('missionControl.summary')}</div>
                        <p className="text-xs text-slate-200 leading-relaxed whitespace-pre-wrap">{mission.summary}</p>
                    </div>
                )}

                {/* Per-goal results */}
                {loading ? (
                    <div className="flex items-center gap-2 text-xs text-slate-500">
                        <Loader2 className="w-3 h-3 animate-spin" />
                        {t('missionControl.loadingResults')}
                    </div>
                ) : (
                    <div className="space-y-2">
                        {goalResults.map(gr => (
                            <div key={gr.goalId} className="rounded-lg border border-white/[0.04] bg-white/[0.02] p-3">
                                <div className="flex items-start gap-2 mb-1.5">
                                    <div className="mt-0.5 flex-shrink-0">{goalStatusIcon[gr.goalStatus] ?? goalStatusIcon.pending}</div>
                                    <p className="text-xs text-slate-300 flex-1">{gr.goalText}</p>
                                </div>
                                {gr.agentResult ? (
                                    <AgentResultCard result={gr.agentResult} />
                                ) : gr.agentStatus === 'running' ? (
                                    <div className="ml-5.5 flex items-center gap-1.5 text-[10px] text-cyan-400">
                                        <Loader2 className="w-3 h-3 animate-spin" />
                                        {t('missionControl.agentRunning')}
                                    </div>
                                ) : gr.goalStatus === 'blocked' ? (
                                    <div className="ml-5.5 text-[10px] text-amber-400/80 italic">{t('missionControl.blockedFailed')}</div>
                                ) : gr.goalStatus === 'pending' ? (
                                    <div className="ml-5.5 text-[10px] text-slate-600 italic">{t('missionControl.awaitingExecution')}</div>
                                ) : null}
                            </div>
                        ))}
                    </div>
                )}

                {/* Review hint for completed missions */}
                {isTerminal && !mission.summary && !hasAnyResult && <div className="text-xs text-slate-500 italic">{t('missionControl.noOutcomeData')}</div>}

                {/* Completion time */}
                {mission.completedAt && (
                    <div className="text-[10px] text-slate-500 text-right font-mono">
                        {mission.status === 'completed' ? t('missionControl.completedAt') : t('missionControl.cancelledAt')}{' '}
                        {formatTimestamp(mission.completedAt)}
                    </div>
                )}
            </div>
        </div>
    );
}

// ─── Agent Live Card ────────────────────────────────────────

interface AgentTaskDetail {
    task: { id: string; status: string; description: string; createdAt: string; result?: { success: boolean; result: string; error?: string } };
    messages: Array<{ role: string; content: string; timestamp?: string }>;
}

function AgentLiveCard({
    agent,
    goalId,
    goals,
}: {
    agent: { taskId: string; role: string; assignedAt: string; goalId?: number };
    goalId?: number;
    goals: Array<{ id: string | number; text: string; status: string }>;
}) {
    const { t } = useTranslation();
    const [detail, setDetail] = useState<AgentTaskDetail | null>(null);
    const [expanded, setExpanded] = useState(false);
    const logRef = useCallback((el: HTMLDivElement | null) => {
        if (el) el.scrollTop = el.scrollHeight;
    }, []);

    const goal = goalId !== undefined ? goals.find(g => String(g.id) === String(goalId)) : undefined;
    const isRunning = detail?.task?.status === 'running' || detail?.task?.status === 'created';

    useEffect(() => {
        let cancelled = false;
        const fetchDetail = async () => {
            try {
                let baseURL = '';
                if (window.apiServer?.getInfo) {
                    const info = await window.apiServer.getInfo();
                    baseURL = info.baseURL || '';
                }
                if (!baseURL) baseURL = 'http://localhost:23001';
                const res = await fetch(`${baseURL}/api/agents/tasks/${agent.taskId}`);
                if (res.ok && !cancelled) setDetail(await res.json());
            } catch {
                /* ignore */
            }
        };
        fetchDetail();
        // Poll faster for running tasks
        const ms = isRunning ? 3_000 : 10_000;
        const interval = setInterval(fetchDetail, ms);
        return () => {
            cancelled = true;
            clearInterval(interval);
        };
    }, [agent.taskId, isRunning]);

    const statusColor =
        detail?.task?.status === 'completed'
            ? detail?.task?.result?.success
                ? 'text-emerald-400 border-emerald-500/30'
                : 'text-red-400 border-red-500/30'
            : isRunning
              ? 'text-cyan-400 border-cyan-500/30 animate-pulse'
              : 'text-slate-500 border-slate-600/30';

    return (
        <div className="rounded-lg border border-white/[0.06] bg-white/[0.02] overflow-hidden">
            <button
                onClick={() => setExpanded(!expanded)}
                className="w-full flex items-center justify-between px-3 py-2.5 hover:bg-white/[0.02] transition-colors"
            >
                <div className="flex items-center gap-2.5">
                    <div className={`w-2 h-2 rounded-full border-2 ${statusColor}`} />
                    <div className="text-left">
                        <div className="flex items-center gap-2">
                            <span className="text-xs text-slate-300">{agent.role || t('missionControl.agent')}</span>
                            <span className="text-[10px] font-mono text-slate-600">{agent.taskId.substring(0, 8)}</span>
                            {goal && (
                                <span className="text-[10px] text-slate-500">
                                    {t('missionControl.goalLabel')}
                                    {goalId}: {goal.text.substring(0, 40)}
                                    {goal.text.length > 40 ? '…' : ''}
                                </span>
                            )}
                        </div>
                        <div className="text-[10px] text-slate-600">
                            {t(`missionControl.taskStatuses.${detail?.task?.status ?? 'loading'}`, { defaultValue: detail?.task?.status ?? 'loading' })} ·{' '}
                            {formatTimestamp(agent.assignedAt)}
                            {detail?.messages?.length ? ` · ${detail.messages.length} ${t('missionControl.messages')}` : ''}
                        </div>
                    </div>
                </div>
                <ChevronDown className={`w-3.5 h-3.5 text-slate-600 transition-transform ${expanded ? 'rotate-180' : ''}`} />
            </button>
            {expanded && detail && (
                <div ref={logRef} className="border-t border-white/[0.04] max-h-64 overflow-y-auto px-3 py-2 space-y-1.5 bg-black/20">
                    {detail.task.description && (
                        <div className="text-[10px] text-slate-500 italic border-b border-white/[0.04] pb-1.5 mb-1.5">
                            {t('missionControl.prompt')} {detail.task.description.substring(0, 200)}
                            {detail.task.description.length > 200 ? '…' : ''}
                        </div>
                    )}
                    {detail.messages.length > 0 ? (
                        detail.messages.map((msg, i) => (
                            <div
                                key={i}
                                className={`text-[11px] font-mono leading-relaxed whitespace-pre-wrap ${
                                    msg.role === 'assistant' ? 'text-cyan-300/80' : msg.role === 'system' ? 'text-amber-400/60' : 'text-slate-400'
                                }`}
                            >
                                <span className="text-[9px] text-slate-600">[{msg.role}]</span> {msg.content.substring(0, 2000)}
                            </div>
                        ))
                    ) : isRunning ? (
                        <div className="text-[10px] text-cyan-400/50 animate-pulse">{t('missionControl.agentWorking')}</div>
                    ) : (
                        <div className="text-[10px] text-slate-600">{t('missionControl.noMessages')}</div>
                    )}
                    {detail.task.result && (
                        <div
                            className={`mt-2 pt-2 border-t border-white/[0.04] text-[10px] ${
                                detail.task.result.success ? 'text-emerald-400/80' : 'text-red-400/80'
                            }`}
                        >
                            {detail.task.result.success ? '✅ ' : '❌ '}
                            {(detail.task.result.result || detail.task.result.error || '').substring(0, 500)}
                        </div>
                    )}
                </div>
            )}
        </div>
    );
}

// ─── Main Detail ────────────────────────────────────────────

export function MissionDetail({ mission: initialMission, onBack }: { mission: Mission; onBack: () => void }) {
    const { t } = useTranslation();
    const [mission, setMission] = useState<Mission>(initialMission);
    const [retryingGoals, setRetryingGoals] = useState<Set<string>>(new Set());

    const handleRetryGoal = useCallback(
        async (goalId: string) => {
            setRetryingGoals(prev => new Set(prev).add(goalId));
            try {
                let baseURL = '';
                if (window.apiServer?.getInfo) {
                    const info = await window.apiServer.getInfo();
                    baseURL = info.baseURL || '';
                }
                if (!baseURL) baseURL = 'http://localhost:23001';
                const res = await fetch(`${baseURL}/api/missions/${mission.id}/goals/${goalId}/retry`, { method: 'POST' });
                if (res.ok) {
                    // Refresh mission data immediately
                    const missionRes = await fetch(`${baseURL}/api/missions/${mission.id}`);
                    if (missionRes.ok) {
                        setMission(await missionRes.json());
                    }
                }
            } catch {
                /* ignore */
            } finally {
                setRetryingGoals(prev => {
                    const next = new Set(prev);
                    next.delete(goalId);
                    return next;
                });
            }
        },
        [mission.id]
    );

    // Auto-refresh mission data every 5 seconds
    useEffect(() => {
        let cancelled = false;
        const refresh = async () => {
            try {
                let baseURL = '';
                if (window.apiServer?.getInfo) {
                    const info = await window.apiServer.getInfo();
                    baseURL = info.baseURL || '';
                }
                if (!baseURL) {
                    for (const c of ['http://localhost:23001', 'http://localhost:23002']) {
                        try {
                            const r = await fetch(`${c}/api/health`, { signal: AbortSignal.timeout(1000) });
                            if (r.ok) {
                                baseURL = c;
                                break;
                            }
                        } catch {
                            /* next */
                        }
                    }
                }
                if (!baseURL || cancelled) return;
                const res = await fetch(`${baseURL}/api/missions/${mission.id}`);
                if (res.ok && !cancelled) {
                    const data = await res.json();
                    setMission(data);
                }
            } catch {
                /* ignore */
            }
        };
        const interval = setInterval(refresh, 5_000);
        return () => {
            cancelled = true;
            clearInterval(interval);
        };
    }, [mission.id]);

    const completedGoals = mission.goals.filter(g => g.status === 'completed' || g.status === 'done').length;
    const pct = mission.goals.length > 0 ? (completedGoals / mission.goals.length) * 100 : 0;

    return (
        <div className="space-y-5">
            {/* Back + header */}
            <div>
                <button onClick={onBack} className="inline-flex items-center gap-1.5 text-xs text-slate-500 hover:text-cyan-400 transition-colors mb-4">
                    <ArrowLeft className="w-3.5 h-3.5" />
                    {t('missionControl.allMissions')}
                </button>
                <div className="flex items-start justify-between gap-4">
                    <div className="min-w-0 flex-1">
                        <div className="flex items-center gap-2 mb-2">
                            <span className="font-mono text-xs text-slate-500">{mission.id}</span>
                            <span
                                className={`inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold tracking-wider ${statusBadge[mission.status]}`}
                            >
                                {t(`missionControl.status.${mission.status}Upper` as const)}
                            </span>
                        </div>
                        <h2 className="text-base text-slate-100 leading-relaxed">{mission.description}</h2>
                    </div>
                    {mission.status === 'cancelled' && (
                        <button
                            onClick={async () => {
                                try {
                                    let baseURL = '';
                                    if (window.apiServer?.getInfo) {
                                        const info = await window.apiServer.getInfo();
                                        baseURL = info.baseURL || '';
                                    }
                                    if (!baseURL) baseURL = 'http://localhost:23001';
                                    const res = await fetch(`${baseURL}/api/missions/${mission.id}/reactivate`, { method: 'POST' });
                                    if (res.ok) {
                                        const missionRes = await fetch(`${baseURL}/api/missions/${mission.id}`);
                                        if (missionRes.ok) setMission(await missionRes.json());
                                    }
                                } catch {
                                    /* ignore */
                                }
                            }}
                            className="flex-shrink-0 inline-flex items-center gap-1.5 rounded-lg border border-cyan-500/30 bg-cyan-500/10 px-3 py-1.5 text-xs text-cyan-400 hover:bg-cyan-500/20 hover:text-cyan-300 transition-colors"
                        >
                            <RotateCcw className="w-3.5 h-3.5" />
                            Reactivate
                        </button>
                    )}
                </div>
            </div>

            {/* Stats strip */}
            <div className="grid grid-cols-4 gap-3">
                {[
                    { icon: <Target className="w-4 h-4" />, label: t('missionControl.objectives'), value: `${completedGoals}/${mission.goals.length}` },
                    { icon: <Users className="w-4 h-4" />, label: t('missionControl.agent'), value: String(mission.agents.length) },
                    { icon: <Zap className="w-4 h-4" />, label: t('missionControl.agents.executions'), value: String(mission.executions?.length ?? 0) },
                    { icon: <Clock className="w-4 h-4" />, label: t('missionControl.created'), value: formatTimestamp(mission.createdAt) },
                ].map(s => (
                    <div key={s.label} className="rounded-lg border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl p-3 text-center">
                        <div className="flex justify-center text-cyan-400/60 mb-1">{s.icon}</div>
                        <div className="text-sm font-mono text-slate-200">{s.value}</div>
                        <div className="text-[10px] text-slate-500 mt-0.5">{s.label}</div>
                    </div>
                ))}
            </div>

            {/* Progress */}
            <div className="rounded-xl border border-white/[0.06] bg-white/[0.03] backdrop-blur-xl p-4">
                <div className="flex items-center justify-between text-xs mb-2">
                    <span className="text-slate-400">{t('missionControl.missionProgress')}</span>
                    <span className="font-mono text-cyan-400">{Math.round(pct)}%</span>
                </div>
                <div className="h-2 rounded-full bg-slate-700/50 overflow-hidden">
                    <div
                        className="h-full rounded-full bg-gradient-to-r from-cyan-500 to-cyan-400 transition-all duration-700"
                        style={{ width: `${pct}%`, boxShadow: pct > 0 ? '0 0 12px rgba(6, 182, 212, 0.4)' : 'none' }}
                    />
                </div>
            </div>

            {/* 0. Mission Outcome (top-level when terminal or has results) */}
            <OutcomeSection mission={mission} />

            {/* 1. Mission Origin */}
            <SourceCard mission={mission} />

            {/* Objectives */}
            <Section title={t('missionControl.objectives')} icon={<Target className="w-4 h-4" />}>
                <div className="space-y-2.5">
                    {mission.goals.map(goal => (
                        <div key={goal.id} className="flex items-start gap-2.5">
                            <div className="mt-0.5">{goalStatusIcon[goal.status] ?? goalStatusIcon.pending}</div>
                            <div className="min-w-0 flex-1">
                                <p
                                    className={`text-xs leading-relaxed ${goal.status === 'completed' || goal.status === 'done' ? 'text-slate-500 line-through' : goal.status === 'active' || goal.status === 'in-progress' ? 'text-slate-200' : goal.status === 'blocked' ? 'text-amber-400/80' : 'text-slate-400'}`}
                                >
                                    {goal.text}
                                </p>
                                {goal.note && <p className="text-[10px] text-slate-500 mt-0.5 italic">{goal.note}</p>}
                            </div>
                            {goal.status === 'blocked' && (
                                <button
                                    onClick={() => handleRetryGoal(String(goal.id))}
                                    disabled={retryingGoals.has(String(goal.id))}
                                    className="flex-shrink-0 inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[10px] text-amber-400 hover:bg-amber-500/20 hover:text-amber-300 transition-colors disabled:opacity-50"
                                    title={t('missionControl.retryGoal')}
                                >
                                    <RotateCcw className={`w-3 h-3 ${retryingGoals.has(String(goal.id)) ? 'animate-spin' : ''}`} />
                                    {t('missionControl.retry')}
                                </button>
                            )}
                            <span className="font-mono text-[10px] text-slate-600 flex-shrink-0">{goal.id}</span>
                        </div>
                    ))}
                </div>
            </Section>

            {/* Agents with live logs */}
            <Section title={t('missionControl.assignedAgents')} icon={<Users className="w-4 h-4" />} defaultOpen>
                {mission.agents.length > 0 ? (
                    <div className="space-y-3">
                        {mission.agents.map(agent => (
                            <AgentLiveCard key={agent.taskId} agent={agent} goalId={agent.goalId} goals={mission.goals} />
                        ))}
                    </div>
                ) : (
                    <div className="text-xs text-slate-600 italic">{t('missionControl.noAgents')}</div>
                )}
            </Section>

            {/* 2. Execution Records */}
            <ExecutionRecords executions={mission.executions} />

            {/* 3. Execution Report */}
            <ReportSection mission={mission} />

            {/* 4. Sync Logs & Comms */}
            <CommsSection missionId={mission.id} comms={mission.comms} />

            {/* Activity Timeline (original logs) */}
            <ActivityTimeline logs={mission.logs} />
        </div>
    );
}
