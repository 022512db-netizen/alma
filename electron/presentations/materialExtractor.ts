import fs from 'node:fs/promises';
import path from 'node:path';
import { createHash, randomUUID } from 'node:crypto';
import JSZip from 'jszip';

export interface ExtractedPresentationImage {
    relationshipId: string;
    sourceName: string;
    extractedPath: string;
    sha256: string;
}

export interface ExtractedPresentationChart {
    title?: string;
    categories: string[];
    series: Array<{ name: string; values: Array<number | string> }>;
}

export interface ExtractedPresentationSlide {
    number: number;
    text: string[];
    speakerNotes: string[];
    images: ExtractedPresentationImage[];
    tables: string[][][];
    charts: ExtractedPresentationChart[];
}

export interface PresentationMaterialManifest {
    version: 1;
    sourcePath: string;
    sourceSha256: string;
    extractedAt: string;
    slideCount: number;
    slides: ExtractedPresentationSlide[];
}

export interface PresentationMaterialExtraction {
    manifest: PresentationMaterialManifest;
    manifestPath: string;
    cacheHit: boolean;
}

const MAX_SOURCE_BYTES = 250 * 1024 * 1024;
const MAX_ZIP_ENTRIES = 20_000;
const MAX_EXTRACTED_IMAGE_BYTES = 80 * 1024 * 1024;
const IMAGE_EXTENSION = new Set(['.png', '.jpg', '.jpeg', '.gif', '.svg', '.webp', '.emf', '.wmf']);

function xmlText(value: string): string {
    return value
        .replace(/&quot;/g, '"')
        .replace(/&apos;/g, "'")
        .replace(/&lt;/g, '<')
        .replace(/&gt;/g, '>')
        .replace(/&amp;/g, '&');
}

function naturalSlideNumber(name: string): number {
    return Number(/slide(\d+)\.xml$/i.exec(name)?.[1] ?? Number.MAX_SAFE_INTEGER);
}

function extractText(xml: string): string[] {
    const paragraphs: string[] = [];
    for (const paragraph of xml.matchAll(/<a:p\b[^>]*>([\s\S]*?)<\/a:p>/gi)) {
        const text = [...paragraph[1].matchAll(/<a:t\b[^>]*>([\s\S]*?)<\/a:t>/gi)]
            .map(match => xmlText(match[1]))
            .join('')
            .trim();
        if (text) paragraphs.push(text);
    }
    return paragraphs;
}

function relationshipMap(xml: string): Map<string, { target: string; type: string }> {
    const relationships = new Map<string, { target: string; type: string }>();
    for (const match of xml.matchAll(/<Relationship\b([^>]*)\/?\s*>/gi)) {
        const attributes = match[1];
        const id = /\bId="([^"]+)"/i.exec(attributes)?.[1];
        const type = /\bType="([^"]+)"/i.exec(attributes)?.[1];
        const target = /\bTarget="([^"]+)"/i.exec(attributes)?.[1];
        if (id && type && target) relationships.set(id, { type, target: xmlText(target) });
    }
    return relationships;
}

function resolveZipTarget(baseFile: string, target: string): string {
    if (target.startsWith('/')) return path.posix.normalize(target.slice(1));
    return path.posix.normalize(path.posix.join(path.posix.dirname(baseFile), target));
}

function valuesFromXml(xml: string): string[] {
    const pointValues = [...xml.matchAll(/<c:pt\b[^>]*>[\s\S]*?<c:v>([\s\S]*?)<\/c:v>[\s\S]*?<\/c:pt>/gi)].map(match => xmlText(match[1]));
    if (pointValues.length) return pointValues;
    return [...xml.matchAll(/<c:v>([\s\S]*?)<\/c:v>/gi)].map(match => xmlText(match[1]));
}

function extractCharts(chartXml: string): ExtractedPresentationChart {
    const titleBlock = /<c:title\b[^>]*>([\s\S]*?)<\/c:title>/i.exec(chartXml)?.[1] ?? '';
    const title = extractText(titleBlock).join(' ') || undefined;
    const series: ExtractedPresentationChart['series'] = [];
    let categories: string[] = [];
    for (const seriesMatch of chartXml.matchAll(/<c:ser\b[^>]*>([\s\S]*?)<\/c:ser>/gi)) {
        const body = seriesMatch[1];
        const nameBlock = /<c:tx\b[^>]*>([\s\S]*?)<\/c:tx>/i.exec(body)?.[1] ?? '';
        const name = valuesFromXml(nameBlock)[0] ?? `Series ${series.length + 1}`;
        const categoryBlock = /<c:cat\b[^>]*>([\s\S]*?)<\/c:cat>/i.exec(body)?.[1] ?? '';
        const valueBlock = /<c:val\b[^>]*>([\s\S]*?)<\/c:val>/i.exec(body)?.[1] ?? '';
        if (!categories.length) categories = valuesFromXml(categoryBlock);
        const values = valuesFromXml(valueBlock).map(value => {
            const numeric = Number(value);
            return Number.isFinite(numeric) && value.trim() !== '' ? numeric : value;
        });
        series.push({ name, values });
    }
    return { title, categories, series };
}

function extractTables(slideXml: string): string[][][] {
    return [...slideXml.matchAll(/<a:tbl\b[^>]*>([\s\S]*?)<\/a:tbl>/gi)].map(tableMatch =>
        [...tableMatch[1].matchAll(/<a:tr\b[^>]*>([\s\S]*?)<\/a:tr>/gi)].map(rowMatch =>
            [...rowMatch[1].matchAll(/<a:tc\b[^>]*>([\s\S]*?)<\/a:tc>/gi)].map(cellMatch => extractText(cellMatch[1]).join('\n'))
        )
    );
}

async function writeAtomic(filePath: string, data: string | Buffer): Promise<void> {
    await fs.mkdir(path.dirname(filePath), { recursive: true });
    const temporaryPath = `${filePath}.${randomUUID()}.tmp`;
    try {
        await fs.writeFile(temporaryPath, data);
        await fs.rename(temporaryPath, filePath);
    } finally {
        await fs.rm(temporaryPath, { force: true }).catch(() => undefined);
    }
}

async function readCachedManifest(manifestPath: string, sourceSha256: string): Promise<PresentationMaterialManifest | undefined> {
    try {
        const parsed = JSON.parse(await fs.readFile(manifestPath, 'utf8')) as PresentationMaterialManifest;
        if (parsed.version === 1 && parsed.sourceSha256 === sourceSha256) return parsed;
    } catch {
        // A partial or old cache is rebuilt below.
    }
    return undefined;
}

export async function extractPresentationMaterial(input: { filePath: string; outputRoot: string }): Promise<PresentationMaterialExtraction> {
    if (path.extname(input.filePath).toLowerCase() !== '.pptx') throw new Error('Presentation material extraction only supports .pptx files');
    const source = await fs.readFile(input.filePath);
    if (source.byteLength > MAX_SOURCE_BYTES) throw new Error(`PPTX source exceeds ${MAX_SOURCE_BYTES / 1024 / 1024} MB`);
    const sourceSha256 = createHash('sha256').update(source).digest('hex');
    const materialRoot = path.join(input.outputRoot, sourceSha256);
    const manifestPath = path.join(materialRoot, 'material.json');
    const cached = await readCachedManifest(manifestPath, sourceSha256);
    if (cached) return { manifest: cached, manifestPath, cacheHit: true };

    const zip = await JSZip.loadAsync(source);
    if (Object.keys(zip.files).length > MAX_ZIP_ENTRIES) throw new Error('PPTX source contains too many archive entries');
    const slideFiles = Object.keys(zip.files)
        .filter(name => /^ppt\/slides\/slide\d+\.xml$/i.test(name))
        .sort((a, b) => naturalSlideNumber(a) - naturalSlideNumber(b));
    const slides: ExtractedPresentationSlide[] = [];
    let extractedImageBytes = 0;

    for (const [index, slideFile] of slideFiles.entries()) {
        const slideXml = await zip.file(slideFile)!.async('text');
        const relsFile = `${path.posix.dirname(slideFile)}/_rels/${path.posix.basename(slideFile)}.rels`;
        const relsXml = zip.file(relsFile) ? await zip.file(relsFile)!.async('text') : '';
        const relationships = relationshipMap(relsXml);
        const images: ExtractedPresentationImage[] = [];
        const charts: ExtractedPresentationChart[] = [];
        let speakerNotes: string[] = [];

        for (const [relationshipId, relationship] of relationships) {
            const target = resolveZipTarget(slideFile, relationship.target);
            if (relationship.type.endsWith('/image')) {
                const extension = path.extname(target).toLowerCase();
                const imageFile = zip.file(target);
                if (!imageFile || !IMAGE_EXTENSION.has(extension)) continue;
                const data = await imageFile.async('nodebuffer');
                extractedImageBytes += data.byteLength;
                if (extractedImageBytes > MAX_EXTRACTED_IMAGE_BYTES) throw new Error('PPTX source contains too much embedded image data');
                const sha256 = createHash('sha256').update(data).digest('hex');
                const normalizedExtension = extension === '.jpeg' ? '.jpg' : extension;
                const extractedPath = path.join(materialRoot, 'assets', `${sha256}${normalizedExtension}`);
                try {
                    await fs.access(extractedPath);
                } catch {
                    await writeAtomic(extractedPath, data);
                }
                images.push({ relationshipId, sourceName: path.posix.basename(target), extractedPath, sha256 });
            } else if (relationship.type.endsWith('/chart')) {
                const chartFile = zip.file(target);
                if (chartFile) charts.push(extractCharts(await chartFile.async('text')));
            } else if (relationship.type.endsWith('/notesSlide')) {
                const notesFile = zip.file(target);
                if (notesFile) speakerNotes = extractText(await notesFile.async('text'));
            }
        }

        slides.push({ number: index + 1, text: extractText(slideXml), speakerNotes, images, tables: extractTables(slideXml), charts });
    }

    const manifest: PresentationMaterialManifest = {
        version: 1,
        sourcePath: input.filePath,
        sourceSha256,
        extractedAt: new Date().toISOString(),
        slideCount: slides.length,
        slides,
    };
    await writeAtomic(manifestPath, `${JSON.stringify(manifest, null, 2)}\n`);
    return { manifest, manifestPath, cacheHit: false };
}

export const presentationMaterialExtractorInternals = { extractCharts, extractTables, extractText, relationshipMap, resolveZipTarget };
