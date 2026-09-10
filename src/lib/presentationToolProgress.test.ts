import { describe, expect, it } from 'vitest';
import { getPresentationToolProgress } from './presentationToolProgress';

describe('presentation tool progress', () => {
    it('extracts completed upsert revisions from object and serialized outputs', () => {
        const output = { presentation_id: 'deck-1', output_path: 'reports/board.pptx', revision: 3, slide_id: 'traction', slide_count: 3 };
        expect(getPresentationToolProgress('PresentationUpsertSlide', 'output-available', output)).toEqual({
            presentationId: 'deck-1',
            outputPath: 'reports/board.pptx',
            revision: 3,
            slideId: 'traction',
            slideCount: 3,
        });
        expect(getPresentationToolProgress('PresentationUpsertSlide', 'output-available', JSON.stringify(output))).toEqual({
            presentationId: 'deck-1',
            outputPath: 'reports/board.pptx',
            revision: 3,
            slideId: 'traction',
            slideCount: 3,
        });
    });

    it('ignores partial, failed, and unrelated tool events', () => {
        expect(getPresentationToolProgress('PresentationUpsertSlide', 'input-available', {})).toBeNull();
        expect(getPresentationToolProgress('PresentationCreate', 'output-available', {})).toBeNull();
        expect(getPresentationToolProgress('PresentationUpsertSlide', 'output-available', { output_path: 'deck.pptx' })).toBeNull();
    });
});
