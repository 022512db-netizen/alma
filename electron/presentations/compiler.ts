import fs from 'node:fs/promises';
import path from 'node:path';
import PptxGenJS from 'pptxgenjs';
import QRCode from 'qrcode';
import type { PresentationSpec, SlideElement } from './schema';
import { validatePresentation } from './validation';

function textOptions(element: Extract<SlideElement, { type: 'text' }>, spec: PresentationSpec): PptxGenJS.TextPropsOptions {
    return {
        x: element.x,
        y: element.y,
        w: element.w,
        h: element.h,
        fontFace: element.fontFace ?? spec.theme.bodyFontFace,
        fontSize: element.fontSize,
        color: element.color ?? spec.theme.foreground,
        bold: element.bold,
        italic: element.italic,
        align: element.align,
        valign: element.valign,
        margin: element.margin,
        breakLine: element.breakLine,
        transparency: element.transparency,
        fit: element.fit,
        lineSpacing: element.lineSpacing,
        paraSpaceBefore: element.paragraphSpacingBefore,
        paraSpaceAfter: element.paragraphSpacingAfter,
        bullet: element.bullet,
        indentLevel: element.indentLevel,
        hyperlink: element.hyperlink,
    };
}

function richTextRuns(element: Extract<SlideElement, { type: 'text' }>): PptxGenJS.TextProps[] {
    return (element.runs ?? []).map(run => ({
        text: run.text,
        options: {
            fontFace: run.fontFace,
            fontSize: run.fontSize,
            color: run.color,
            bold: run.bold,
            italic: run.italic,
            underline: run.underline ? { style: 'sng' } : undefined,
            strike: run.strike,
            superscript: run.superscript,
            subscript: run.subscript,
            breakLine: run.breakLine,
            softBreakBefore: run.softBreakBefore,
            bullet: run.bullet,
            indentLevel: run.indentLevel,
            hyperlink: run.hyperlink,
        },
    }));
}

function safeSvgData(svg: string): string {
    if (!/^\s*(?:<\?xml[^>]*>\s*)?<svg\b/i.test(svg)) throw new Error('SVG element must contain an <svg> root');
    if (/<(?:script|foreignObject)\b/i.test(svg) || /\son[a-z]+\s*=/i.test(svg) || /(?:href|src)\s*=\s*["'](?:https?:|file:|javascript:)/i.test(svg)) {
        throw new Error('SVG element contains active or external content');
    }
    return `data:image/svg+xml;base64,${Buffer.from(svg, 'utf8').toString('base64')}`;
}

function qrErrorCorrection(value: Extract<SlideElement, { type: 'qr' }>['errorCorrection']): 'L' | 'M' | 'Q' | 'H' {
    return { low: 'L', medium: 'M', quartile: 'Q', high: 'H' }[value] as 'L' | 'M' | 'Q' | 'H';
}

async function addElement(slide: PptxGenJS.Slide, element: SlideElement, spec: PresentationSpec): Promise<void> {
    if (element.type === 'text') {
        slide.addText(element.runs ? richTextRuns(element) : element.text, textOptions(element, spec));
        return;
    }

    if (element.type === 'image') {
        slide.addImage({
            path: path.isAbsolute(element.path) ? element.path : path.resolve(spec.assetBasePath, element.path),
            x: element.x,
            y: element.y,
            w: element.w,
            h: element.h,
            sizing: element.fit === 'stretch' ? undefined : { type: element.fit, w: element.w, h: element.h },
            altText: element.altText,
            transparency: element.transparency,
            rounding: element.rounding,
        });
        return;
    }

    if (element.type === 'svg') {
        slide.addImage({
            data: safeSvgData(element.svg),
            x: element.x,
            y: element.y,
            w: element.w,
            h: element.h,
            sizing: element.fit === 'stretch' ? undefined : { type: 'contain', w: element.w, h: element.h },
            altText: element.altText,
            hyperlink: element.hyperlink,
        });
        return;
    }

    if (element.type === 'qr') {
        const data = await QRCode.toDataURL(element.data, {
            errorCorrectionLevel: qrErrorCorrection(element.errorCorrection),
            margin: element.margin,
            color: { dark: `#${element.dark}`, light: `#${element.light}` },
            width: 1_024,
        });
        slide.addImage({ data, x: element.x, y: element.y, w: element.w, h: element.h, altText: element.altText });
        return;
    }

    if (element.type === 'code') {
        slide.addShape('roundRect', {
            x: element.x,
            y: element.y,
            w: element.w,
            h: element.h,
            rectRadius: 0.06,
            fill: { color: element.background },
            line: { transparency: 100 },
        });
        if (element.showLanguage && element.language) {
            slide.addText(element.language.toUpperCase(), {
                x: element.x + element.w - 1.65,
                y: element.y + 0.12,
                w: 1.4,
                h: 0.25,
                fontFace: spec.theme.bodyFontFace,
                fontSize: 9,
                bold: true,
                color: element.accent ?? spec.theme.accent,
                align: 'right',
                margin: 0,
            });
        }
        slide.addText(element.code, {
            x: element.x,
            y: element.y,
            w: element.w,
            h: element.h,
            fontFace: element.fontFace,
            fontSize: element.fontSize,
            color: element.color,
            margin: element.padding,
            valign: 'middle',
            breakLine: false,
            fit: 'shrink',
        });
        return;
    }

    if (element.type === 'shape') {
        const shapeType = element.shape === 'roundRect' ? 'roundRect' : element.shape;
        slide.addShape(shapeType as PptxGenJS.ShapeType, {
            x: element.x,
            y: element.y,
            w: element.w,
            h: element.h,
            fill: element.fill ? { color: element.fill, transparency: element.fillTransparency } : { color: spec.theme.background, transparency: 100 },
            line:
                element.lineWidth > 0
                    ? {
                          color: element.line ?? spec.theme.foreground,
                          width: element.lineWidth,
                          dashType: element.dash,
                          beginArrowType: element.beginArrow,
                          endArrowType: element.endArrow,
                      }
                    : { transparency: 100 },
            rotate: element.rotation,
            hyperlink: element.hyperlink,
        });
        return;
    }

    if (element.type === 'chart') {
        const chartType = element.chartType === 'column' ? 'bar' : element.chartType;
        const options: PptxGenJS.IChartOpts = {
            x: element.x,
            y: element.y,
            w: element.w,
            h: element.h,
            catAxisLabelFontFace: spec.theme.bodyFontFace,
            valAxisLabelFontFace: spec.theme.bodyFontFace,
            showLegend: element.showLegend,
            showTitle: element.showTitle,
            title: element.title,
            showValue: element.showValue,
            showPercent: element.chartType === 'pie' || element.chartType === 'doughnut',
            chartColors: element.series.map(series => series.color ?? spec.theme.accent),
        };
        if (element.chartType === 'column') options.barDir = 'col';
        slide.addChart(
            chartType as PptxGenJS.CHART_NAME,
            element.series.map(series => ({ name: series.name, labels: element.categories, values: series.values })),
            options
        );
        return;
    }

    const rows: PptxGenJS.TableRow[] = element.rows.map((row, rowIndex) =>
        row.map(text => ({
            text,
            options: {
                bold: rowIndex < element.headerRows,
                color: rowIndex < element.headerRows ? (element.headerColor ?? 'FFFFFF') : (element.color ?? spec.theme.foreground),
                fill: { color: rowIndex < element.headerRows ? (element.headerFill ?? spec.theme.accent) : spec.theme.background },
            },
        }))
    );
    slide.addTable(rows, {
        x: element.x,
        y: element.y,
        w: element.w,
        h: element.h,
        fontFace: spec.theme.bodyFontFace,
        fontSize: element.fontSize,
        border: { color: element.borderColor ?? 'D1D5DB', pt: 1 },
        margin: 0.08,
        colW: element.columnWidths,
        autoPage: false,
    });
}

export async function compilePresentation(spec: PresentationSpec, targetPath = spec.outputPath): Promise<void> {
    const validation = validatePresentation(spec);
    if (!validation.valid) {
        throw new Error(`Presentation validation failed: ${validation.errors.map(issue => issue.message).join('; ')}`);
    }

    await fs.mkdir(path.dirname(targetPath), { recursive: true });
    const pptx = new PptxGenJS();
    pptx.layout = spec.layout === 'wide' ? 'LAYOUT_WIDE' : 'LAYOUT_4X3';
    pptx.author = spec.author;
    pptx.company = spec.company ?? '';
    pptx.subject = spec.subject ?? spec.story.coreMessage;
    pptx.title = spec.title;
    (pptx as unknown as { lang: string }).lang = 'zh-CN';
    pptx.theme = { headFontFace: spec.theme.headFontFace, bodyFontFace: spec.theme.bodyFontFace };

    for (const slideSpec of spec.slides) {
        const slide = pptx.addSlide();
        slide.background = { color: slideSpec.background ?? spec.theme.background };
        for (const element of [...slideSpec.elements].sort((a, b) => a.zIndex - b.zIndex)) {
            await addElement(slide, element, spec);
        }
        if (slideSpec.speakerNotes) slide.addNotes(slideSpec.speakerNotes);
    }

    await pptx.writeFile({ fileName: targetPath, compression: true });
}
