import { describe, expect, it } from 'vitest';
import { findPresentationLayouts, PRESENTATION_LAYOUTS } from './layoutCatalog';

describe('presentation layout catalog', () => {
    it('provides twenty unique, canvas-safe layout contracts', () => {
        expect(PRESENTATION_LAYOUTS).toHaveLength(20);
        expect(new Set(PRESENTATION_LAYOUTS.map(layout => layout.id)).size).toBe(PRESENTATION_LAYOUTS.length);
        for (const layout of PRESENTATION_LAYOUTS) {
            expect(layout.zones.length).toBeGreaterThan(1);
            for (const zone of layout.zones) {
                expect(zone.x).toBeGreaterThanOrEqual(0);
                expect(zone.y).toBeGreaterThanOrEqual(0);
                expect(zone.x + zone.w).toBeLessThanOrEqual(13.334);
                expect(zone.y + zone.h).toBeLessThanOrEqual(7.501);
            }
        }
    });

    it('routes data and process intents to relevant structures', () => {
        expect(findPresentationLayouts({ query: '关键指标 KPI', role: 'data', limit: 3 }).map(layout => layout.id)).toContain('metric-spotlight');
        expect(findPresentationLayouts({ query: 'roadmap 里程碑', role: 'supporting', limit: 3 })[0].id).toBe('timeline-milestones');
    });

    it('scales horizontal geometry for standard 4:3 slides', () => {
        const [wide] = findPresentationLayouts({ query: 'hero-cinematic-left', limit: 1, canvas: 'wide' });
        const [standard] = findPresentationLayouts({ query: 'hero-cinematic-left', limit: 1, canvas: 'standard' });
        expect(standard.zones[0].w).toBeCloseTo(wide.zones[0].w * (10 / 13.333), 3);
        expect(standard.zones[0].h).toBe(wide.zones[0].h);
    });
});
