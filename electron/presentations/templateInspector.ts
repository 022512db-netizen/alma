import fs from 'node:fs/promises';
import JSZip from 'jszip';

export interface PresentationTemplateInspection {
    slideCount: number;
    widthInches?: number;
    heightInches?: number;
    headFontFace?: string;
    bodyFontFace?: string;
    colors: Record<string, string>;
    layouts: string[];
}

function firstMatch(xml: string, expression: RegExp): string | undefined {
    return expression.exec(xml)?.[1];
}

function unescapeXml(value: string): string {
    return value
        .replace(/&quot;/g, '"')
        .replace(/&apos;/g, "'")
        .replace(/&lt;/g, '<')
        .replace(/&gt;/g, '>')
        .replace(/&amp;/g, '&');
}

function extractThemeColors(themeXml: string): Record<string, string> {
    const colors: Record<string, string> = {};
    const scheme = firstMatch(themeXml, /<a:clrScheme\b[^>]*>([\s\S]*?)<\/a:clrScheme>/i);
    if (!scheme) return colors;
    const colorExpression = /<a:(dk1|lt1|dk2|lt2|accent[1-6]|hlink|folHlink)\b[^>]*>([\s\S]*?)<\/a:\1>/gi;
    let match: RegExpExecArray | null;
    while ((match = colorExpression.exec(scheme))) {
        const value =
            firstMatch(match[2], /<a:srgbClr\b[^>]*\bval="([0-9A-Fa-f]{6})"/i) ?? firstMatch(match[2], /<a:sysClr\b[^>]*\blastClr="([0-9A-Fa-f]{6})"/i);
        if (value) colors[match[1]] = value.toUpperCase();
    }
    return colors;
}

function extractFonts(themeXml: string): { headFontFace?: string; bodyFontFace?: string } {
    const major = firstMatch(themeXml, /<a:majorFont\b[^>]*>([\s\S]*?)<\/a:majorFont>/i);
    const minor = firstMatch(themeXml, /<a:minorFont\b[^>]*>([\s\S]*?)<\/a:minorFont>/i);
    return {
        headFontFace: major ? firstMatch(major, /<a:latin\b[^>]*\btypeface="([^"]*)"/i) : undefined,
        bodyFontFace: minor ? firstMatch(minor, /<a:latin\b[^>]*\btypeface="([^"]*)"/i) : undefined,
    };
}

export async function inspectPresentationTemplate(filePath: string): Promise<PresentationTemplateInspection> {
    const zip = await JSZip.loadAsync(await fs.readFile(filePath));
    const slideCount = Object.keys(zip.files).filter(name => /^ppt\/slides\/slide\d+\.xml$/i.test(name)).length;
    const presentationXml = zip.file('ppt/presentation.xml') ? await zip.file('ppt/presentation.xml')!.async('text') : '';
    const sizeMatch = /<p:sldSz\b[^>]*\bcx="(\d+)"[^>]*\bcy="(\d+)"/i.exec(presentationXml);
    const themeFile = zip.file('ppt/theme/theme1.xml');
    const themeXml = themeFile ? await themeFile.async('text') : '';
    const layoutFiles = Object.keys(zip.files)
        .filter(name => /^ppt\/slideLayouts\/slideLayout\d+\.xml$/i.test(name))
        .sort();
    const layouts: string[] = [];
    for (const layoutFile of layoutFiles) {
        const xml = await zip.file(layoutFile)!.async('text');
        const name = firstMatch(xml, /<p:cSld\b[^>]*\bname="([^"]+)"/i);
        layouts.push(name ? unescapeXml(name) : layoutFile.split('/').pop()!.replace('.xml', ''));
    }
    return {
        slideCount,
        widthInches: sizeMatch ? Number(sizeMatch[1]) / 914_400 : undefined,
        heightInches: sizeMatch ? Number(sizeMatch[2]) / 914_400 : undefined,
        ...extractFonts(themeXml),
        colors: extractThemeColors(themeXml),
        layouts,
    };
}

export const presentationTemplateInspectorInternals = { extractFonts, extractThemeColors };
