/**
 * The element-pick card carries a thumbnail of what the user marked — and the
 * card's JSON rides inside the message content that is sent to the model.
 *
 * So the thumbnail may only ever be a URL. A base64 image here would be
 * re-sent with every turn of the conversation, costing real tokens for a
 * picture only the user ever looks at.
 */

import { describe, expect, it } from 'vitest';
import { buildElementPickMessage, PICKED_ELEMENTS_MARKER, type PickedElementItem } from './elementPick';

const item = (over: Partial<PickedElementItem> = {}): PickedElementItem => ({
    element: {
        tag: 'h1',
        selector: 'main > h1',
        rect: { x: 10, y: 20, width: 102, height: 28 },
    },
    message: '3D 化',
    ...over,
});

/** Pull the card payload back out of the built message. */
function cardOf(content: string) {
    const line = content.split('\n').find(l => l.includes(PICKED_ELEMENTS_MARKER))!;
    const json = line.slice(line.indexOf(PICKED_ELEMENTS_MARKER) + PICKED_ELEMENTS_MARKER.length).replace('</system-reminder>', '');
    return JSON.parse(json).els[0];
}

describe('element pick card thumbnails', () => {
    it('carries an uploaded thumbnail URL through to the card', () => {
        const { content } = buildElementPickMessage({ items: [item({ cardShot: 'http://localhost:23001/api/gallery-cache/abc.png' })] });
        expect(cardOf(content).sh).toBe('http://localhost:23001/api/gallery-cache/abc.png');
    });

    it('refuses to put a base64 thumbnail into the message the model receives', () => {
        const base64 = `data:image/png;base64,${'A'.repeat(5000)}`;
        const { content } = buildElementPickMessage({ items: [item({ cardShot: base64 })] });

        expect(cardOf(content).sh).toBeUndefined();
        expect(content).not.toContain('data:image/png;base64');
        // And the whole message stays small — the point of the rule.
        expect(content.length).toBeLessThan(2000);
    });

    it('still describes the pick when there is no thumbnail at all', () => {
        const { content } = buildElementPickMessage({ items: [item()] });
        const card = cardOf(content);

        expect(card.sh).toBeUndefined();
        expect(card.b).toBe('102×28');
        expect(card.n).toBe('3D 化');
        expect(card.t).toBe('h1');
    });
});

describe('presentation element picks', () => {
    it('serializes stable slide and element ids without embedding the deck', () => {
        const { content } = buildElementPickMessage({
            items: [
                item({
                    message: 'Make this headline shorter',
                    element: {
                        kind: 'presentation',
                        tag: 'text',
                        selector: 'presentation://deck-1/hero/headline',
                        rect: { x: 1.2, y: 0.8, width: 5.4, height: 0.9 },
                        presentation: {
                            target: 'element',
                            presentationId: 'deck-1',
                            statePath: '.alma/presentations/deck-1/presentation.json',
                            revision: 6,
                            slideId: 'hero',
                            slideNumber: 1,
                            elementId: 'headline',
                            elementType: 'text',
                            label: 'Quarterly review',
                        },
                    },
                }),
            ],
        });

        expect(content).toContain('presentation id: deck-1');
        expect(content).toContain('slide: 1 (id: hero)');
        expect(content).toContain('element: text (id: headline');
        expect(content).toContain('preserve every unrelated slide and element');
        expect(cardOf(content).p).toEqual({ presentationId: 'deck-1', slideId: 'hero', elementId: 'headline' });
        expect(content.length).toBeLessThan(2500);
    });

    it('serializes an arbitrary slide region and the structured elements it intersects', () => {
        const { content } = buildElementPickMessage({
            items: [
                item({
                    message: 'Turn this area into a two-column comparison',
                    element: {
                        kind: 'presentation-region',
                        tag: 'region',
                        selector: 'presentation://deck-1/comparison/region',
                        rect: { x: 2, y: 1.5, width: 8, height: 4 },
                        presentation: {
                            target: 'region',
                            presentationId: 'deck-1',
                            statePath: '.alma/presentations/deck-1/presentation.json',
                            revision: 7,
                            slideId: 'comparison',
                            slideNumber: 3,
                            region: { x: 2, y: 1.5, width: 8, height: 4 },
                            intersectingElements: [
                                { id: 'left-card', type: 'shape', label: 'Current state' },
                                { id: 'right-card', type: 'shape', label: 'Future state' },
                            ],
                        },
                    },
                }),
            ],
        });

        expect(content).toContain('freeform region');
        expect(content).toContain('selected slide region: 8.00×4.00 at (2.00, 1.50) inches');
        expect(content).toContain('shape#left-card');
        expect(content).toContain('preserve content outside the region');
        expect(cardOf(content).p).toEqual({
            presentationId: 'deck-1',
            slideId: 'comparison',
            region: { x: 2, y: 1.5, width: 8, height: 4 },
        });
        expect(content.length).toBeLessThan(3000);
    });

    it('routes a chart data point to pointColors without permitting a whole-series color change', () => {
        const { content } = buildElementPickMessage({
            items: [
                item({
                    message: 'Make this bar pink',
                    element: {
                        kind: 'presentation',
                        tag: 'chart-point',
                        selector: 'presentation://deck-1/data/chart::series-0::point-5',
                        rect: { x: 7.4, y: 2.1, width: 0.7, height: 3.2 },
                        presentation: {
                            target: 'chart-point',
                            presentationId: 'deck-1',
                            statePath: '.alma/presentations/deck-1/presentation.json',
                            revision: 8,
                            slideId: 'data',
                            slideNumber: 3,
                            pointId: 'chart::series-0::point-5',
                            chartElementId: 'chart',
                            seriesIndex: 0,
                            pointIndex: 5,
                            seriesName: 'Revenue',
                            category: '2026Q3',
                            value: 45.8,
                            seriesColor: '16171A',
                            pointColor: null,
                        },
                    },
                }),
            ],
        });

        expect(content).toContain('exact data point: series[0] "Revenue", point[5] category "2026Q3", value 45.8');
        expect(content).toContain('set series[0].pointColors[5]');
        expect(content).toContain('never change series.color');
        expect(cardOf(content).p).toEqual({ presentationId: 'deck-1', slideId: 'data', elementId: 'chart::series-0::point-5' });
    });
});
