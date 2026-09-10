import fs from 'node:fs/promises';
import path from 'node:path';
import PptxGenJSImport from 'pptxgenjs';
import type PptxGenJS from 'pptxgenjs';
import QRCode from 'qrcode';
import JSZip from 'jszip';
import { renderMermaidSVG } from 'beautiful-mermaid';
import { renderPresentationIconSvg } from './iconCatalog';
import { renderPresentationMathSvg } from './mathRenderer';
import type { PresentationSpec, SlideElement } from './schema';
import { validatePresentation } from './validation';

const PptxGenJSConstructor = ((PptxGenJSImport as typeof PptxGenJSImport & { default?: typeof PptxGenJSImport }).default ??
    PptxGenJSImport) as typeof PptxGenJSImport;

function textOptions(element: Extract<SlideElement, { type: 'text' }>, spec: PresentationSpec): PptxGenJS.TextPropsOptions {
    return {
        objectName: element.id,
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
    if (
        /<(?:script|foreignObject)\b/i.test(svg) ||
        /\son[a-z]+\s*=/i.test(svg) ||
        /(?:href|src)\s*=\s*["'](?:https?:|file:|javascript:)/i.test(svg) ||
        /@import\b/i.test(svg) ||
        /url\(\s*["']?\s*(?:https?:|file:|javascript:)/i.test(svg)
    ) {
        throw new Error('SVG element contains active or external content');
    }
    return `data:image/svg+xml;base64,${Buffer.from(svg, 'utf8').toString('base64')}`;
}

function mixHex(foreground: string, background: string, foregroundPercent: number): string {
    const parse = (value: string) => {
        const normalized = value.replace(/^#/, '');
        return [0, 2, 4].map(offset => Number.parseInt(normalized.slice(offset, offset + 2), 16));
    };
    const fg = parse(foreground);
    const bg = parse(background);
    const ratio = foregroundPercent / 100;
    return `#${fg
        .map((channel, index) => Math.round(channel * ratio + bg[index]! * (1 - ratio)))
        .map(channel => channel.toString(16).padStart(2, '0'))
        .join('')}`;
}

function flattenDiagramColors(svg: string, colors: Record<string, string>): string {
    const replacements: Record<string, string> = {
        bg: colors.bg,
        fg: colors.fg,
        line: colors.line,
        accent: colors.accent,
        muted: colors.muted,
        surface: colors.surface,
        border: colors.border,
        _text: colors.fg,
        '_text-sec': colors.muted,
        '_text-muted': mixHex(colors.fg, colors.bg, 40),
        '_text-faint': mixHex(colors.fg, colors.bg, 25),
        _line: colors.line,
        _arrow: colors.accent,
        '_node-fill': colors.surface,
        '_node-stroke': colors.border,
        '_group-fill': colors.bg,
        '_group-hdr': mixHex(colors.fg, colors.bg, 5),
        '_inner-stroke': mixHex(colors.fg, colors.bg, 12),
        '_key-badge': mixHex(colors.fg, colors.bg, 10),
    };
    let flattened = svg;
    for (const [name, value] of Object.entries(replacements)) {
        flattened = flattened.replace(new RegExp(`var\\(--${name}(?:,[^)]+)?\\)`, 'g'), value);
    }
    return flattened.replace(/\n\s*svg\s*\{[\s\S]*?\n\s*\}\s*(?=<\/style>)/, '');
}

function containedSvgRect(svg: string, box: { x: number; y: number; w: number; h: number }): { x: number; y: number; w: number; h: number } {
    const viewBox = svg.match(/\bviewBox\s*=\s*["']\s*[-\d.]+\s+[-\d.]+\s+([\d.]+)\s+([\d.]+)\s*["']/i);
    const width = Number(viewBox?.[1]);
    const height = Number(viewBox?.[2]);
    if (!(width > 0) || !(height > 0)) return box;
    const sourceRatio = width / height;
    const boxRatio = box.w / box.h;
    if (sourceRatio >= boxRatio) {
        const h = box.w / sourceRatio;
        return { x: box.x, y: box.y + (box.h - h) / 2, w: box.w, h };
    }
    const w = box.h * sourceRatio;
    return { x: box.x + (box.w - w) / 2, y: box.y, w, h: box.h };
}

function diagramSvg(element: Extract<SlideElement, { type: 'diagram' }>, spec: PresentationSpec): string {
    const colors = {
        bg: `#${element.background ?? spec.theme.background}`,
        fg: `#${element.foreground ?? spec.theme.foreground}`,
        line: `#${element.line ?? spec.theme.muted}`,
        accent: `#${element.accent ?? spec.theme.accent}`,
        muted: `#${spec.theme.muted}`,
        surface: `#${element.surface ?? spec.theme.background}`,
        border: `#${element.border ?? spec.theme.muted}`,
    };
    const svg = renderMermaidSVG(element.source, {
        ...colors,
        font: spec.theme.bodyFontFace,
        padding: element.padding,
        transparent: element.transparent,
    }).replace(/\s*@import\s+url\([^)]*\);?/gi, '');
    if (!svg.includes('<svg')) throw new Error(`Diagram ${element.id} could not be rendered`);
    return flattenDiagramColors(svg, colors);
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
            objectName: element.id,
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
        const position = element.fit === 'contain' ? containedSvgRect(element.svg, element) : element;
        slide.addImage({
            objectName: element.id,
            data: safeSvgData(element.svg),
            x: position.x,
            y: position.y,
            w: position.w,
            h: position.h,
            altText: element.altText,
            hyperlink: element.hyperlink,
        });
        return;
    }

    if (element.type === 'diagram') {
        const svg = diagramSvg(element, spec);
        const position = containedSvgRect(svg, element);
        slide.addImage({
            objectName: element.id,
            data: safeSvgData(svg),
            x: position.x,
            y: position.y,
            w: position.w,
            h: position.h,
            altText: element.altText,
        });
        return;
    }

    if (element.type === 'icon') {
        const svg = renderPresentationIconSvg(element.name, element.color ?? spec.theme.foreground, element.strokeWidth);
        const position = containedSvgRect(svg, element);
        slide.addImage({ data: safeSvgData(svg), ...position, altText: element.altText, hyperlink: element.hyperlink, objectName: element.id });
        return;
    }

    if (element.type === 'math') {
        const svg = renderPresentationMathSvg(element.latex, element.color ?? spec.theme.foreground, element.display);
        const position = containedSvgRect(svg, element);
        slide.addImage({ data: safeSvgData(svg), ...position, altText: element.altText, objectName: element.id });
        return;
    }

    if (element.type === 'qr') {
        const data = await QRCode.toDataURL(element.data, {
            errorCorrectionLevel: qrErrorCorrection(element.errorCorrection),
            margin: element.margin,
            color: { dark: `#${element.dark}`, light: `#${element.light}` },
            width: 1_024,
        });
        slide.addImage({ data, x: element.x, y: element.y, w: element.w, h: element.h, altText: element.altText, objectName: element.id });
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
            objectName: element.id,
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
        const legendPosition = { bottom: 'b', left: 'l', right: 'r', top: 't', topRight: 'tr' }[element.legendPosition] as 'b' | 'l' | 'r' | 't' | 'tr';
        const dataLabelPosition = element.dataLabelPosition
            ? ({ bottom: 'b', bestFit: 'bestFit', center: 'ctr', left: 'l', right: 'r', top: 't', insideEnd: 'inEnd', outsideEnd: 'outEnd' }[
                  element.dataLabelPosition
              ] as 'b' | 'bestFit' | 'ctr' | 'l' | 'r' | 't' | 'inEnd' | 'outEnd')
            : undefined;
        const options: PptxGenJS.IChartOpts = {
            objectName: element.id,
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
            showLabel: element.showLabel,
            showSerName: element.showSeriesName,
            showPercent: element.showPercent ?? (element.chartType === 'pie' || element.chartType === 'doughnut'),
            chartColors: element.series.map(series => series.color ?? spec.theme.accent),
            legendPos: legendPosition,
            legendFontFace: spec.theme.bodyFontFace,
            legendFontSize: 12,
            dataLabelPosition,
            dataLabelFontFace: spec.theme.bodyFontFace,
            dataLabelFontSize: 11,
            catAxisTitle: element.categoryAxisTitle,
            showCatAxisTitle: Boolean(element.categoryAxisTitle),
            valAxisTitle: element.valueAxisTitle,
            showValAxisTitle: Boolean(element.valueAxisTitle),
            valAxisMinVal: element.valueAxisMin,
            valAxisMaxVal: element.valueAxisMax,
            valLabelFormatCode: element.valueFormatCode,
            valGridLine: { color: element.gridLineColor ?? spec.theme.muted, size: 0.6, style: element.showGridLines ? 'solid' : 'none' },
            chartArea: { fill: { color: spec.theme.background, transparency: 100 }, border: { color: spec.theme.background, pt: 0 } },
            plotArea: { fill: { color: spec.theme.background, transparency: 100 }, border: { color: spec.theme.background, pt: 0 } },
            lineSize: element.lineSize,
            lineSmooth: element.smoothLine,
            lineDataSymbol: element.marker,
            holeSize: element.doughnutHoleSize,
        };
        if (element.chartType === 'bar' || element.chartType === 'column') {
            options.barDir = element.chartType === 'column' ? 'col' : 'bar';
            options.barGrouping = element.grouping;
            options.barOverlapPct = element.grouping === 'clustered' ? 0 : 100;
        }
        slide.addChart(
            chartType as PptxGenJS.CHART_NAME,
            element.series.map(series => ({ name: series.name, labels: element.categories, values: series.values })),
            options
        );
        return;
    }

    const rows: PptxGenJS.TableRow[] = element.rows.map((row, rowIndex) => {
        const isHeader = rowIndex < element.headerRows;
        const fill = isHeader
            ? (element.headerFill ?? spec.theme.accent)
            : element.highlightRows.includes(rowIndex)
              ? (element.highlightFill ?? spec.theme.accent)
              : element.alternateRowFill && rowIndex % 2 === element.headerRows % 2
                ? element.alternateRowFill
                : (element.bodyFill ?? spec.theme.background);
        return row.map((text, columnIndex) => ({
            text,
            options: {
                bold: isHeader || (element.firstColumnBold && columnIndex === 0),
                color: isHeader ? (element.headerColor ?? 'FFFFFF') : (element.color ?? spec.theme.foreground),
                fill: { color: fill },
                align: element.align,
                valign: element.valign,
                margin: element.cellMargin,
            },
        }));
    });
    slide.addTable(rows, {
        objectName: element.id,
        x: element.x,
        y: element.y,
        w: element.w,
        h: element.h,
        fontFace: spec.theme.bodyFontFace,
        fontSize: element.fontSize,
        border: { color: element.borderColor ?? 'D1D5DB', pt: element.borderWidth },
        margin: element.cellMargin,
        colW: element.columnWidths,
        rowH: element.rowHeights,
        autoPage: false,
    });
}

function gradientXml(gradient: NonNullable<PresentationSpec['slides'][number]['backgroundGradient']>): string {
    const stops = gradient.stops
        .map(stop => {
            const alpha = Math.round((100 - stop.transparency) * 1_000);
            return `<a:gs pos="${Math.round(stop.position * 100_000)}"><a:srgbClr val="${stop.color}"><a:alpha val="${alpha}"/></a:srgbClr></a:gs>`;
        })
        .join('');
    return `<p:bg><p:bgPr><a:gradFill rotWithShape="1"><a:gsLst>${stops}</a:gsLst><a:lin ang="${Math.round(gradient.angle * 60_000)}" scaled="1"/></a:gradFill><a:effectLst/></p:bgPr></p:bg>`;
}

function transitionXml(transition: NonNullable<PresentationSpec['slides'][number]['transition']>): string {
    const speed = { slow: 'slow', medium: 'med', fast: 'fast' }[transition.speed];
    const direction = { left: 'l', right: 'r', up: 'u', down: 'd' }[transition.direction];
    const advanceTime = transition.advanceAfterSeconds === undefined ? '' : ` advTm="${Math.round(transition.advanceAfterSeconds * 1_000)}"`;
    const body = {
        cut: '<p:cut thruBlk="0"/>',
        fade: '<p:fade/>',
        push: `<p:push dir="${direction}"/>`,
        wipe: `<p:wipe dir="${direction}"/>`,
        split: `<p:split orient="${transition.orientation === 'horizontal' ? 'horz' : 'vert'}" dir="${transition.splitDirection}"/>`,
        randomBars: `<p:randomBar dir="${transition.orientation === 'horizontal' ? 'horz' : 'vert'}"/>`,
    }[transition.type];
    return `<p:transition spd="${speed}" advClick="${transition.advanceOnClick ? 1 : 0}"${advanceTime}>${body}</p:transition>`;
}

type ElementAnimation = SlideElement['animations'][number];

function animationPreset(animation: ElementAnimation): { presetId: number; presetSubtype: number; filter?: string } {
    const direction = animation.direction;
    if (animation.effect === 'appear') return { presetId: 1, presetSubtype: 0 };
    if (animation.effect === 'fade') return { presetId: 9, presetSubtype: 0, filter: 'fade' };
    if (animation.effect === 'dissolve') return { presetId: 10, presetSubtype: 0, filter: 'dissolve' };
    if (animation.effect === 'wipe') {
        const subtype = direction === 'down' ? 4 : direction === 'up' ? 1 : direction === 'left' ? 8 : 2;
        return { presetId: 22, presetSubtype: subtype, filter: `wipe(${direction === 'horizontal' || direction === 'vertical' ? 'right' : direction})` };
    }
    if (animation.effect === 'wedge') return { presetId: 37, presetSubtype: 0, filter: 'wedge' };
    if (animation.effect === 'wheel') return { presetId: 21, presetSubtype: animation.spokes, filter: `wheel(${animation.spokes})` };
    if (animation.effect === 'circle') {
        const inward = direction === 'in';
        return { presetId: inward ? 18 : 19, presetSubtype: 12, filter: `circle(${inward ? 'in' : 'out'})` };
    }
    if (animation.effect === 'strips') {
        const stripDirection = direction === 'right' || direction === 'down' ? 'downRight' : direction === 'up' ? 'upLeft' : 'downLeft';
        const subtype = { downLeft: 0, downRight: 1, upLeft: 2, upRight: 3 }[stripDirection] ?? 0;
        return { presetId: 25, presetSubtype: subtype, filter: `strips(${stripDirection})` };
    }
    if (animation.effect === 'blinds') {
        const orientation = direction === 'vertical' ? 'vertical' : 'horizontal';
        return { presetId: 42, presetSubtype: orientation === 'horizontal' ? 10 : 5, filter: `blinds(${orientation})` };
    }
    if (animation.effect === 'checkerboard') {
        const checkerDirection = direction === 'down' || direction === 'vertical' ? 'down' : 'across';
        return { presetId: 43, presetSubtype: checkerDirection === 'across' ? 0 : 1, filter: `checkerboard(${checkerDirection})` };
    }
    if (animation.effect === 'barnDoor') {
        const orientation = direction === 'horizontal' ? 'Horizontal' : 'Vertical';
        const inward = direction === 'in';
        return { presetId: 45, presetSubtype: inward ? 0 : orientation === 'Horizontal' ? 3 : 2, filter: `barn(${inward ? 'in' : 'out'}${orientation})` };
    }
    const orientation = direction === 'vertical' ? 'vertical' : 'horizontal';
    return { presetId: 52, presetSubtype: orientation === 'horizontal' ? 0 : 1, filter: `randombar(${orientation})` };
}

function animationEffectXml(
    shapeId: number,
    animation: ElementAnimation,
    nodeType: 'clickEffect' | 'withEffect' | 'afterEffect',
    nextId: () => number
): string {
    const preset = animationPreset(animation);
    const effectId = nextId();
    const visible = animation.phase === 'entrance';
    const setId = nextId();
    const setDelay = visible ? 0 : Math.max(0, animation.durationMs - 1);
    const visibility = `<p:set><p:cBhvr><p:cTn id="${setId}" dur="1" fill="hold"><p:stCondLst><p:cond delay="${setDelay}"/></p:stCondLst></p:cTn><p:tgtEl><p:spTgt spid="${shapeId}"/></p:tgtEl><p:attrNameLst><p:attrName>style.visibility</p:attrName></p:attrNameLst></p:cBhvr><p:to><p:strVal val="${visible ? 'visible' : 'hidden'}"/></p:to></p:set>`;
    const filter = preset.filter
        ? `<p:animEffect transition="${visible ? 'in' : 'out'}" filter="${preset.filter}"><p:cBhvr><p:cTn id="${nextId()}" dur="${animation.durationMs}"/><p:tgtEl><p:spTgt spid="${shapeId}"/></p:tgtEl></p:cBhvr></p:animEffect>`
        : '';
    const behaviors = visible ? `${visibility}${filter}` : `${filter}${visibility}`;
    return `<p:par><p:cTn id="${effectId}"${preset.filter ? ` dur="${animation.durationMs}"` : ''} fill="hold" nodeType="${nodeType}" grpId="0" presetID="${preset.presetId}" presetClass="${visible ? 'entr' : 'exit'}" presetSubtype="${preset.presetSubtype}"><p:stCondLst><p:cond delay="${animation.delayMs}"/></p:stCondLst><p:childTnLst>${behaviors}</p:childTnLst></p:cTn></p:par>`;
}

function decodeXmlAttribute(value: string): string {
    return value
        .replace(/&quot;/g, '"')
        .replace(/&apos;/g, "'")
        .replace(/&lt;/g, '<')
        .replace(/&gt;/g, '>')
        .replace(/&amp;/g, '&');
}

function animationTimingXml(slideXml: string, slideSpec: PresentationSpec['slides'][number]): string | undefined {
    const animated = slideSpec.elements.flatMap(element => element.animations.map(animation => ({ elementId: element.id, animation })));
    if (!animated.length) return undefined;
    const shapeIds = new Map<string, number>();
    for (const match of slideXml.matchAll(/<p:cNvPr\b[^>]*\bid="(\d+)"[^>]*\bname="([^"]*)"/gi)) {
        shapeIds.set(decodeXmlAttribute(match[2]), Number(match[1]));
    }
    const descriptors = animated.map(item => {
        const shapeId = shapeIds.get(item.elementId);
        if (!shapeId) throw new Error(`Animation target ${item.elementId} was not found in generated slide ${slideSpec.id}`);
        return { ...item, shapeId };
    });
    const groups: (typeof descriptors)[] = [];
    for (const descriptor of descriptors) {
        if (descriptor.animation.start === 'click' || groups.length === 0) groups.push([descriptor]);
        else groups[groups.length - 1].push(descriptor);
    }
    let timeNodeId = 3;
    const nextId = () => timeNodeId++;
    const groupXml = groups
        .map(group => {
            const outerId = nextId();
            const stages: Array<typeof group> = [];
            for (const descriptor of group) {
                if (descriptor.animation.start === 'withPrevious' && stages.length) stages[stages.length - 1].push(descriptor);
                else stages.push([descriptor]);
            }
            let elapsed = 0;
            const stageXml = stages
                .map((stage, stageIndex) => {
                    const wrapperId = nextId();
                    const stageDelay = stageIndex === 0 ? 0 : elapsed;
                    const effects = stage
                        .map((descriptor, index) =>
                            animationEffectXml(
                                descriptor.shapeId,
                                descriptor.animation,
                                stageIndex === 0 && index === 0 ? 'clickEffect' : index === 0 ? 'afterEffect' : 'withEffect',
                                nextId
                            )
                        )
                        .join('');
                    elapsed += Math.max(...stage.map(descriptor => descriptor.animation.delayMs + descriptor.animation.durationMs));
                    return `<p:par><p:cTn id="${wrapperId}" fill="hold"><p:stCondLst><p:cond delay="${stageDelay}"/></p:stCondLst><p:childTnLst>${effects}</p:childTnLst></p:cTn></p:par>`;
                })
                .join('');
            return `<p:par><p:cTn id="${outerId}" fill="hold"><p:stCondLst><p:cond delay="indefinite"/></p:stCondLst><p:childTnLst>${stageXml}</p:childTnLst></p:cTn></p:par>`;
        })
        .join('');
    const buildList = [...new Set(descriptors.map(descriptor => descriptor.shapeId))].map(shapeId => `<p:bldP spid="${shapeId}" grpId="0"/>`).join('');
    return `<p:timing><p:tnLst><p:par><p:cTn id="1" dur="indefinite" restart="never" nodeType="tmRoot"><p:childTnLst><p:seq concurrent="1" nextAc="seek"><p:cTn id="2" dur="indefinite" nodeType="mainSeq"><p:childTnLst>${groupXml}</p:childTnLst></p:cTn><p:prevCondLst><p:cond evt="onPrev" delay="0"><p:tgtEl><p:sldTgt/></p:tgtEl></p:cond></p:prevCondLst><p:nextCondLst><p:cond evt="onNext" delay="0"><p:tgtEl><p:sldTgt/></p:tgtEl></p:cond></p:nextCondLst></p:seq></p:childTnLst></p:cTn></p:par></p:tnLst><p:bldLst>${buildList}</p:bldLst></p:timing>`;
}

function chartPointXml(index: number, color: string): string {
    return `<c:dPt><c:idx val="${index}"/><c:spPr><a:solidFill><a:srgbClr val="${color}"/></a:solidFill></c:spPr></c:dPt>`;
}

function applyChartPointColors(xml: string, chart: Extract<SlideElement, { type: 'chart' }>): string {
    let seriesIndex = 0;
    return xml.replace(/<c:ser\b[\s\S]*?<\/c:ser>/g, block => {
        const series = chart.series[seriesIndex++];
        if (!series?.pointColors?.some(Boolean)) return block;
        const withoutExistingPoints = block.replace(/<c:dPt\b[\s\S]*?<\/c:dPt>\s*/g, '');
        const points = series.pointColors.map((color, index) => (color ? chartPointXml(index, color) : '')).join('');
        if (!points) return withoutExistingPoints;
        if (/<c:dLbls\b/.test(withoutExistingPoints)) return withoutExistingPoints.replace(/(<c:dLbls\b)/, `${points}$1`);
        if (/<c:cat\b/.test(withoutExistingPoints)) return withoutExistingPoints.replace(/(<c:cat\b)/, `${points}$1`);
        return withoutExistingPoints.replace(/(<\/c:ser>)/, `${points}$1`);
    });
}

async function applyNativeSlideEnhancements(targetPath: string, spec: PresentationSpec): Promise<void> {
    const hasSlideEnhancements = spec.slides.some(
        slide => slide.backgroundGradient || slide.transition || slide.elements.some(element => element.animations.length)
    );
    const charts = spec.slides.flatMap(slide =>
        [...slide.elements]
            .sort((a, b) => a.zIndex - b.zIndex)
            .filter((element): element is Extract<SlideElement, { type: 'chart' }> => element.type === 'chart')
    );
    const hasChartPointColors = charts.some(chart => chart.series.some(series => series.pointColors?.some(Boolean)));
    if (!hasSlideEnhancements && !hasChartPointColors) return;
    const zip = await JSZip.loadAsync(await fs.readFile(targetPath));
    if (hasSlideEnhancements) {
        for (const [index, slideSpec] of spec.slides.entries()) {
            if (!slideSpec.backgroundGradient && !slideSpec.transition && !slideSpec.elements.some(element => element.animations.length)) continue;
            const slidePath = `ppt/slides/slide${index + 1}.xml`;
            const entry = zip.file(slidePath);
            if (!entry) throw new Error(`Generated presentation is missing ${slidePath}`);
            const xml = await entry.async('text');
            const background = slideSpec.backgroundGradient ? gradientXml(slideSpec.backgroundGradient) : undefined;
            const withBackground = background
                ? /<p:bg>[\s\S]*?<\/p:bg>/i.test(xml)
                    ? xml.replace(/<p:bg>[\s\S]*?<\/p:bg>/i, background)
                    : xml.replace(/(<p:cSld\b[^>]*>)/i, `$1${background}`)
                : xml;
            const withoutExistingTransition = withBackground.replace(/<p:transition\b[\s\S]*?<\/p:transition>/i, '');
            const withTransition = slideSpec.transition
                ? withoutExistingTransition.replace(/(<\/p:clrMapOvr>)/i, `$1${transitionXml(slideSpec.transition)}`)
                : withoutExistingTransition;
            const withoutExistingTiming = withTransition.replace(/<p:timing\b[\s\S]*?<\/p:timing>/i, '');
            const timing = animationTimingXml(withoutExistingTiming, slideSpec);
            const updated = timing
                ? /<\/p:transition>/i.test(withoutExistingTiming)
                    ? withoutExistingTiming.replace(/(<\/p:transition>)/i, `$1${timing}`)
                    : withoutExistingTiming.replace(/(<\/p:clrMapOvr>)/i, `$1${timing}`)
                : withoutExistingTiming;
            if (updated === xml) throw new Error(`Could not apply native slide enhancements to slide ${slideSpec.id}`);
            zip.file(slidePath, updated);
        }
    }
    const chartPaths = Object.keys(zip.files)
        .filter(name => /^ppt\/charts\/chart\d+\.xml$/.test(name))
        .sort((a, b) => Number(a.match(/chart(\d+)\.xml$/)?.[1] ?? 0) - Number(b.match(/chart(\d+)\.xml$/)?.[1] ?? 0));
    for (const [index, chart] of charts.entries()) {
        if (!chart.series.some(series => series.pointColors?.some(Boolean))) continue;
        const chartPath = chartPaths[index];
        if (!chartPath) throw new Error(`Generated presentation is missing the OOXML part for chart ${chart.id}`);
        const entry = zip.file(chartPath);
        if (!entry) throw new Error(`Generated presentation is missing ${chartPath}`);
        const xml = await entry.async('text');
        const updated = applyChartPointColors(xml, chart);
        if (updated === xml) throw new Error(`Could not apply point colors to chart ${chart.id}`);
        zip.file(chartPath, updated);
    }
    await fs.writeFile(targetPath, await zip.generateAsync({ type: 'nodebuffer', compression: 'DEFLATE' }));
}

export async function compilePresentation(spec: PresentationSpec, targetPath = spec.outputPath): Promise<void> {
    const validation = validatePresentation(spec);
    if (!validation.valid) {
        throw new Error(`Presentation validation failed: ${validation.errors.map(issue => issue.message).join('; ')}`);
    }

    await fs.mkdir(path.dirname(targetPath), { recursive: true });
    const pptx = new PptxGenJSConstructor();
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
    await applyNativeSlideEnhancements(targetPath, spec);
}

export const presentationCompilerInternals = { animationTimingXml, applyChartPointColors, gradientXml, safeSvgData, transitionXml };
