import fs from 'node:fs/promises';
import path from 'node:path';
import { generateText, type LanguageModel } from 'ai';
import { jsonrepair } from 'jsonrepair';
import { z } from 'zod';
import type { PresentationSpec, SlideSpec } from './schema';

const MAX_IMAGE_BYTES = 20 * 1024 * 1024;
const REVIEW_BATCH_SIZE = 6;
const PASSING_SCORE = 85;

export const visualIssueCategorySchema = z.enum([
    'clipping',
    'overlap',
    'legibility',
    'hierarchy',
    'contrast',
    'repetition',
    'composition',
    'consistency',
    'factual-risk',
    'rendering-artifact',
    'review-integrity',
]);

export const visualIssueSchema = z.object({
    severity: z.enum(['blocker', 'major', 'minor']),
    category: visualIssueCategorySchema,
    description: z.string().min(1),
    suggestedRepair: z.string().min(1),
    elementIds: z.array(z.string()).optional().default([]),
});

const batchSlideReviewSchema = z.object({
    slideId: z.string().min(1),
    score: z.number().int().min(0).max(100),
    issues: z.array(visualIssueSchema).default([]),
    strengths: z.array(z.string()).max(3).optional().default([]),
});

const batchDeckIssueSchema = visualIssueSchema.omit({ elementIds: true }).extend({
    slideIds: z.array(z.string()).min(1),
});

const batchReviewSchema = z.object({
    slides: z.array(batchSlideReviewSchema),
    deckIssues: z.array(batchDeckIssueSchema).optional().default([]),
});

export const presentationVisualReviewSchema = z.object({
    passed: z.boolean(),
    passingScore: z.number().int(),
    model: z.string(),
    reviewedRevision: z.number().int().nonnegative(),
    slides: z.array(
        batchSlideReviewSchema.extend({
            passed: z.boolean(),
        })
    ),
    deckIssues: z.array(batchDeckIssueSchema),
});

export type PresentationVisualReview = z.infer<typeof presentationVisualReviewSchema>;

type GenerateText = typeof generateText;

interface ReviewInput {
    model: LanguageModel;
    modelName: string;
    presentation: PresentationSpec;
    imagePaths: string[];
}

interface ReviewDependencies {
    generate?: GenerateText;
    readFile?: typeof fs.readFile;
}

function extractJson(raw: string): unknown {
    const fenced = raw.match(/```(?:json)?\s*([\s\S]*?)```/i)?.[1];
    const candidate = fenced ?? raw.slice(raw.indexOf('{'), raw.lastIndexOf('}') + 1);
    if (!candidate || !candidate.trim()) throw new Error('Visual reviewer returned no JSON object');
    return JSON.parse(jsonrepair(candidate));
}

function slideOutline(slide: SlideSpec): object {
    return {
        slideId: slide.id,
        role: slide.role,
        layoutKey: slide.layoutKey,
        elements: slide.elements.map(element => ({
            id: element.id,
            type: element.type,
            x: element.x,
            y: element.y,
            w: element.w,
            h: element.h,
            ...(element.type === 'text' ? { text: element.text, fontSize: element.fontSize } : {}),
            ...(element.type === 'image' ? { altText: element.altText } : {}),
        })),
    };
}

function reviewPrompt(presentation: PresentationSpec, slides: SlideSpec[]): string {
    const contract = {
        title: presentation.title,
        story: presentation.story,
        design: presentation.design,
        theme: presentation.theme,
        slides: slides.map(slideOutline),
    };
    return `Review the attached rendered PowerPoint slides as a demanding presentation art director and production QA reviewer.

The images appear in the same order as the slide metadata below. Judge the actual pixels, not the intended coordinates. Check clipping, unintended overlap, awkward wrapping, unreadable text, weak hierarchy, low contrast, empty or crowded composition, rendering artifacts, repeated adjacent layouts, and inconsistency with the design contract. Flag visible claims or charts that appear unsupported, mislabeled, or internally inconsistent as factual-risk. Use element IDs from the metadata when you can identify the responsible object.

Score each slide from 0 to 100. A production-ready slide must score at least ${PASSING_SCORE} and have no blocker or major issues. Be strict. Do not reward a slide merely because it rendered. Return every requested slide exactly once.

Presentation contract and slide metadata:
${JSON.stringify(contract)}

Return only one JSON object with this exact shape:
{
  "slides": [{
    "slideId": "exact slide id",
    "score": 0,
    "issues": [{
      "severity": "blocker|major|minor",
      "category": "clipping|overlap|legibility|hierarchy|contrast|repetition|composition|consistency|factual-risk|rendering-artifact|review-integrity",
      "description": "specific visible problem",
      "suggestedRepair": "specific actionable repair",
      "elementIds": ["matching element id"]
    }],
    "strengths": ["at most three specific strengths"]
  }],
  "deckIssues": [{
    "severity": "blocker|major|minor",
    "category": "same category enum",
    "description": "cross-slide problem",
    "suggestedRepair": "specific actionable repair",
    "slideIds": ["affected slide ids"]
  }]
}`;
}

async function imagePart(imagePath: string, readFile: typeof fs.readFile): Promise<{ type: 'file'; mediaType: 'image/png'; data: string }> {
    const stat = await fs.stat(imagePath);
    if (stat.size > MAX_IMAGE_BYTES) {
        throw new Error(`Rendered slide exceeds the ${MAX_IMAGE_BYTES / 1024 / 1024}MB visual-review limit: ${path.basename(imagePath)}`);
    }
    const data = await readFile(imagePath);
    return { type: 'file', mediaType: 'image/png', data: `data:image/png;base64,${data.toString('base64')}` };
}

function mergeSlideReview(target: Map<string, z.infer<typeof batchSlideReviewSchema>>, candidate: z.infer<typeof batchSlideReviewSchema>): void {
    const current = target.get(candidate.slideId);
    if (!current) {
        target.set(candidate.slideId, candidate);
        return;
    }
    const issueKey = (issue: z.infer<typeof visualIssueSchema>) => `${issue.severity}\0${issue.category}\0${issue.description}\0${issue.elementIds.join(',')}`;
    const issues = new Map(current.issues.map(issue => [issueKey(issue), issue]));
    for (const issue of candidate.issues) issues.set(issueKey(issue), issue);
    target.set(candidate.slideId, {
        slideId: candidate.slideId,
        score: Math.min(current.score, candidate.score),
        issues: [...issues.values()],
        strengths: [...new Set([...current.strengths, ...candidate.strengths])].slice(0, 3),
    });
}

function reviewBatches<T>(items: T[]): T[][] {
    if (items.length <= REVIEW_BATCH_SIZE) return items.length ? [items] : [];
    const batches: T[][] = [];
    for (let start = 0; start < items.length; start += REVIEW_BATCH_SIZE - 1) {
        const batch = items.slice(start, start + REVIEW_BATCH_SIZE);
        batches.push(batch);
        if (start + REVIEW_BATCH_SIZE >= items.length) break;
    }
    return batches;
}

export async function reviewRenderedPresentation(input: ReviewInput, dependencies: ReviewDependencies = {}): Promise<PresentationVisualReview> {
    if (input.imagePaths.length !== input.presentation.slides.length) {
        throw new Error(
            `Visual review requires one rendered image per slide; received ${input.imagePaths.length} image(s) for ${input.presentation.slides.length} slide(s)`
        );
    }
    if (input.presentation.slides.length === 0) throw new Error('Visual review requires at least one slide');

    const runGenerateText = dependencies.generate ?? generateText;
    const readFile = dependencies.readFile ?? fs.readFile;
    const records = input.presentation.slides.map((slide, index) => ({ slide, imagePath: input.imagePaths[index] }));
    const merged = new Map<string, z.infer<typeof batchSlideReviewSchema>>();
    const deckIssues = new Map<string, z.infer<typeof batchDeckIssueSchema>>();

    for (const batch of reviewBatches(records)) {
        const content: Array<{ type: 'text'; text: string } | { type: 'file'; mediaType: 'image/png'; data: string }> = [
            {
                type: 'text',
                text: reviewPrompt(
                    input.presentation,
                    batch.map(record => record.slide)
                ),
            },
        ];
        for (const record of batch) content.push(await imagePart(record.imagePath, readFile));

        const result = await runGenerateText({
            model: input.model,
            temperature: 0,
            messages: [{ role: 'user', content }],
        });
        const parsed = batchReviewSchema.parse(extractJson(result.text));
        const expectedIds = new Set(batch.map(record => record.slide.id));
        for (const slideReview of parsed.slides) {
            if (expectedIds.has(slideReview.slideId)) mergeSlideReview(merged, slideReview);
        }
        for (const issue of parsed.deckIssues) {
            const slideIds = issue.slideIds.filter(id => expectedIds.has(id));
            if (slideIds.length === 0) continue;
            const normalized = { ...issue, slideIds };
            const key = `${issue.severity}\0${issue.category}\0${issue.description}\0${slideIds.join(',')}`;
            deckIssues.set(key, normalized);
        }
    }

    const slides = input.presentation.slides.map(slide => {
        const review = merged.get(slide.id) ?? {
            slideId: slide.id,
            score: 0,
            strengths: [],
            issues: [
                {
                    severity: 'blocker' as const,
                    category: 'review-integrity' as const,
                    description: 'The visual reviewer omitted this slide, so Alma cannot verify its rendered output.',
                    suggestedRepair: 'Render and review this slide again before delivery.',
                    elementIds: [],
                },
            ],
        };
        const passed = review.score >= PASSING_SCORE && review.issues.every(issue => issue.severity === 'minor');
        return { ...review, passed };
    });
    const allDeckIssues = [...deckIssues.values()];
    const passed = slides.every(slide => slide.passed) && allDeckIssues.every(issue => issue.severity === 'minor');
    return presentationVisualReviewSchema.parse({
        passed,
        passingScore: PASSING_SCORE,
        model: input.modelName,
        reviewedRevision: input.presentation.revision,
        slides,
        deckIssues: allDeckIssues,
    });
}

export const presentationVisualReviewInternals = { extractJson, reviewBatches, PASSING_SCORE };
