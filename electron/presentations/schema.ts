import { z } from 'zod';

const hexColor = z
    .string()
    .regex(/^[0-9A-Fa-f]{6}$/, 'Colors must be six-digit hex values without #')
    .transform(value => value.toUpperCase());

const positionSchema = z.object({
    x: z.number().finite().nonnegative(),
    y: z.number().finite().nonnegative(),
    w: z.number().finite().positive(),
    h: z.number().finite().positive(),
});

const baseElementSchema = positionSchema.extend({
    id: z.string().min(1).max(120),
    zIndex: z.number().int().min(0).max(10_000).optional().default(0),
    allowOverlap: z.boolean().optional().default(false),
});

const hyperlinkSchema = z
    .object({
        url: z.string().min(1).max(2_048).optional(),
        slide: z.number().int().positive().optional(),
        tooltip: z.string().max(300).optional(),
    })
    .refine(value => Boolean(value.url) !== Boolean(value.slide), 'A hyperlink must contain exactly one of url or slide');

const bulletSchema = z.object({
    type: z.enum(['bullet', 'number']).optional().default('bullet'),
    characterCode: z
        .string()
        .regex(/^[0-9A-Fa-f]{4,6}$/)
        .optional(),
    indent: z.number().min(0).max(180).optional(),
    numberStartAt: z.number().int().min(1).max(32_767).optional(),
});

export const richTextRunSchema = z.object({
    text: z.string(),
    fontFace: z.string().min(1).max(120).optional(),
    fontSize: z.number().min(8).max(240).optional(),
    color: hexColor.optional(),
    bold: z.boolean().optional(),
    italic: z.boolean().optional(),
    underline: z.boolean().optional(),
    strike: z.boolean().optional(),
    superscript: z.boolean().optional(),
    subscript: z.boolean().optional(),
    breakLine: z.boolean().optional(),
    softBreakBefore: z.boolean().optional(),
    bullet: z.union([z.literal(true), bulletSchema]).optional(),
    indentLevel: z.number().int().min(0).max(8).optional(),
    hyperlink: hyperlinkSchema.optional(),
});

export const textElementSchema = baseElementSchema.extend({
    type: z.literal('text'),
    text: z.string().optional().default(''),
    runs: z.array(richTextRunSchema).min(1).max(200).optional(),
    fontFace: z.string().min(1).max(120).optional(),
    fontSize: z.number().min(8).max(240).optional().default(20),
    color: hexColor.optional(),
    bold: z.boolean().optional(),
    italic: z.boolean().optional(),
    breakLine: z.boolean().optional(),
    align: z.enum(['left', 'center', 'right']).optional().default('left'),
    valign: z.enum(['top', 'middle', 'bottom']).optional().default('top'),
    margin: z.number().min(0).max(48).optional().default(0),
    fit: z.enum(['shrink', 'resize']).optional().default('shrink'),
    transparency: z.number().min(0).max(100).optional(),
    lineSpacing: z.number().min(8).max(240).optional(),
    paragraphSpacingBefore: z.number().min(0).max(240).optional(),
    paragraphSpacingAfter: z.number().min(0).max(240).optional(),
    bullet: z.union([z.literal(true), bulletSchema]).optional(),
    indentLevel: z.number().int().min(0).max(8).optional(),
    hyperlink: hyperlinkSchema.optional(),
});

export const imageElementSchema = baseElementSchema.extend({
    type: z.literal('image'),
    path: z.string().min(1),
    altText: z.string().min(1).max(500),
    fit: z.enum(['cover', 'contain', 'stretch']).optional().default('cover'),
    transparency: z.number().min(0).max(100).optional(),
    rounding: z.boolean().optional(),
});

export const shapeElementSchema = baseElementSchema.extend({
    type: z.literal('shape'),
    shape: z.enum(['rect', 'roundRect', 'ellipse', 'line', 'chevron', 'diamond', 'triangle', 'hexagon', 'arc', 'cloud', 'gear6']),
    fill: hexColor.optional(),
    fillTransparency: z.number().min(0).max(100).optional(),
    line: hexColor.optional(),
    lineWidth: z.number().min(0).max(24).optional().default(0),
    dash: z.enum(['solid', 'dash', 'dashDot', 'lgDash', 'sysDot']).optional().default('solid'),
    beginArrow: z.enum(['none', 'arrow', 'diamond', 'oval', 'stealth', 'triangle']).optional().default('none'),
    endArrow: z.enum(['none', 'arrow', 'diamond', 'oval', 'stealth', 'triangle']).optional().default('none'),
    rotation: z.number().min(-360).max(360).optional(),
    hyperlink: hyperlinkSchema.optional(),
});

export const svgElementSchema = baseElementSchema.extend({
    type: z.literal('svg'),
    svg: z.string().min(1).max(1_000_000),
    altText: z.string().min(1).max(500),
    fit: z.enum(['contain', 'stretch']).optional().default('contain'),
    hyperlink: hyperlinkSchema.optional(),
});

export const qrElementSchema = baseElementSchema.extend({
    type: z.literal('qr'),
    data: z.string().min(1).max(4_096),
    altText: z.string().min(1).max(500),
    dark: hexColor.optional().default('000000'),
    light: hexColor.optional().default('FFFFFF'),
    errorCorrection: z.enum(['low', 'medium', 'quartile', 'high']).optional().default('medium'),
    margin: z.number().int().min(0).max(8).optional().default(1),
});

export const codeElementSchema = baseElementSchema.extend({
    type: z.literal('code'),
    code: z.string().min(1).max(20_000),
    language: z.string().max(50).optional(),
    fontFace: z.string().min(1).max(120).optional().default('Aptos Mono'),
    fontSize: z.number().min(8).max(36).optional().default(14),
    color: hexColor.optional().default('E5E7EB'),
    background: hexColor.optional().default('111827'),
    accent: hexColor.optional(),
    padding: z.number().min(0).max(48).optional().default(12),
    showLanguage: z.boolean().optional().default(true),
});

export const chartElementSchema = baseElementSchema.extend({
    type: z.literal('chart'),
    chartType: z.enum(['bar', 'column', 'line', 'pie', 'doughnut']),
    categories: z.array(z.string()).min(1).max(100),
    series: z
        .array(
            z.object({
                name: z.string().min(1),
                values: z.array(z.number().finite()).min(1).max(100),
                color: hexColor.optional(),
            })
        )
        .min(1)
        .max(20),
    showLegend: z.boolean().optional().default(true),
    showTitle: z.boolean().optional().default(false),
    title: z.string().optional(),
    showValue: z.boolean().optional().default(false),
});

export const tableElementSchema = baseElementSchema.extend({
    type: z.literal('table'),
    rows: z.array(z.array(z.string())).min(1).max(200),
    headerRows: z.number().int().min(0).max(10).optional().default(1),
    fontSize: z.number().min(8).max(48).optional().default(14),
    color: hexColor.optional(),
    headerFill: hexColor.optional(),
    headerColor: hexColor.optional(),
    borderColor: hexColor.optional(),
    columnWidths: z.array(z.number().positive()).optional(),
});

export const slideElementSchema = z.discriminatedUnion('type', [
    textElementSchema,
    imageElementSchema,
    shapeElementSchema,
    chartElementSchema,
    tableElementSchema,
    svgElementSchema,
    qrElementSchema,
    codeElementSchema,
]);

export const slideSchema = z.object({
    id: z.string().min(1).max(120),
    role: z.enum(['hero', 'supporting', 'data', 'transition', 'summary']).default('supporting'),
    layoutKey: z.string().min(1).max(120),
    background: hexColor.optional(),
    speakerNotes: z.string().optional(),
    elements: z.array(slideElementSchema).min(1).max(200),
});

export const presentationThemeSchema = z.object({
    name: z.string().min(1).max(120),
    headFontFace: z.string().min(1).max(120).default('Aptos Display'),
    bodyFontFace: z.string().min(1).max(120).default('Aptos'),
    background: hexColor.default('F7F5F0'),
    foreground: hexColor.default('151515'),
    accent: hexColor.default('276EF1'),
    muted: hexColor.default('6B7280'),
});

export const storyContractSchema = z.object({
    audience: z.string().min(1),
    purpose: z.string().min(1),
    coreMessage: z.string().min(1),
    narrative: z.array(z.string().min(1)).min(1),
});

export const designContractSchema = z.object({
    visualDirection: z.string().min(1),
    imageDirection: z.string().min(1),
    density: z.enum(['airy', 'balanced', 'dense']).default('balanced'),
    minimumBodyFontSize: z.number().min(12).max(32).default(17),
    minimumTitleFontSize: z.number().min(24).max(64).default(32),
});

export const presentationSchema = z.object({
    version: z.literal(1),
    revision: z.number().int().nonnegative().default(0),
    id: z.string().min(1).max(120),
    title: z.string().min(1).max(300),
    author: z.string().max(200).optional().default('Alma'),
    company: z.string().max(200).optional(),
    subject: z.string().max(500).optional(),
    layout: z.enum(['wide', 'standard']).default('wide'),
    outputPath: z.string().min(1),
    assetBasePath: z.string().min(1),
    theme: presentationThemeSchema,
    story: storyContractSchema,
    design: designContractSchema,
    slides: z.array(slideSchema).max(200),
    createdAt: z.string().datetime(),
    updatedAt: z.string().datetime(),
});

export type SlideElement = z.infer<typeof slideElementSchema>;
export type SlideSpec = z.infer<typeof slideSchema>;
export type PresentationSpec = z.infer<typeof presentationSchema>;
export type PresentationTheme = z.infer<typeof presentationThemeSchema>;
export type StoryContract = z.infer<typeof storyContractSchema>;
export type DesignContract = z.infer<typeof designContractSchema>;
