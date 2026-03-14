/**
 * Chart configuration and color palette.
 * 1:1 reference from OpenGenerativeUI's charts/config.ts.
 */

export const CHART_COLORS = [
    '#3b82f6', // blue
    '#8b5cf6', // purple
    '#ec4899', // pink
    '#f59e0b', // amber
    '#10b981', // emerald
    '#06b6d4', // cyan
    '#f97316', // orange
];

export const CHART_CONFIG = {
    tooltipStyle: {
        backgroundColor: 'hsl(var(--popover))',
        border: '1px solid hsl(var(--border))',
        borderRadius: '8px',
        padding: '8px 12px',
        color: 'hsl(var(--popover-foreground))',
    },
};
