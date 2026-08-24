/**
 * BarChart - Controlled Generative UI component (pure SVG).
 * 1:1 reference from OpenGenerativeUI's charts/bar-chart.tsx.
 * Uses pure SVG instead of Recharts to avoid adding a dependency.
 */

import { memo, useState } from 'react';
import { usePlottable } from './plottable';
import i18n from '@/lib/i18n';
import { CHART_COLORS } from './config';

export interface BarChartProps {
    /** Chart title */
    title: string;
    /** Brief description or subtitle */
    description: string;
    /** Data points for the chart */
    data: Array<{ label: string; value: number }>;
}

export const BarChart = memo(function BarChart({ title, description, data: rawData }: BarChartProps) {
    const [hoveredIndex, setHoveredIndex] = useState<number | null>(null);

    // Streaming args: only complete points are drawn (see usePlottable).
    const data = usePlottable(rawData);

    if (data.length === 0) {
        return (
            <div className="my-3 rounded-xl border border-border/60 bg-background p-6 shadow-sm" data-testid="generative-bar-chart">
                <div className="mb-4">
                    <h3 className="text-lg font-bold">{title}</h3>
                    <p className="text-sm text-muted-foreground">{description}</p>
                </div>
                <p className="py-8 text-center text-muted-foreground">{i18n.t('common.noData')}</p>
            </div>
        );
    }

    const maxValue = data.reduce((m, d) => Math.max(m, d.value), 0);
    const chartWidth = 500;
    const chartHeight = 250;
    const padding = { top: 20, right: 20, bottom: 50, left: 60 };
    const plotWidth = chartWidth - padding.left - padding.right;
    const plotHeight = chartHeight - padding.top - padding.bottom;
    const barGap = 8;
    const barWidth = Math.max(10, (plotWidth - barGap * (data.length - 1)) / data.length);

    // Y-axis ticks
    const tickCount = 5;
    const niceMax = Math.ceil(maxValue / tickCount) * tickCount || tickCount;
    const yTicks = Array.from({ length: tickCount + 1 }, (_, i) => Math.round((niceMax / tickCount) * i));

    return (
        <div className="my-3 rounded-xl border border-border/60 bg-background p-6 shadow-sm" data-testid="generative-bar-chart">
            <div className="mb-4">
                <h3 className="text-lg font-bold">{title}</h3>
                <p className="text-sm text-muted-foreground">{description}</p>
            </div>

            <div className="flex justify-center overflow-x-auto">
                <svg width={chartWidth} height={chartHeight} viewBox={`0 0 ${chartWidth} ${chartHeight}`}>
                    {/* Y-axis gridlines and labels */}
                    {yTicks.map((tick, i) => {
                        const y = padding.top + plotHeight - (tick / niceMax) * plotHeight;
                        return (
                            <g key={`y-${i}`}>
                                <line
                                    x1={padding.left}
                                    y1={y}
                                    x2={chartWidth - padding.right}
                                    y2={y}
                                    stroke="currentColor"
                                    strokeOpacity={0.1}
                                    strokeDasharray={i === 0 ? undefined : '4 4'}
                                />
                                <text x={padding.left - 8} y={y} textAnchor="end" dominantBaseline="middle" className="fill-muted-foreground" fontSize={11}>
                                    {tick}
                                </text>
                            </g>
                        );
                    })}

                    {/* Bars */}
                    {data.map((item, index) => {
                        const barHeight = niceMax > 0 ? (item.value / niceMax) * plotHeight : 0;
                        const x = padding.left + index * (barWidth + barGap);
                        const y = padding.top + plotHeight - barHeight;
                        const isHovered = hoveredIndex === index;

                        return (
                            <g key={index} onMouseEnter={() => setHoveredIndex(index)} onMouseLeave={() => setHoveredIndex(null)} style={{ cursor: 'pointer' }}>
                                <rect
                                    x={x}
                                    y={y}
                                    width={barWidth}
                                    height={barHeight}
                                    fill={CHART_COLORS[index % CHART_COLORS.length]}
                                    rx={4}
                                    ry={4}
                                    opacity={isHovered ? 0.85 : 1}
                                />
                                {/* X-axis label */}
                                <text
                                    x={x + barWidth / 2}
                                    y={padding.top + plotHeight + 16}
                                    textAnchor="middle"
                                    className="fill-muted-foreground"
                                    fontSize={11}
                                >
                                    {item.label.length > 10 ? `${item.label.slice(0, 9)}…` : item.label}
                                </text>
                                {/* Hover tooltip */}
                                {isHovered && (
                                    <>
                                        <rect
                                            x={x + barWidth / 2 - 30}
                                            y={y - 28}
                                            width={60}
                                            height={22}
                                            rx={4}
                                            fill="hsl(var(--popover))"
                                            stroke="hsl(var(--border))"
                                            strokeWidth={1}
                                        />
                                        <text x={x + barWidth / 2} y={y - 14} textAnchor="middle" className="fill-foreground" fontSize={11} fontWeight={500}>
                                            {item.value}
                                        </text>
                                    </>
                                )}
                            </g>
                        );
                    })}
                </svg>
            </div>
        </div>
    );
});

BarChart.displayName = 'BarChart';
