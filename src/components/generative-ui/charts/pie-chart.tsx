/**
 * PieChart - Controlled Generative UI component (pure SVG).
 * 1:1 reference from OpenGenerativeUI's charts/pie-chart.tsx.
 * Uses pure SVG instead of Recharts to avoid adding a dependency.
 */

import { memo } from 'react';
import { usePlottable } from './plottable';
import i18n from '@/lib/i18n';
import { CHART_COLORS } from './config';

export interface PieChartProps {
    /** Chart title */
    title: string;
    /** Brief description or subtitle */
    description: string;
    /** Data points for the chart */
    data: Array<{ label: string; value: number }>;
}

function polarToCartesian(cx: number, cy: number, r: number, angle: number) {
    const rad = ((angle - 90) * Math.PI) / 180;
    return {
        x: cx + r * Math.cos(rad),
        y: cy + r * Math.sin(rad),
    };
}

function describeArc(cx: number, cy: number, r: number, startAngle: number, endAngle: number): string {
    // Handle full circle case
    if (endAngle - startAngle >= 359.99) {
        const mid = (startAngle + endAngle) / 2;
        return describeArc(cx, cy, r, startAngle, mid) + ' ' + describeArc(cx, cy, r, mid, endAngle);
    }

    const start = polarToCartesian(cx, cy, r, endAngle);
    const end = polarToCartesian(cx, cy, r, startAngle);
    const largeArcFlag = endAngle - startAngle > 180 ? 1 : 0;

    return `M ${start.x} ${start.y} A ${r} ${r} 0 ${largeArcFlag} 0 ${end.x} ${end.y} L ${cx} ${cy} Z`;
}

export const PieChart = memo(function PieChart({ title, description, data: rawData }: PieChartProps) {
    // Same partial-args discipline as BarChart: entries still being streamed in
    // are skipped rather than drawn as NaN geometry.
    const data = usePlottable(rawData);

    if (data.length === 0) {
        return (
            <div className="my-3 max-w-lg rounded-xl border border-border/60 bg-background p-6 shadow-sm" data-testid="generative-pie-chart">
                <div className="mb-4">
                    <h3 className="text-lg font-bold">{title}</h3>
                    <p className="text-sm text-muted-foreground">{description}</p>
                </div>
                <p className="py-8 text-center text-muted-foreground">{i18n.t('common.noData')}</p>
            </div>
        );
    }

    const total = data.reduce((sum, item) => sum + item.value, 0) || 1;
    const cx = 120;
    const cy = 120;
    const r = 100;

    let currentAngle = 0;
    const slices = data.map((item, index) => {
        const sliceAngle = total > 0 ? (item.value / total) * 360 : 0;
        const startAngle = currentAngle;
        const endAngle = currentAngle + sliceAngle;
        currentAngle = endAngle;

        return {
            path: describeArc(cx, cy, r, startAngle, endAngle),
            color: CHART_COLORS[index % CHART_COLORS.length],
            label: item.label,
            value: item.value,
            percentage: total > 0 ? ((item.value / total) * 100).toFixed(1) : '0',
        };
    });

    return (
        <div className="my-3 max-w-lg rounded-xl border border-border/60 bg-background p-6 shadow-sm" data-testid="generative-pie-chart">
            <div className="mb-4">
                <h3 className="text-lg font-bold">{title}</h3>
                <p className="text-sm text-muted-foreground">{description}</p>
            </div>

            <div className="flex justify-center">
                <svg width={240} height={240} viewBox={`0 0 ${cx * 2} ${cy * 2}`}>
                    {slices.map((slice, index) => (
                        <path key={index} d={slice.path} fill={slice.color} stroke="hsl(var(--background))" strokeWidth={2}>
                            <title>
                                {slice.label}: {slice.value} ({slice.percentage}%)
                            </title>
                        </path>
                    ))}
                </svg>
            </div>

            {/* Legend */}
            <div className="mt-4 grid grid-cols-2 gap-2">
                {data.map((item, index) => (
                    <div key={index} className="flex items-center gap-2">
                        <div className="size-3 shrink-0 rounded-sm" style={{ backgroundColor: CHART_COLORS[index % CHART_COLORS.length] }} />
                        <span className="truncate text-sm text-foreground">{item.label}</span>
                    </div>
                ))}
            </div>
        </div>
    );
});

PieChart.displayName = 'PieChart';
