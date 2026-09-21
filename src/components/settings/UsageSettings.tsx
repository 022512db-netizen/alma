import { useState, useMemo, useRef, useEffect } from 'react';
import useSWR from 'swr';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { ActivityCalendar, type Activity } from 'react-activity-calendar';
import { Tooltip } from 'react-tooltip';
import 'react-tooltip/dist/react-tooltip.css';
import { Tooltip as UiTooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import {
    usageApiClient,
    type UsageStatsResponse,
    type UsageStatsParams,
    type UsageByDate,
    type UsageMigrationStatus,
    type UsagePricingStatus,
} from '@/services';
import { useI18n, useTheme } from '@/hooks';
import { Coins, MessageSquare, ArrowDownToLine, ArrowUpFromLine, Database, Loader2, RefreshCw } from 'lucide-react';
import { Progress } from '@/components/ui/progress';

type Period = 'day' | 'week' | 'month' | 'year' | 'all';

function formatNumber(num: number): string {
    if (num >= 1_000_000) {
        return `${(num / 1_000_000).toFixed(1)}M`;
    }
    if (num >= 1_000) {
        return `${(num / 1_000).toFixed(1)}K`;
    }
    return num.toLocaleString();
}

function formatCost(cost: number): string {
    if (cost < 0.01) {
        return `$${cost.toFixed(4)}`;
    }
    if (cost < 1) {
        return `$${cost.toFixed(3)}`;
    }
    return `$${cost.toFixed(2)}`;
}

/**
 * A cost figure that is honest about $0: a coding plan's tokens read as
 * "Included", a model nobody has a price for reads as a blank with a hint —
 * neither is a cost of $0.0000.
 */
function CostValue({ cost, status, className }: { cost: number; status?: UsagePricingStatus; className?: string }) {
    const { t } = useI18n();
    if (status === 'included') {
        return (
            <UiTooltip>
                <TooltipTrigger asChild>
                    <span className={`text-xs text-muted-foreground ${className ?? ''}`}>{t('settings.usage.includedInPlan')}</span>
                </TooltipTrigger>
                <TooltipContent side="left">{t('settings.usage.includedInPlanHint')}</TooltipContent>
            </UiTooltip>
        );
    }
    if (status === 'unknown') {
        return (
            <UiTooltip>
                <TooltipTrigger asChild>
                    <span className={`text-muted-foreground/60 ${className ?? ''}`}>—</span>
                </TooltipTrigger>
                <TooltipContent side="left" className="max-w-[260px]">
                    {t('settings.usage.noPricingHint')}
                </TooltipContent>
            </UiTooltip>
        );
    }
    return <span className={`font-medium ${className ?? ''}`}>{formatCost(cost)}</span>;
}

// Simple bar chart component
function SimpleBarChart({ data, maxValue }: { data: { name: string; value: number; status?: UsagePricingStatus }[]; maxValue: number }) {
    const colors = ['bg-blue-500', 'bg-cyan-500', 'bg-indigo-500', 'bg-violet-500', 'bg-fuchsia-500'];

    return (
        <div className="space-y-3">
            {data.map((item, idx) => (
                <div key={item.name} className="space-y-1">
                    <div className="flex justify-between text-sm">
                        <span className="truncate max-w-[200px]">{item.name}</span>
                        <CostValue cost={item.value} status={item.status} />
                    </div>
                    <div className="h-2 bg-muted rounded-full overflow-hidden">
                        <div
                            className={`h-full ${colors[idx % colors.length]} rounded-full transition-all`}
                            style={{ width: `${maxValue > 0 ? (item.value / maxValue) * 100 : 0}%` }}
                        />
                    </div>
                </div>
            ))}
        </div>
    );
}

// Simple area chart component using CSS
function SimpleAreaChart({ data }: { data: UsageByDate[] }) {
    if (data.length === 0) return null;

    const maxCost = Math.max(...data.map(d => d.cost), 0.001);
    const chartHeight = 200;

    return (
        <div className="relative h-[200px] w-full">
            <div className="absolute inset-0 flex items-end justify-between gap-px">
                {data.map(d => {
                    const height = (d.cost / maxCost) * chartHeight;
                    return (
                        <div
                            key={d.date}
                            className="flex-1 bg-blue-500/20 hover:bg-blue-500/40 transition-colors relative group"
                            style={{ height: `${height}px` }}
                            data-tooltip-id="chart-tooltip"
                            data-tooltip-content={`${d.date}: ${formatCost(d.cost)}`}
                        >
                            <div className="absolute bottom-0 left-0 right-0 bg-blue-500" style={{ height: '2px' }} />
                        </div>
                    );
                })}
            </div>
            <Tooltip id="chart-tooltip" />
        </div>
    );
}

// Simple donut/pie chart using CSS
function SimpleDonutChart({ data }: { data: { name: string; value: number }[] }) {
    const total = data.reduce((sum, d) => sum + d.value, 0);
    if (total === 0) return null;

    const colors = ['#3b82f6', '#06b6d4', '#6366f1', '#8b5cf6', '#d946ef'];
    let cumulativePercent = 0;

    const gradientStops = data.map((d, idx) => {
        const percent = (d.value / total) * 100;
        const start = cumulativePercent;
        cumulativePercent += percent;
        return `${colors[idx % colors.length]} ${start}% ${cumulativePercent}%`;
    });

    return (
        <div className="flex flex-col items-center gap-4">
            <div
                className="w-32 h-32 rounded-full flex-shrink-0 aspect-square"
                style={{
                    background: `conic-gradient(${gradientStops.join(', ')})`,
                }}
            />
            <div className="flex flex-wrap gap-x-4 gap-y-1 justify-center">
                {data.map((d, idx) => (
                    <div key={d.name} className="flex items-center gap-1.5 text-xs">
                        <div className="w-2.5 h-2.5 rounded-sm flex-shrink-0" style={{ backgroundColor: colors[idx % colors.length] }} />
                        <span className="truncate max-w-[100px]">{d.name}</span>
                        <span className="text-muted-foreground">({((d.value / total) * 100).toFixed(1)}%)</span>
                    </div>
                ))}
            </div>
        </div>
    );
}

// Activity heatmap container that auto-scrolls to show recent data
function ActivityHeatmapContainer({
    calendarData,
    t,
}: {
    calendarData: Array<{ date: string; count: number; level: 0 | 1 | 2 | 3 | 4 }>;
    t: (key: string) => string;
}) {
    const scrollRef = useRef<HTMLDivElement>(null);
    const { effectiveTheme } = useTheme();

    useEffect(() => {
        // Scroll to the right (most recent data) on mount
        if (scrollRef.current) {
            scrollRef.current.scrollLeft = scrollRef.current.scrollWidth;
        }
    }, [calendarData]);

    return (
        <div ref={scrollRef} className="overflow-x-auto py-2">
            <div className="inline-block min-w-max">
                <ActivityCalendar
                    data={calendarData}
                    colorScheme={effectiveTheme === 'dark' ? 'dark' : 'light'}
                    theme={{
                        dark: ['#161b22', '#0e4429', '#006d32', '#26a641', '#39d353'],
                        light: ['#ebedf0', '#9be9a8', '#40c463', '#30a14e', '#216e39'],
                    }}
                    labels={{
                        totalCount: `{{count}} ${t('settings.usage.tokensInPeriod')}`,
                    }}
                    renderBlock={(block: React.ReactElement, activity: Activity) => (
                        <a
                            data-tooltip-id="activity-tooltip"
                            data-tooltip-content={`${activity.date}: ${formatNumber(activity.count)} ${t('settings.usage.tokens').toLowerCase()}`}
                        >
                            {block}
                        </a>
                    )}
                />
                <Tooltip id="activity-tooltip" />
            </div>
        </div>
    );
}

export function UsageSettings() {
    const { t } = useI18n();
    const [period, setPeriod] = useState<Period>('month');

    const params: UsageStatsParams = useMemo(() => ({ period }), [period]);

    // State to track if migration is currently running (for conditional refresh)
    const [isMigrationRunning, setIsMigrationRunning] = useState(false);

    // Fetch migration status
    const { data: migrationStatus } = useSWR<UsageMigrationStatus>('usage-migration-status', () => usageApiClient.getMigrationStatus(), {
        revalidateOnFocus: false,
        refreshInterval: isMigrationRunning ? 1000 : 0, // Poll every 1s while running
    });

    // Update running state when migration status changes
    useEffect(() => {
        setIsMigrationRunning(migrationStatus?.status === 'running');
    }, [migrationStatus?.status]);

    const {
        data,
        error,
        isLoading,
        mutate: mutateStats,
    } = useSWR<UsageStatsResponse>(['usage-stats', period], () => usageApiClient.getUsageStats(params), {
        revalidateOnFocus: false,
        dedupingInterval: 30000,
        // The server answers fast with $0 costs while the price list is still
        // loading and says so; ask again shortly instead of leaving them final.
        refreshInterval: latest => (latest?.pricingReady === false ? 1500 : 0),
    });

    // Refresh stats when migration completes
    useEffect(() => {
        if (migrationStatus?.status === 'completed') {
            mutateStats();
        }
    }, [migrationStatus?.status, mutateStats]);

    if (isLoading) {
        return (
            <div className="flex items-center justify-center h-64">
                <Loader2 className="size-8 animate-spin text-muted-foreground" />
            </div>
        );
    }

    if (error) {
        return (
            <div className="flex items-center justify-center h-64">
                <p className="text-destructive">
                    {t('common.error')}: {error.message}
                </p>
            </div>
        );
    }

    if (!data) {
        return null;
    }

    const { summary, byProvider, byModel, byDate, activityData } = data;

    // Prepare data for charts
    const providerBarData = byProvider.map(p => ({
        name: p.providerName,
        value: p.cost,
        status: p.pricingStatus,
    }));

    const modelBarData = byModel.slice(0, 10).map(m => ({
        name: m.modelId,
        value: m.cost,
        status: m.pricingStatus,
    }));

    const costNotes: string[] = [];
    if (summary.includedModelCount > 0) costNotes.push(t('settings.usage.includedModelsNote', { count: summary.includedModelCount }));
    if (summary.unknownPricingModelCount > 0) costNotes.push(t('settings.usage.unpricedModelsNote', { count: summary.unknownPricingModelCount }));

    const maxProviderCost = Math.max(...providerBarData.map(d => d.value), 0);
    const maxModelCost = Math.max(...modelBarData.map(d => d.value), 0);

    // Prepare activity calendar data
    const calendarData = activityData.map(d => ({
        date: d.date,
        count: d.count,
        level: d.level as 0 | 1 | 2 | 3 | 4,
    }));

    return (
        <div className="space-y-6">
            {/* Period Selector */}
            <div className="flex items-center justify-between">
                <h3 className="text-lg font-medium">{t('settings.usage.title')}</h3>
                <Select value={period} onValueChange={(v: Period) => setPeriod(v)}>
                    <SelectTrigger className="w-[180px]">
                        <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                        <SelectItem value="day">{t('settings.usage.today')}</SelectItem>
                        <SelectItem value="week">{t('settings.usage.thisWeek')}</SelectItem>
                        <SelectItem value="month">{t('settings.usage.thisMonth')}</SelectItem>
                        <SelectItem value="year">{t('settings.usage.thisYear')}</SelectItem>
                        <SelectItem value="all">{t('settings.usage.allTime')}</SelectItem>
                    </SelectContent>
                </Select>
            </div>

            {/* Migration Progress Banner */}
            {migrationStatus && migrationStatus.status === 'running' && (
                <Card className="border-blue-500/20 bg-blue-500/5">
                    <CardContent className="py-4">
                        <div className="flex items-center gap-3">
                            <RefreshCw className="size-5 text-blue-500 animate-spin" />
                            <div className="flex-1">
                                <p className="text-sm font-medium">{t('settings.usage.migratingData')}</p>
                                <Progress value={migrationStatus.percentage} className="mt-2 h-2" />
                                <p className="text-xs text-muted-foreground mt-1">
                                    {migrationStatus.progress.toLocaleString()} / {migrationStatus.total.toLocaleString()} ({migrationStatus.percentage}%)
                                </p>
                            </div>
                        </div>
                    </CardContent>
                </Card>
            )}

            {/* Migration Failed Banner */}
            {migrationStatus && migrationStatus.status === 'failed' && (
                <Card className="border-destructive/20 bg-destructive/5">
                    <CardContent className="py-4">
                        <div className="flex items-center gap-3">
                            <div className="flex-1">
                                <p className="text-sm font-medium text-destructive">{t('settings.usage.migrationFailed')}</p>
                                {migrationStatus.error && <p className="text-xs text-muted-foreground mt-1">{migrationStatus.error}</p>}
                            </div>
                        </div>
                    </CardContent>
                </Card>
            )}

            {/* Summary Cards */}
            <div className="grid grid-cols-2 md:grid-cols-3 lg:grid-cols-6 gap-4">
                <Card className="gap-1">
                    <CardHeader className="pb-0">
                        <CardDescription className="flex items-center gap-2">
                            <Coins className="size-4" />
                            {t('settings.usage.totalCost')}
                        </CardDescription>
                    </CardHeader>
                    <CardContent>
                        <p className="text-2xl font-bold">{formatCost(summary.totalCost)}</p>
                        {costNotes.length > 0 && (
                            <div className="mt-1 space-y-0.5">
                                {costNotes.map(note => (
                                    <p key={note} className="text-[11px] leading-snug text-muted-foreground">
                                        {note}
                                    </p>
                                ))}
                            </div>
                        )}
                    </CardContent>
                </Card>

                <Card className="gap-1">
                    <CardHeader className="pb-0">
                        <CardDescription className="flex items-center gap-2">
                            <MessageSquare className="size-4" />
                            {t('settings.usage.messages')}
                        </CardDescription>
                    </CardHeader>
                    <CardContent>
                        <p className="text-2xl font-bold">{formatNumber(summary.messageCount)}</p>
                    </CardContent>
                </Card>

                <Card className="gap-1">
                    <CardHeader className="pb-0">
                        <CardDescription className="flex items-center gap-2">
                            <ArrowDownToLine className="size-4" />
                            {t('settings.usage.inputTokens')}
                        </CardDescription>
                    </CardHeader>
                    <CardContent>
                        <p className="text-2xl font-bold">{formatNumber(summary.totalInputTokens)}</p>
                    </CardContent>
                </Card>

                <Card className="gap-1">
                    <CardHeader className="pb-0">
                        <CardDescription className="flex items-center gap-2">
                            <ArrowUpFromLine className="size-4" />
                            {t('settings.usage.outputTokens')}
                        </CardDescription>
                    </CardHeader>
                    <CardContent>
                        <p className="text-2xl font-bold">{formatNumber(summary.totalOutputTokens)}</p>
                    </CardContent>
                </Card>

                <Card className="gap-1">
                    <CardHeader className="pb-0">
                        <CardDescription className="flex items-center gap-2">
                            <Database className="size-4" />
                            {t('settings.usage.cacheRead')}
                        </CardDescription>
                    </CardHeader>
                    <CardContent>
                        <p className="text-2xl font-bold">{formatNumber(summary.totalCachedTokens)}</p>
                    </CardContent>
                </Card>

                <Card className="gap-1">
                    <CardHeader className="pb-0">
                        <CardDescription className="flex items-center gap-2">
                            <Database className="size-4" />
                            {t('settings.usage.cacheWrite')}
                        </CardDescription>
                    </CardHeader>
                    <CardContent>
                        <p className="text-2xl font-bold">{formatNumber(summary.totalCacheWriteTokens)}</p>
                    </CardContent>
                </Card>
            </div>

            {/* Activity Heatmap */}
            {calendarData.length > 0 && (
                <Card>
                    <CardHeader>
                        <CardTitle>{t('settings.usage.activityHeatmap')}</CardTitle>
                        <CardDescription>{t('settings.usage.activityHeatmapDesc')}</CardDescription>
                    </CardHeader>
                    <CardContent>
                        <ActivityHeatmapContainer calendarData={calendarData} t={t} />
                    </CardContent>
                </Card>
            )}

            {/* Cost Over Time Chart */}
            {byDate.length > 0 && (
                <Card>
                    <CardHeader>
                        <CardTitle>{t('settings.usage.costOverTime')}</CardTitle>
                        <CardDescription>{t('settings.usage.costOverTimeDesc')}</CardDescription>
                    </CardHeader>
                    <CardContent>
                        <SimpleAreaChart data={byDate} />
                    </CardContent>
                </Card>
            )}

            {/* Provider and Model Breakdown */}
            <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
                {/* By Provider */}
                {providerBarData.length > 0 && (
                    <Card>
                        <CardHeader>
                            <CardTitle>{t('settings.usage.byProvider')}</CardTitle>
                            <CardDescription>{t('settings.usage.byProviderDesc')}</CardDescription>
                        </CardHeader>
                        <CardContent>
                            <div className="space-y-6">
                                <SimpleDonutChart data={providerBarData} />
                                <SimpleBarChart data={providerBarData.slice(0, 5)} maxValue={maxProviderCost} />
                            </div>
                        </CardContent>
                    </Card>
                )}

                {/* By Model */}
                {modelBarData.length > 0 && (
                    <Card>
                        <CardHeader>
                            <CardTitle>{t('settings.usage.byModel')}</CardTitle>
                            <CardDescription>{t('settings.usage.byModelDesc')}</CardDescription>
                        </CardHeader>
                        <CardContent>
                            <SimpleBarChart data={modelBarData} maxValue={maxModelCost} />
                        </CardContent>
                    </Card>
                )}
            </div>

            {/* Detailed Stats Table */}
            {byModel.length > 0 && (
                <Card>
                    <CardHeader>
                        <CardTitle>{t('settings.usage.detailedStats')}</CardTitle>
                        <CardDescription>{t('settings.usage.detailedStatsDesc')}</CardDescription>
                    </CardHeader>
                    <CardContent>
                        <div className="overflow-x-auto">
                            <table className="w-full text-sm">
                                <thead>
                                    <tr className="border-b">
                                        <th className="text-left py-2 px-3 font-medium">{t('settings.usage.model')}</th>
                                        <th className="text-left py-2 px-3 font-medium">{t('settings.usage.provider')}</th>
                                        <th className="text-right py-2 px-3 font-medium">{t('settings.usage.messages')}</th>
                                        <th className="text-right py-2 px-3 font-medium">{t('settings.usage.inputTokens')}</th>
                                        <th className="text-right py-2 px-3 font-medium">{t('settings.usage.outputTokens')}</th>
                                        <th className="text-right py-2 px-3 font-medium">{t('settings.usage.cacheRead')}</th>
                                        <th className="text-right py-2 px-3 font-medium">{t('settings.usage.cacheWrite')}</th>
                                        <th className="text-right py-2 px-3 font-medium">{t('settings.usage.cost')}</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {byModel.map((m, idx) => (
                                        <tr key={idx} className="border-b last:border-0 hover:bg-muted/50">
                                            <td className="py-2 px-3 font-mono text-xs">{m.modelId}</td>
                                            <td className="py-2 px-3">{m.providerName}</td>
                                            <td className="py-2 px-3 text-right">{formatNumber(m.messageCount)}</td>
                                            <td className="py-2 px-3 text-right">{formatNumber(m.inputTokens)}</td>
                                            <td className="py-2 px-3 text-right">{formatNumber(m.outputTokens)}</td>
                                            <td className="py-2 px-3 text-right">{formatNumber(m.cachedTokens)}</td>
                                            <td className="py-2 px-3 text-right">{formatNumber(m.cacheWriteTokens)}</td>
                                            <td className="py-2 px-3 text-right">
                                                <CostValue cost={m.cost} status={m.pricingStatus} />
                                            </td>
                                        </tr>
                                    ))}
                                </tbody>
                            </table>
                        </div>
                    </CardContent>
                </Card>
            )}

            {/* Empty State */}
            {summary.messageCount === 0 && (
                <Card>
                    <CardContent className="flex flex-col items-center justify-center py-12">
                        <MessageSquare className="size-12 text-muted-foreground mb-4" />
                        <p className="text-lg font-medium">{t('settings.usage.noData')}</p>
                        <p className="text-sm text-muted-foreground">{t('settings.usage.noDataDesc')}</p>
                    </CardContent>
                </Card>
            )}
        </div>
    );
}
