import { describe, expect, it } from 'vitest';
import { slideElementSchema } from './schema';
import { buildPresentationElementModels } from './model';

describe('structured presentation model', () => {
    it('exposes stable independently selectable targets for each column chart data point', () => {
        const chart = slideElementSchema.parse({
            id: 'revenue',
            type: 'chart',
            chartType: 'column',
            categories: ['Q1', 'Q2', 'Q3'],
            series: [{ name: 'Revenue', values: [10, 20, 30], color: '16171A', pointColors: [null, null, 'EC4899'] }],
            x: 1,
            y: 2,
            w: 8,
            h: 4,
        });

        const elements = buildPresentationElementModels([chart]);

        expect(elements.map(element => element.id)).toEqual([
            'revenue',
            'revenue::series-0::point-0',
            'revenue::series-0::point-1',
            'revenue::series-0::point-2',
        ]);
        expect(elements[3]).toEqual(
            expect.objectContaining({
                type: 'chart-point',
                label: 'Revenue · Q3: 30',
                parentElementId: 'revenue',
                chartPoint: expect.objectContaining({ pointIndex: 2, seriesColor: '16171A', pointColor: 'EC4899' }),
            })
        );
        expect(elements[3].x).toBeGreaterThan(elements[2].x);
        expect(elements[3].h).toBeGreaterThan(elements[2].h);
    });
});
