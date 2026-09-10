import type { PresentationSpec, SlideElement, SlideSpec } from './schema';
import { getPresentationLayout } from './layoutCatalog';

export interface PresentationIssue {
    severity: 'error' | 'warning';
    code: string;
    message: string;
    slideId?: string;
    elementId?: string;
}

export interface PresentationValidationResult {
    valid: boolean;
    errors: PresentationIssue[];
    warnings: PresentationIssue[];
}

const SLIDE_SIZE = {
    wide: { width: 13.333, height: 7.5 },
    standard: { width: 10, height: 7.5 },
} as const;

function overlaps(a: SlideElement, b: SlideElement): boolean {
    return a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y;
}

function overlapAreaRatio(a: SlideElement, b: SlideElement): number {
    const width = Math.max(0, Math.min(a.x + a.w, b.x + b.w) - Math.max(a.x, b.x));
    const height = Math.max(0, Math.min(a.y + a.h, b.y + b.h) - Math.max(a.y, b.y));
    const overlap = width * height;
    return overlap / Math.min(a.w * a.h, b.w * b.h);
}

function approximateTextOverflow(element: Extract<SlideElement, { type: 'text' }>): boolean {
    const text = element.runs?.map(run => run.text).join('') ?? element.text;
    if (!text.trim()) return false;
    const usableWidthPoints = Math.max(1, element.w * 72 - element.margin * 2);
    const usableHeightPoints = Math.max(1, element.h * 72 - element.margin * 2);
    const averageCharacterWidth = element.fontSize * 0.52;
    const charactersPerLine = Math.max(1, Math.floor(usableWidthPoints / averageCharacterWidth));
    const explicitLines = text.split(/\r?\n/);
    const estimatedLines = explicitLines.reduce((total, line) => total + Math.max(1, Math.ceil(line.length / charactersPerLine)), 0);
    const lineHeight = element.fontSize * 1.2;
    return estimatedLines * lineHeight > usableHeightPoints * 1.08;
}

function validateSlide(slide: SlideSpec, spec: PresentationSpec, issues: PresentationIssue[]): void {
    const size = SLIDE_SIZE[spec.layout];
    const elementIds = new Set<string>();
    const layoutContract = getPresentationLayout(slide.layoutKey);

    if (layoutContract && !layoutContract.roles.includes(slide.role)) {
        issues.push({
            severity: 'warning',
            code: 'layout_role_mismatch',
            message: `Layout ${slide.layoutKey} is intended for ${layoutContract.roles.join(', ')} slides, not ${slide.role}`,
            slideId: slide.id,
        });
    }

    if (slide.backgroundGradient) {
        for (let index = 1; index < slide.backgroundGradient.stops.length; index += 1) {
            if (slide.backgroundGradient.stops[index].position <= slide.backgroundGradient.stops[index - 1].position) {
                issues.push({
                    severity: 'error',
                    code: 'gradient_stop_order',
                    message: `Gradient stops on slide ${slide.id} must be strictly increasing`,
                    slideId: slide.id,
                });
                break;
            }
        }
    }

    const animationCount = slide.elements.reduce((total, element) => total + element.animations.length, 0);
    if (animationCount > 4) {
        issues.push({
            severity: 'error',
            code: 'too_many_animations',
            message: `Slide ${slide.id} has ${animationCount} animations; the production limit is 4`,
            slideId: slide.id,
        });
    }

    for (const element of slide.elements) {
        if (elementIds.has(element.id)) {
            issues.push({
                severity: 'error',
                code: 'duplicate_element_id',
                message: `Duplicate element id: ${element.id}`,
                slideId: slide.id,
                elementId: element.id,
            });
        }
        elementIds.add(element.id);

        if (element.type === 'code' && element.animations.length) {
            issues.push({
                severity: 'error',
                code: 'unsupported_animation_target',
                message: `Code element ${element.id} expands into multiple PowerPoint objects and cannot be animated as one object`,
                slideId: slide.id,
                elementId: element.id,
            });
        }

        if (element.x + element.w > size.width + 0.001 || element.y + element.h > size.height + 0.001) {
            issues.push({
                severity: 'error',
                code: 'off_canvas',
                message: `Element ${element.id} extends outside the ${spec.layout} slide canvas`,
                slideId: slide.id,
                elementId: element.id,
            });
        }

        if (element.type === 'text') {
            if (!element.text.trim() && !element.runs?.some(run => run.text.trim())) {
                issues.push({
                    severity: 'warning',
                    code: 'empty_text',
                    message: `Element ${element.id} contains no text`,
                    slideId: slide.id,
                    elementId: element.id,
                });
            }
            const isTitle = element.id.toLowerCase().includes('title');
            const minimum = isTitle ? spec.design.minimumTitleFontSize : spec.design.minimumBodyFontSize;
            if (element.fontSize < minimum) {
                issues.push({
                    severity: 'warning',
                    code: 'font_too_small',
                    message: `Element ${element.id} uses ${element.fontSize}pt; the design contract requires at least ${minimum}pt`,
                    slideId: slide.id,
                    elementId: element.id,
                });
            }
            if (approximateTextOverflow(element)) {
                issues.push({
                    severity: 'warning',
                    code: 'possible_text_overflow',
                    message: `Element ${element.id} may overflow its text box; shorten the copy or enlarge the box`,
                    slideId: slide.id,
                    elementId: element.id,
                });
            }
        }

        if (
            element.type === 'svg' &&
            (/<(?:script|foreignObject)\b/i.test(element.svg) ||
                /\son[a-z]+\s*=/i.test(element.svg) ||
                /(?:href|src)\s*=\s*["'](?:https?:|file:|javascript:)/i.test(element.svg) ||
                /@import\b/i.test(element.svg) ||
                /url\(\s*["']?\s*(?:https?:|file:|javascript:)/i.test(element.svg))
        ) {
            issues.push({
                severity: 'error',
                code: 'unsafe_svg',
                message: `SVG ${element.id} contains active content`,
                slideId: slide.id,
                elementId: element.id,
            });
        }

        if (element.type === 'chart') {
            for (const series of element.series) {
                if (series.values.length !== element.categories.length) {
                    issues.push({
                        severity: 'error',
                        code: 'chart_length_mismatch',
                        message: `Chart series ${series.name} has ${series.values.length} values for ${element.categories.length} categories`,
                        slideId: slide.id,
                        elementId: element.id,
                    });
                }
                if (series.pointColors && series.pointColors.length !== series.values.length) {
                    issues.push({
                        severity: 'error',
                        code: 'chart_point_color_length_mismatch',
                        message: `Chart series ${series.name} has ${series.pointColors.length} point colors for ${series.values.length} values`,
                        slideId: slide.id,
                        elementId: element.id,
                    });
                }
            }
        }

        if (element.type === 'table') {
            const columnCount = element.rows[0]?.length ?? 0;
            if (columnCount === 0 || element.rows.some(row => row.length !== columnCount)) {
                issues.push({
                    severity: 'error',
                    code: 'ragged_table',
                    message: `Table ${element.id} must have the same number of cells in every row`,
                    slideId: slide.id,
                    elementId: element.id,
                });
            }
            if (element.columnWidths && element.columnWidths.length !== columnCount) {
                issues.push({
                    severity: 'error',
                    code: 'table_width_mismatch',
                    message: `Table ${element.id} has ${columnCount} columns but ${element.columnWidths.length} column widths`,
                    slideId: slide.id,
                    elementId: element.id,
                });
            }
            if (element.rowHeights && element.rowHeights.length !== element.rows.length) {
                issues.push({
                    severity: 'error',
                    code: 'table_height_mismatch',
                    message: `Table ${element.id} has ${element.rows.length} rows but ${element.rowHeights.length} row heights`,
                    slideId: slide.id,
                    elementId: element.id,
                });
            }
            if (element.highlightRows.some(row => row >= element.rows.length)) {
                issues.push({
                    severity: 'error',
                    code: 'table_highlight_out_of_range',
                    message: `Table ${element.id} highlights a row that does not exist`,
                    slideId: slide.id,
                    elementId: element.id,
                });
            }
        }
    }

    const collisionCandidates = slide.elements.filter(element => element.type !== 'shape' && !element.allowOverlap);
    for (let i = 0; i < collisionCandidates.length; i += 1) {
        for (let j = i + 1; j < collisionCandidates.length; j += 1) {
            const a = collisionCandidates[i];
            const b = collisionCandidates[j];
            if (overlaps(a, b) && overlapAreaRatio(a, b) > 0.08) {
                issues.push({ severity: 'warning', code: 'element_overlap', message: `Elements ${a.id} and ${b.id} overlap`, slideId: slide.id });
            }
        }
    }
}

export function validatePresentation(spec: PresentationSpec): PresentationValidationResult {
    const issues: PresentationIssue[] = [];
    const slideIds = new Set<string>();

    if (spec.slides.length === 0) {
        issues.push({ severity: 'warning', code: 'empty_deck', message: 'The presentation has no slides yet' });
    }

    for (const slide of spec.slides) {
        if (slideIds.has(slide.id)) {
            issues.push({ severity: 'error', code: 'duplicate_slide_id', message: `Duplicate slide id: ${slide.id}`, slideId: slide.id });
        }
        slideIds.add(slide.id);
        validateSlide(slide, spec, issues);
    }

    for (let index = 1; index < spec.slides.length; index += 1) {
        if (spec.slides[index - 1].layoutKey === spec.slides[index].layoutKey) {
            issues.push({
                severity: 'warning',
                code: 'adjacent_duplicate_layout',
                message: `Slides ${spec.slides[index - 1].id} and ${spec.slides[index].id} use the same layout`,
                slideId: spec.slides[index].id,
            });
        }
    }

    const errors = issues.filter(issue => issue.severity === 'error');
    const warnings = issues.filter(issue => issue.severity === 'warning');
    return { valid: errors.length === 0, errors, warnings };
}
