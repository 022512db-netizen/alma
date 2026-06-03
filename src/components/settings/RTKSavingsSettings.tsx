import { useMemo } from 'react';
import useSWR from 'swr';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { rtkApiClient, type RtkStatsResponse, type RtkDayStats, type PtcStatsResponse } from '@/services';
import { useI18n } from '@/hooks';
import { Zap, TrendingDown, Clock, Terminal, ArrowDownToLine, ArrowUpFromLine, Sparkles, Code2, Layers } from 'lucide-react';
import { Tooltip } from 'react-tooltip';
import 'react-tooltip/dist/react-tooltip.css';

function formatNumber(num: number): string {
    if (num >= 1_000_000) return `${(num / 1_000_000).toFixed(1)}M`;
    if (num >= 1_000) return `${(num / 1_000).toFixed(1)}K`;
    return num.toLocaleString();
}

function formatPct(pct: number): string {
    return `${pct.toFixed(1)}%`;
}

function formatMs(ms: number): string {
    if (ms >= 60_000) return `${(ms / 60_000).toFixed(1)}m`;
    if (ms >= 1_000) return `${(ms / 1_000).toFixed(1)}s`;
    return `${ms}ms`;
}

// Savings efficiency bar chart for daily data
function DailySavingsChart({ data }: { data: RtkDayStats[] }) {
    if (data.length === 0) return null;
    const maxSaved = Math.max(...data.map(d => d.savedTokens), 1);
    const chartHeight = 160;

    return (
        <div className="relative h-[160px] w-full">
            <div className="absolute inset-0 flex items-end gap-px">
                {data.map(d => {
                    const height = (d.savedTokens / maxSaved) * chartHeight;
                    const pct = d.savingsPct;
                    // Color gradient based on savings percentage
                    const color =
                        pct >= 70
                            ? 'bg-emerald-500/70 hover:bg-emerald-500'
                            : pct >= 40
                              ? 'bg-cyan-500/70 hover:bg-cyan-500'
                              : 'bg-blue-500/70 hover:bg-blue-500';
                    return (
                        <div
                            key={d.date}
                            className={`flex-1 ${color} rounded-t transition-colors relative group cursor-default`}
                            style={{ height: `${Math.max(height, 2)}px` }}
                            data-tooltip-id="rtk-chart-tooltip"
                            data-tooltip-content={`${d.date}: ${formatNumber(d.savedTokens)} tokens saved (${formatPct(d.savingsPct)})`}
                        />
                    );
                })}
            </div>
            <Tooltip id="rtk-chart-tooltip" />
        </div>
    );
}

// Command breakdown bar chart
function CommandBreakdownChart({ data }: { data: { command: string; savedTokens: number; avgSavingsPct: number }[] }) {
    if (data.length === 0) return null;
    const maxSaved = Math.max(...data.map(d => d.savedTokens), 1);
    const colors = ['bg-emerald-500', 'bg-cyan-500', 'bg-blue-500', 'bg-violet-500', 'bg-fuchsia-500', 'bg-amber-500', 'bg-rose-500', 'bg-teal-500'];

    return (
        <div className="space-y-3">
            {data.map((item, idx) => (
                <div key={item.command} className="space-y-1">
                    <div className="flex justify-between text-sm">
                        <span className="font-mono text-muted-foreground">{item.command}</span>
                        <span className="font-medium tabular-nums">
                            {formatNumber(item.savedTokens)} <span className="text-muted-foreground text-xs">({formatPct(item.avgSavingsPct)})</span>
                        </span>
                    </div>
                    <div className="h-2 bg-muted rounded-full overflow-hidden">
                        <div
                            className={`h-full ${colors[idx % colors.length]} rounded-full transition-all`}
                            style={{ width: `${(item.savedTokens / maxSaved) * 100}%` }}
                        />
                    </div>
                </div>
            ))}
        </div>
    );
}

// Efficiency gauge
function EfficiencyGauge({ pct }: { pct: number }) {
    const clamped = Math.min(Math.max(pct, 0), 100);
    const color = clamped >= 70 ? 'text-emerald-500' : clamped >= 40 ? 'text-cyan-500' : 'text-blue-500';
    const bgColor = clamped >= 70 ? 'stroke-emerald-500' : clamped >= 40 ? 'stroke-cyan-500' : 'stroke-blue-500';

    // SVG arc
    const radius = 52;
    const circumference = Math.PI * radius; // semi-circle
    const offset = circumference - (clamped / 100) * circumference;

    return (
        <div className="flex flex-col items-center gap-2">
            <svg width="140" height="80" viewBox="0 0 140 80" className="overflow-visible">
                {/* Background arc */}
                <path d="M 14 70 A 56 56 0 0 1 126 70" fill="none" className="stroke-muted" strokeWidth="10" strokeLinecap="round" />
                {/* Filled arc */}
                <path
                    d="M 14 70 A 56 56 0 0 1 126 70"
                    fill="none"
                    className={bgColor}
                    strokeWidth="10"
                    strokeLinecap="round"
                    strokeDasharray={`${circumference}`}
                    strokeDashoffset={`${offset}`}
                />
            </svg>
            <div className="-mt-12 flex flex-col items-center">
                <span className={`text-3xl font-bold tabular-nums ${color}`}>{formatPct(clamped)}</span>
                <span className="text-xs text-muted-foreground">compression rate</span>
            </div>
        </div>
    );
}

export function RTKSavingsSettings() {
    const { t } = useI18n();

    const { data, isLoading } = useSWR<RtkStatsResponse>('rtk-stats', () => rtkApiClient.getStats(), {
        revalidateOnFocus: false,
        dedupingInterval: 10000,
    });

    const stats = data;
    const hasData = stats?.available && stats.summary.totalCommands > 0;

    const compressionRatio = useMemo(() => {
        if (!stats || stats.summary.totalInputTokens === 0) return 0;
        return (stats.summary.totalSavedTokens / stats.summary.totalInputTokens) * 100;
    }, [stats]);

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-64">
                <div className="text-center">
                    <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-primary mx-auto mb-4" />
                    <p className="text-muted-foreground">{t('common.loading')}</p>
                </div>
            </div>
        );
    }

    if (!hasData) {
        return (
            <div className="space-y-6">
                <PtcSavingsCard />
                <Card>
                    <CardContent className="flex flex-col items-center justify-center py-16">
                        <Zap className="h-12 w-12 text-muted-foreground/40 mb-4" />
                        <h3 className="text-lg font-medium text-muted-foreground">{t('settings.rtk.noData')}</h3>
                        <p className="text-sm text-muted-foreground/70 mt-2 text-center max-w-md">{t('settings.rtk.noDataDesc')}</p>
                    </CardContent>
                </Card>
            </div>
        );
    }

    const { summary, daily, byCommand, recent } = stats!;

    return (
        <div className="space-y-6">
            <PtcSavingsCard />

            {/* Hero — efficiency gauge + headline stats */}
            <Card>
                <CardHeader>
                    <CardTitle className="flex items-center gap-2">
                        <Sparkles size={18} className="text-emerald-500" />
                        {t('settings.rtk.overview')}
                    </CardTitle>
                    <CardDescription>{t('settings.rtk.overviewDesc')}</CardDescription>
                </CardHeader>
                <CardContent>
                    <div className="grid grid-cols-1 md:grid-cols-3 gap-6">
                        {/* Gauge */}
                        <div className="flex items-center justify-center">
                            <EfficiencyGauge pct={compressionRatio} />
                        </div>

                        {/* Key metrics */}
                        <div className="md:col-span-2 grid grid-cols-2 sm:grid-cols-3 gap-4">
                            <MetricCard
                                icon={<Zap size={16} className="text-emerald-500" />}
                                label={t('settings.rtk.tokensSaved')}
                                value={formatNumber(summary.totalSavedTokens)}
                            />
                            <MetricCard
                                icon={<Terminal size={16} className="text-blue-500" />}
                                label={t('settings.rtk.commands')}
                                value={formatNumber(summary.totalCommands)}
                            />
                            <MetricCard
                                icon={<TrendingDown size={16} className="text-cyan-500" />}
                                label={t('settings.rtk.avgSavings')}
                                value={formatPct(summary.avgSavingsPct)}
                            />
                            <MetricCard
                                icon={<ArrowDownToLine size={16} className="text-violet-500" />}
                                label={t('settings.rtk.inputTokens')}
                                value={formatNumber(summary.totalInputTokens)}
                            />
                            <MetricCard
                                icon={<ArrowUpFromLine size={16} className="text-fuchsia-500" />}
                                label={t('settings.rtk.outputTokens')}
                                value={formatNumber(summary.totalOutputTokens)}
                            />
                            <MetricCard
                                icon={<Clock size={16} className="text-amber-500" />}
                                label={t('settings.rtk.avgTime')}
                                value={formatMs(summary.avgTimeMs)}
                            />
                        </div>
                    </div>
                </CardContent>
            </Card>

            {/* Daily savings chart */}
            {daily.length > 0 && (
                <Card>
                    <CardHeader>
                        <CardTitle>{t('settings.rtk.dailySavings')}</CardTitle>
                        <CardDescription>{t('settings.rtk.dailySavingsDesc')}</CardDescription>
                    </CardHeader>
                    <CardContent>
                        <DailySavingsChart data={daily} />
                        <div className="flex justify-between text-xs text-muted-foreground mt-2">
                            <span>{daily[0]?.date}</span>
                            <span>{daily[daily.length - 1]?.date}</span>
                        </div>
                    </CardContent>
                </Card>
            )}

            {/* By command breakdown */}
            {byCommand.length > 0 && (
                <Card>
                    <CardHeader>
                        <CardTitle>{t('settings.rtk.byCommand')}</CardTitle>
                        <CardDescription>{t('settings.rtk.byCommandDesc')}</CardDescription>
                    </CardHeader>
                    <CardContent>
                        <CommandBreakdownChart data={byCommand} />
                    </CardContent>
                </Card>
            )}

            {/* Recent commands table */}
            {recent.length > 0 && (
                <Card>
                    <CardHeader>
                        <CardTitle>{t('settings.rtk.recentCommands')}</CardTitle>
                        <CardDescription>{t('settings.rtk.recentCommandsDesc')}</CardDescription>
                    </CardHeader>
                    <CardContent>
                        <div className="overflow-x-auto">
                            <table className="w-full text-sm">
                                <thead>
                                    <tr className="border-b text-left text-muted-foreground">
                                        <th className="pb-2 pr-4 font-medium">{t('settings.rtk.time')}</th>
                                        <th className="pb-2 pr-4 font-medium">{t('settings.rtk.command')}</th>
                                        <th className="pb-2 pr-4 font-medium text-right">{t('settings.rtk.saved')}</th>
                                        <th className="pb-2 font-medium text-right">{t('settings.rtk.reduction')}</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {recent.map((cmd, i) => {
                                        const tier =
                                            cmd.savingsPct >= 70 ? 'text-emerald-500' : cmd.savingsPct >= 30 ? 'text-cyan-500' : 'text-muted-foreground';
                                        return (
                                            <tr key={`${cmd.timestamp}-${i}`} className="border-b border-border/50 last:border-0">
                                                <td className="py-2 pr-4 text-muted-foreground tabular-nums whitespace-nowrap">
                                                    {new Date(cmd.timestamp).toLocaleString(undefined, {
                                                        month: 'short',
                                                        day: 'numeric',
                                                        hour: '2-digit',
                                                        minute: '2-digit',
                                                    })}
                                                </td>
                                                <td className="py-2 pr-4 font-mono text-xs truncate max-w-[200px]">{cmd.originalCmd}</td>
                                                <td className="py-2 pr-4 text-right tabular-nums">{formatNumber(cmd.savedTokens)}</td>
                                                <td className={`py-2 text-right tabular-nums font-medium ${tier}`}>{formatPct(cmd.savingsPct)}</td>
                                            </tr>
                                        );
                                    })}
                                </tbody>
                            </table>
                        </div>
                    </CardContent>
                </Card>
            )}
        </div>
    );
}

// Programmatic Tool Calling (run_script) savings — tokens kept out of model context.
function PtcSavingsCard() {
    const { t } = useI18n();
    const { data } = useSWR<PtcStatsResponse>('ptc-stats', () => rtkApiClient.getPtcStats(), {
        revalidateOnFocus: false,
        dedupingInterval: 10000,
    });

    if (!data?.available) return null;

    return (
        <Card>
            <CardHeader>
                <CardTitle className="flex items-center gap-2">
                    <Code2 size={18} className="text-emerald-500" />
                    {t('settings.rtk.ptcTitle')}
                </CardTitle>
                <CardDescription>{t('settings.rtk.ptcDesc')}</CardDescription>
            </CardHeader>
            <CardContent>
                <div className="grid grid-cols-2 sm:grid-cols-4 gap-4">
                    <MetricCard
                        icon={<Zap size={16} className="text-emerald-500" />}
                        label={t('settings.rtk.ptcTokensSaved')}
                        value={formatNumber(data.totalSavedTokens)}
                    />
                    <MetricCard
                        icon={<Sparkles size={16} className="text-cyan-500" />}
                        label={t('settings.rtk.ptcRuns')}
                        value={formatNumber(data.totalRuns)}
                    />
                    <MetricCard
                        icon={<Layers size={16} className="text-blue-500" />}
                        label={t('settings.rtk.ptcToolCalls')}
                        value={formatNumber(data.totalToolCalls)}
                    />
                    <MetricCard
                        icon={<TrendingDown size={16} className="text-violet-500" />}
                        label={t('settings.rtk.ptcResultTokens')}
                        value={formatNumber(data.totalResultTokens)}
                    />
                </div>
            </CardContent>
        </Card>
    );
}

function MetricCard({ icon, label, value }: { icon: React.ReactNode; label: string; value: string }) {
    return (
        <div className="rounded-lg border bg-card p-3 space-y-1">
            <div className="flex items-center gap-2 text-muted-foreground text-xs">
                {icon} {label}
            </div>
            <div className="text-xl font-bold tabular-nums">{value}</div>
        </div>
    );
}
