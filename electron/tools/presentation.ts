import path from 'node:path';
import { tool, zodSchema } from 'ai';
import { z } from 'zod';
import { designContractSchema, presentationThemeSchema, slideSchema, storyContractSchema } from '../presentations/schema';
import { createPresentationState, getPresentationStatePath, loadPresentationState, upsertSlide } from '../presentations/store';
import { validatePresentation } from '../presentations/validation';
import { renderPresentationToPng, resolvePresentationRenderer } from '../presentations/renderer';
import { inspectPresentationTemplate } from '../presentations/templateInspector';
import { findPresentationDesigns } from '../presentations/designCatalog';
import { getWorkspaceRoot, relativeToWorkspace, resolveWorkspacePath } from './utils';

const createInputSchema = z.object({
    output_path: z.string().min(1).describe('Destination .pptx path, relative to the workspace or absolute'),
    title: z.string().min(1),
    author: z.string().optional(),
    company: z.string().optional(),
    subject: z.string().optional(),
    layout: z.enum(['wide', 'standard']).optional().default('wide'),
    theme: presentationThemeSchema,
    story: storyContractSchema,
    design: designContractSchema,
});

const createOutputSchema = z.object({
    presentation_id: z.string(),
    revision: z.number(),
    state_path: z.string(),
    output_path: z.string(),
    next_action: z.string(),
});

export const presentationCreateTool = tool({
    description:
        'Create a durable presentation project with explicit STORY and DESIGN contracts. Call this before adding slides. The tool checkpoints state so generation can resume after interruption.',
    inputSchema: zodSchema(createInputSchema),
    outputSchema: zodSchema(createOutputSchema),
    execute: async input => {
        const workspaceRoot = getWorkspaceRoot();
        const outputPath = resolveWorkspacePath(input.output_path.endsWith('.pptx') ? input.output_path : `${input.output_path}.pptx`);
        const spec = await createPresentationState({ ...input, workspaceRoot, outputPath });
        return {
            presentation_id: spec.id,
            revision: spec.revision,
            state_path: relativeToWorkspace(getPresentationStatePath(workspaceRoot, spec.id)),
            output_path: relativeToWorkspace(outputPath),
            next_action: 'Add slides one at a time with PresentationUpsertSlide. Each successful call atomically replaces the PPTX.',
        };
    },
});

const upsertInputSchema = z.object({
    presentation_id: z.string().uuid(),
    expected_revision: z.number().int().nonnegative().describe('Revision returned by the previous presentation tool call'),
    slide: slideSchema,
});

const upsertOutputSchema = z.object({
    presentation_id: z.string(),
    slide_id: z.string(),
    slide_count: z.number(),
    revision: z.number(),
    output_path: z.string(),
    warnings: z.array(z.object({ code: z.string(), message: z.string(), slideId: z.string().optional(), elementId: z.string().optional() })),
});

export const presentationUpsertSlideTool = tool({
    description:
        'Add or replace one editable slide in a durable presentation. The complete deck is validated and atomically rewritten after every successful page, so a failure never destroys the last good version.',
    inputSchema: zodSchema(upsertInputSchema),
    outputSchema: zodSchema(upsertOutputSchema),
    execute: async ({ presentation_id, expected_revision, slide }) => {
        const workspaceRoot = getWorkspaceRoot();
        const spec = await upsertSlide({ workspaceRoot, presentationId: presentation_id, expectedRevision: expected_revision, slide });
        const validation = validatePresentation(spec);
        return {
            presentation_id,
            slide_id: slide.id,
            slide_count: spec.slides.length,
            revision: spec.revision,
            output_path: relativeToWorkspace(spec.outputPath),
            warnings: validation.warnings.map(({ code, message, slideId, elementId }) => ({ code, message, slideId, elementId })),
        };
    },
});

const validateInputSchema = z.object({ presentation_id: z.string().uuid() });
const issueSchema = z.object({
    severity: z.enum(['error', 'warning']),
    code: z.string(),
    message: z.string(),
    slideId: z.string().optional(),
    elementId: z.string().optional(),
});

export const presentationValidateTool = tool({
    description:
        'Validate a presentation project for canvas overflow, likely text overflow, collisions, invalid charts/tables, duplicate layouts, and design-contract font sizes before delivery.',
    inputSchema: zodSchema(validateInputSchema),
    outputSchema: zodSchema(
        z.object({
            valid: z.boolean(),
            slide_count: z.number(),
            output_path: z.string(),
            errors: z.array(issueSchema),
            warnings: z.array(issueSchema),
        })
    ),
    execute: async ({ presentation_id }) => {
        const workspaceRoot = getWorkspaceRoot();
        const spec = await loadPresentationState(workspaceRoot, presentation_id);
        const validation = validatePresentation(spec);
        return {
            ...validation,
            slide_count: spec.slides.length,
            output_path: path.relative(workspaceRoot, spec.outputPath) || '.',
        };
    },
});

const renderInputSchema = z.object({
    presentation_id: z.string().uuid(),
    output_dir: z.string().optional().describe('Optional output directory for rendered slide PNGs'),
    width: z.number().int().min(640).max(3840).optional().default(1600),
    height: z.number().int().min(360).max(2160).optional().default(900),
});

export const presentationRenderTool = tool({
    description:
        'Render every slide from the actual PPTX file to PNG using Alma bundled LibreOffice runtime. Use the images for visual review; this is the authoritative rendering check, not the approximate PPTX preview.',
    inputSchema: zodSchema(renderInputSchema),
    outputSchema: zodSchema(
        z.object({
            presentation_id: z.string(),
            revision: z.number(),
            images: z.array(z.string()),
        })
    ),
    execute: async ({ presentation_id, output_dir, width, height }) => {
        const workspaceRoot = getWorkspaceRoot();
        const spec = await loadPresentationState(workspaceRoot, presentation_id);
        const rendererPath = await resolvePresentationRenderer(process.resourcesPath);
        const outputDir = output_dir
            ? resolveWorkspacePath(output_dir)
            : path.join(workspaceRoot, '.alma', 'presentations', presentation_id, `render-${spec.revision}`);
        const images = await renderPresentationToPng({
            rendererPath,
            presentationPath: spec.outputPath,
            outputDir,
            slideIds: spec.slides.map(slide => slide.id),
            width,
            height,
        });
        return { presentation_id, revision: spec.revision, images: images.map(relativeToWorkspace) };
    },
});

const inspectTemplateInputSchema = z.object({
    file_path: z.string().min(1).describe('Existing .pptx file to inspect as a content source or visual template'),
});

export const presentationInspectTemplateTool = tool({
    description:
        'Inspect an existing PPTX template without altering it. Returns exact slide dimensions, theme colors, major/minor fonts, slide count, and layout names for the STORY and DESIGN contracts.',
    inputSchema: zodSchema(inspectTemplateInputSchema),
    outputSchema: zodSchema(
        z.object({
            file_path: z.string(),
            slide_count: z.number(),
            width_inches: z.number().optional(),
            height_inches: z.number().optional(),
            head_font_face: z.string().optional(),
            body_font_face: z.string().optional(),
            colors: z.record(z.string(), z.string()),
            layouts: z.array(z.string()),
        })
    ),
    execute: async ({ file_path }) => {
        const resolved = resolveWorkspacePath(file_path);
        const inspection = await inspectPresentationTemplate(resolved);
        return {
            file_path: relativeToWorkspace(resolved),
            slide_count: inspection.slideCount,
            width_inches: inspection.widthInches,
            height_inches: inspection.heightInches,
            head_font_face: inspection.headFontFace,
            body_font_face: inspection.bodyFontFace,
            colors: inspection.colors,
            layouts: inspection.layouts,
        };
    },
});

const listDesignsInputSchema = z.object({
    query: z.string().optional().default('').describe('Audience, topic, industry, and desired tone'),
    limit: z.number().int().min(1).max(8).optional().default(4),
});

export const presentationListDesignsTool = tool({
    description:
        'Find presentation design contracts by topic and tone. Returns distinct visual directions with exact theme and typography values; use this before creating a deck when the user did not provide a template or brand.',
    inputSchema: zodSchema(listDesignsInputSchema),
    outputSchema: zodSchema(
        z.object({
            designs: z.array(
                z.object({
                    id: z.string(),
                    name: z.string(),
                    description: z.string(),
                    theme: presentationThemeSchema,
                    design: designContractSchema,
                })
            ),
        })
    ),
    execute: async ({ query, limit }) => ({
        designs: findPresentationDesigns(query, limit).map(({ id, name, description, theme, design }) => ({ id, name, description, theme, design })),
    }),
});
