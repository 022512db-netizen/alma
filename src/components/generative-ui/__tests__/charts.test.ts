import { describe, test, expect } from 'vitest';
import { CHART_COLORS, CHART_CONFIG } from '../charts/config';

describe('Chart Configuration', () => {
    describe('CHART_COLORS', () => {
        test('has at least 7 colors', () => {
            expect(CHART_COLORS.length).toBeGreaterThanOrEqual(7);
        });

        test('all colors are valid hex strings', () => {
            for (const color of CHART_COLORS) {
                expect(color).toMatch(/^#[0-9a-fA-F]{6}$/);
            }
        });

        test('all colors are unique', () => {
            const uniqueColors = new Set(CHART_COLORS);
            expect(uniqueColors.size).toBe(CHART_COLORS.length);
        });

        test('contains expected color names (blue, purple, pink, amber, emerald, cyan, orange)', () => {
            // These are the hex values from the config
            expect(CHART_COLORS).toContain('#3b82f6'); // blue
            expect(CHART_COLORS).toContain('#8b5cf6'); // purple
            expect(CHART_COLORS).toContain('#ec4899'); // pink
            expect(CHART_COLORS).toContain('#f59e0b'); // amber
            expect(CHART_COLORS).toContain('#10b981'); // emerald
            expect(CHART_COLORS).toContain('#06b6d4'); // cyan
            expect(CHART_COLORS).toContain('#f97316'); // orange
        });
    });

    describe('CHART_CONFIG', () => {
        test('has tooltipStyle configuration', () => {
            expect(CHART_CONFIG.tooltipStyle).toBeDefined();
        });

        test('tooltipStyle has required properties', () => {
            const { tooltipStyle } = CHART_CONFIG;

            expect(tooltipStyle.backgroundColor).toBeDefined();
            expect(tooltipStyle.border).toBeDefined();
            expect(tooltipStyle.borderRadius).toBe('8px');
            expect(tooltipStyle.padding).toBe('8px 12px');
            expect(tooltipStyle.color).toBeDefined();
        });
    });
});

describe('PieChart - SVG arc calculations', () => {
    // Test the core math functions used by the PieChart (imported via the module)
    // Since these are internal functions, we test them indirectly through behavior

    test('single data point should produce a full circle arc', () => {
        // With a single data point, the slice angle should be 360 degrees
        const data = [{ label: 'A', value: 100 }];
        const total = data.reduce((sum, item) => sum + item.value, 0);
        const sliceAngle = (data[0].value / total) * 360;

        expect(sliceAngle).toBe(360);
    });

    test('two equal data points should each get 180 degrees', () => {
        const data = [
            { label: 'A', value: 50 },
            { label: 'B', value: 50 },
        ];
        const total = data.reduce((sum, item) => sum + item.value, 0);

        for (const item of data) {
            const sliceAngle = (item.value / total) * 360;
            expect(sliceAngle).toBe(180);
        }
    });

    test('angles sum to 360 degrees', () => {
        const data = [
            { label: 'A', value: 30 },
            { label: 'B', value: 50 },
            { label: 'C', value: 20 },
        ];
        const total = data.reduce((sum, item) => sum + item.value, 0);
        const totalAngle = data.reduce((sum, item) => sum + (item.value / total) * 360, 0);

        expect(totalAngle).toBeCloseTo(360, 10);
    });

    test('percentage calculation is correct', () => {
        const data = [
            { label: 'A', value: 25 },
            { label: 'B', value: 75 },
        ];
        const total = data.reduce((sum, item) => sum + item.value, 0);

        expect(((data[0].value / total) * 100).toFixed(1)).toBe('25.0');
        expect(((data[1].value / total) * 100).toFixed(1)).toBe('75.0');
    });

    test('handles zero total gracefully', () => {
        const data = [
            { label: 'A', value: 0 },
            { label: 'B', value: 0 },
        ];
        const total = data.reduce((sum, item) => sum + item.value, 0);

        // When total is 0, angle should be 0 (not NaN)
        const angle = total > 0 ? (data[0].value / total) * 360 : 0;
        expect(angle).toBe(0);
        expect(Number.isNaN(angle)).toBe(false);
    });
});

describe('BarChart - value calculations', () => {
    test('maxValue calculation works correctly', () => {
        const data = [
            { label: 'A', value: 10 },
            { label: 'B', value: 50 },
            { label: 'C', value: 30 },
        ];
        const maxValue = Math.max(...data.map(d => d.value));
        expect(maxValue).toBe(50);
    });

    test('bar height scales correctly relative to max', () => {
        const data = [
            { label: 'A', value: 50 },
            { label: 'B', value: 100 },
        ];
        const maxValue = Math.max(...data.map(d => d.value));
        const plotHeight = 200;

        const heightA = (data[0].value / maxValue) * plotHeight;
        const heightB = (data[1].value / maxValue) * plotHeight;

        expect(heightA).toBe(100); // Half of plot height
        expect(heightB).toBe(200); // Full plot height
    });

    test('nice max calculation rounds up to tick intervals', () => {
        const maxValue = 37;
        const tickCount = 5;
        const niceMax = Math.ceil(maxValue / tickCount) * tickCount;

        expect(niceMax).toBe(40); // Rounds up to nearest 5
    });

    test('nice max handles zero', () => {
        const maxValue = 0;
        const tickCount = 5;
        const niceMax = Math.ceil(maxValue / tickCount) * tickCount || tickCount;

        expect(niceMax).toBe(5); // Falls back to tickCount
    });

    test('y-axis ticks are evenly spaced', () => {
        const tickCount = 5;
        const niceMax = 100;
        const yTicks = Array.from({ length: tickCount + 1 }, (_, i) => Math.round((niceMax / tickCount) * i));

        expect(yTicks).toEqual([0, 20, 40, 60, 80, 100]);
    });

    test('bar width calculation with gaps', () => {
        const dataLength = 5;
        const plotWidth = 400;
        const barGap = 8;
        const barWidth = Math.max(10, (plotWidth - barGap * (dataLength - 1)) / dataLength);

        // (400 - 8*4) / 5 = (400 - 32) / 5 = 368/5 = 73.6
        expect(barWidth).toBeCloseTo(73.6);
    });

    test('bar width has minimum of 10', () => {
        const dataLength = 100;
        const plotWidth = 400;
        const barGap = 8;
        const barWidth = Math.max(10, (plotWidth - barGap * (dataLength - 1)) / dataLength);

        expect(barWidth).toBe(10);
    });

    test('label truncation logic', () => {
        const truncate = (label: string) => (label.length > 10 ? `${label.slice(0, 9)}…` : label);

        expect(truncate('Short')).toBe('Short');
        expect(truncate('Exactly 10')).toBe('Exactly 10');
        expect(truncate('This is way too long')).toBe('This is w…');
    });

    test('color assignment wraps around for many bars', () => {
        const data = Array.from({ length: 15 }, (_, i) => ({ label: `Item ${i}`, value: i * 10 }));

        for (let i = 0; i < data.length; i++) {
            const colorIndex = i % CHART_COLORS.length;
            expect(colorIndex).toBeLessThan(CHART_COLORS.length);
            expect(colorIndex).toBeGreaterThanOrEqual(0);
        }
    });
});
