import { describe, expect, it } from 'vitest';
import { findPresentationDesigns, getPresentationDesign, PRESENTATION_DESIGNS } from './designCatalog';

describe('presentation design catalog', () => {
    it('contains distinct, complete design contracts', () => {
        expect(PRESENTATION_DESIGNS.length).toBeGreaterThanOrEqual(8);
        expect(new Set(PRESENTATION_DESIGNS.map(profile => profile.id)).size).toBe(PRESENTATION_DESIGNS.length);
        for (const profile of PRESENTATION_DESIGNS) {
            expect(profile.keywords.length).toBeGreaterThanOrEqual(8);
            expect(profile.theme.accent).toMatch(/^[0-9A-F]{6}$/);
            expect(profile.design.minimumBodyFontSize).toBeGreaterThanOrEqual(17);
        }
    });

    it.each([
        ['AI 产品发布会和科技路演', 'midnight-launch'],
        ['董事会季度经营汇报', 'boardroom-minimal'],
        ['论文答辩与研究证据', 'academic-clean'],
        ['portfolio for a luxury architecture studio', 'luxury-portfolio'],
        ['给孩子做一套课堂课件', 'classroom-vivid'],
        ['market trend data analysis', 'data-journalism'],
    ])('selects %s as %s', (query, expectedId) => {
        expect(findPresentationDesigns(query, 1)[0].id).toBe(expectedId);
    });

    it('looks up an exact design id', () => {
        expect(getPresentationDesign('signal-brutalist')?.name).toBe('强信号');
    });
});
