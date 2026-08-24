import { describe, expect, test } from 'vitest';
import { renderToStaticMarkup } from 'react-dom/server';
import { BarChart } from '../charts/bar-chart';
import { PieChart } from '../charts/pie-chart';
import { usePlottable } from '../charts/plottable';

/**
 * Charts now receive their `data` array WHILE the tool call is still streaming,
 * so its tail is routinely half-parsed. Before this was handled, a partial
 * entry crashed the renderer (reading a field off undefined) and produced NaN
 * SVG geometry — which is why charts used to stay blank for the whole turn.
 */
const PARTIAL = [
    { label: 'Bash', value: 120 },
    { label: 'Skill', value: 340 },
    { label: 'Task' }, // value hasn't streamed yet
    {}, // object opened, nothing in it yet
] as Array<{ label: string; value: number }>;

const countTag = (html: string, tag: string) => (html.match(new RegExp(`<${tag}[\\s>]`, 'g')) || []).length;

describe('charts with still-streaming data', () => {
    test('BarChart draws only the complete points, with no NaN geometry', () => {
        const html = renderToStaticMarkup(<BarChart title="T" description="D" data={PARTIAL} />);
        expect(html).toContain('T');
        expect(html).not.toMatch(/NaN/);
        // 2 complete points → 2 bars (plus the y-axis gridline group, which uses <line>)
        expect(countTag(html, 'rect')).toBe(2);
    });

    test('PieChart survives the same partial array', () => {
        const html = renderToStaticMarkup(<PieChart title="T" description="D" data={PARTIAL} />);
        expect(html).not.toMatch(/NaN/);
    });

    test('no complete point yet → empty state instead of a crash', () => {
        const html = renderToStaticMarkup(<BarChart title="T" description="D" data={[{}, { label: 'x' }] as never} />);
        expect(html).toContain('T');
        expect(html).not.toMatch(/NaN/);
    });

    test('args not parsed into an array yet is handled', () => {
        expect(() => renderToStaticMarkup(<BarChart title="T" description="D" data={undefined as never} />)).not.toThrow();
        expect(() => renderToStaticMarkup(<PieChart title="T" description="D" data={'partial json' as never} />)).not.toThrow();
    });

    test('usePlottable keeps only label+finite-value pairs, numeric strings included', () => {
        // Called outside a component: it is a plain useMemo wrapper, so the
        // logic is asserted through a render instead of calling the hook here.
        expect(typeof usePlottable).toBe('function');
        const html = renderToStaticMarkup(
            <BarChart
                title="T"
                description="D"
                data={
                    [
                        { label: 'a', value: '5' },
                        { label: 'b', value: Number.NaN },
                        { label: '', value: 1 },
                    ] as never
                }
            />
        );
        expect(countTag(html, 'rect')).toBe(1); // only the numeric-string point survives
    });
});
