import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import type { LanguageModel } from 'ai';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { presentationSchema, type PresentationSpec } from './schema';
import { presentationVisualReviewInternals, reviewRenderedPresentation } from './visualReview';

const tempDirs: string[] = [];

afterEach(async () => {
    await Promise.all(tempDirs.splice(0).map(dir => fs.rm(dir, { recursive: true, force: true })));
});

function makeSpec(slideIds: string[]): PresentationSpec {
    const now = new Date().toISOString();
    return presentationSchema.parse({
        version: 1,
        revision: 4,
        id: 'deck-1',
        title: 'Visual review fixture',
        outputPath: '/tmp/review.pptx',
        assetBasePath: '/tmp',
        theme: { name: 'Editorial' },
        story: {
            audience: 'Product team',
            purpose: 'Verify rendered output',
            coreMessage: 'Every slide must pass visual review',
            narrative: slideIds,
        },
        design: {
            visualDirection: 'Editorial',
            imageDirection: 'Documentary',
            density: 'airy',
            minimumBodyFontSize: 17,
            minimumTitleFontSize: 32,
        },
        slides: slideIds.map((id, index) => ({
            id,
            role: index === 0 ? 'hero' : 'supporting',
            layoutKey: `layout-${index}`,
            elements: [{ id: `${id}-title`, type: 'text', text: `Slide ${index + 1}`, x: 1, y: 1, w: 8, h: 1, fontSize: 36 }],
        })),
        createdAt: now,
        updatedAt: now,
    });
}

async function imageFixtures(count: number): Promise<string[]> {
    const dir = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-visual-review-'));
    tempDirs.push(dir);
    const files = Array.from({ length: count }, (_, index) => path.join(dir, `${index}.png`));
    await Promise.all(files.map(file => fs.writeFile(file, Buffer.from('not-a-real-png'))));
    return files;
}

describe('presentation visual review', () => {
    it('overlaps batches so every adjacent slide pair can be compared', () => {
        const batches = presentationVisualReviewInternals.reviewBatches(Array.from({ length: 11 }, (_, index) => index));
        expect(batches).toEqual([
            [0, 1, 2, 3, 4, 5],
            [5, 6, 7, 8, 9, 10],
        ]);
    });

    it('fails closed when the reviewer omits a slide', async () => {
        const presentation = makeSpec(['cover', 'detail']);
        const imagePaths = await imageFixtures(2);
        const fakeGenerate = vi.fn(async () => ({
            text: `\`\`\`json
            {"slides":[{"slideId":"cover","score":94,"issues":[],"strengths":["Clear hierarchy"]}],"deckIssues":[]}
            \`\`\``,
        }));

        const review = await reviewRenderedPresentation(
            { model: {} as LanguageModel, modelName: 'provider:vision', presentation, imagePaths },
            { generate: fakeGenerate as never }
        );

        expect(fakeGenerate).toHaveBeenCalledOnce();
        expect(review.passed).toBe(false);
        expect(review.slides[0]).toMatchObject({ slideId: 'cover', score: 94, passed: true });
        expect(review.slides[1]).toMatchObject({ slideId: 'detail', score: 0, passed: false });
        expect(review.slides[1].issues[0].category).toBe('review-integrity');
    });

    it('requires the threshold and no major issues before passing', async () => {
        const presentation = makeSpec(['cover']);
        const imagePaths = await imageFixtures(1);
        const fakeGenerate = vi.fn(async () => ({
            text: JSON.stringify({
                slides: [
                    {
                        slideId: 'cover',
                        score: 91,
                        issues: [
                            {
                                severity: 'major',
                                category: 'contrast',
                                description: 'Subtitle is too faint against the background.',
                                suggestedRepair: 'Darken the subtitle color.',
                                elementIds: ['cover-title'],
                            },
                        ],
                        strengths: [],
                    },
                ],
                deckIssues: [],
            }),
        }));

        const review = await reviewRenderedPresentation(
            { model: {} as LanguageModel, modelName: 'provider:vision', presentation, imagePaths },
            { generate: fakeGenerate as never }
        );

        expect(review.passed).toBe(false);
        expect(review.slides[0].passed).toBe(false);
        expect(review.reviewedRevision).toBe(4);
    });
});
