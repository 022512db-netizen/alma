import fs from 'node:fs/promises';
import path from 'node:path';
import { createHash, randomUUID } from 'node:crypto';
import JSZip from 'jszip';
import { loadPdfjs } from './pdfjs';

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
const SUPPORTED_SOURCE_EXTENSIONS = new Set(['.pptx', '.docx', '.xlsx', '.pdf', '.txt', '.md', '.csv', '.json']);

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

function extractWordText(xml: string): string[] {
    return [...xml.matchAll(/<w:p\b[^>]*>([\s\S]*?)<\/w:p>/gi)]
        .map(paragraph =>
            [...paragraph[1].matchAll(/<w:t\b[^>]*>([\s\S]*?)<\/w:t>/gi)]
                .map(match => xmlText(match[1]))
                .join('')
                .trim()
        )
        .filter(Boolean);
}

function textUnits(paragraphs: string[], images: ExtractedPresentationImage[] = []): ExtractedPresentationSlide[] {
    const chunks: string[][] = [];
    let current: string[] = [];
    let characters = 0;
    for (const paragraph of paragraphs) {
        if (current.length && characters + paragraph.length > 6_000) {
            chunks.push(current);
            current = [];
            characters = 0;
        }
        current.push(paragraph);
        characters += paragraph.length;
    }
    if (current.length || !chunks.length) chunks.push(current);
    return chunks.map((text, index) => ({ number: index + 1, text, speakerNotes: [], images: index === 0 ? images : [], tables: [], charts: [] }));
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

async function extractArchiveImages(input: {
    zip: JSZip;
    names: string[];
    materialRoot: string;
    byteBudget: { used: number };
}): Promise<ExtractedPresentationImage[]> {
    const images: ExtractedPresentationImage[] = [];
    for (const name of input.names) {
        const extension = path.extname(name).toLowerCase();
        const entry = input.zip.file(name);
        if (!entry || !IMAGE_EXTENSION.has(extension)) continue;
        const data = await entry.async('nodebuffer');
        input.byteBudget.used += data.byteLength;
        if (input.byteBudget.used > MAX_EXTRACTED_IMAGE_BYTES) throw new Error('Source contains too much embedded image data');

        const sha256 = createHash('sha256').update(data).digest('hex');
        const normalizedExtension = extension === '.jpeg' ? '.jpg' : extension;
        const extractedPath = path.join(input.materialRoot, 'assets', `${sha256}${normalizedExtension}`);
        try {
            await fs.access(extractedPath);
        } catch {
            await writeAtomic(extractedPath, data);
        }
        images.push({ relationshipId: name, sourceName: path.posix.basename(name), extractedPath, sha256 });
    }
    return images;
}

async function extractPdfUnits(source: Buffer): Promise<ExtractedPresentationSlide[]> {
    const { getDocument } = await loadPdfjs();
    const document = await getDocument({ data: new Uint8Array(source), isEvalSupported: false, useWorkerFetch: false }).promise;
    const slides: ExtractedPresentationSlide[] = [];
    try {
        for (let pageNumber = 1; pageNumber <= document.numPages; pageNumber += 1) {
            const page = await document.getPage(pageNumber);
            const content = await page.getTextContent();
            const text = content.items
                .map(item => ('str' in item ? item.str : ''))
                .join(' ')
                .replace(/\s+/g, ' ')
                .trim();
            slides.push({ number: pageNumber, text: text ? [text] : [], speakerNotes: [], images: [], tables: [], charts: [] });
            page.cleanup();
        }
    } finally {
        await document.destroy();
    }
    return slides;
}

export async function extractPresentationMaterial(input: { filePath: string; outputRoot: string }): Promise<PresentationMaterialExtraction> {
    const extension = path.extname(input.filePath).toLowerCase();
    if (!SUPPORTED_SOURCE_EXTENSIONS.has(extension)) {
        throw new Error(`Presentation material extraction does not support ${extension || 'files without an extension'}`);
    }
    const source = await fs.readFile(input.filePath);
    if (source.byteLength > MAX_SOURCE_BYTES) throw new Error(`Source exceeds ${MAX_SOURCE_BYTES / 1024 / 1024} MB`);
    const sourceSha256 = createHash('sha256').update(source).digest('hex');
    const materialRoot = path.join(input.outputRoot, sourceSha256);
    const manifestPath = path.join(materialRoot, 'material.json');
    const cached = await readCachedManifest(manifestPath, sourceSha256);
    if (cached) return { manifest: cached, manifestPath, cacheHit: true };

    if (extension !== '.pptx') {
        let slides: ExtractedPresentationSlide[];
        if (extension === '.pdf') {
            slides = await extractPdfUnits(source);
        } else if (extension === '.docx') {
            const zip = await JSZip.loadAsync(source);
            if (Object.keys(zip.files).length > MAX_ZIP_ENTRIES) throw new Error('DOCX source contains too many archive entries');
            const documentXml = zip.file('word/document.xml');
            if (!documentXml) throw new Error('DOCX source is missing word/document.xml');
            const byteBudget = { used: 0 };
            const images = await extractArchiveImages({
                zip,
                names: Object.keys(zip.files).filter(name => name.startsWith('word/media/')),
                materialRoot,
                byteBudget,
            });
            slides = textUnits(extractWordText(await documentXml.async('text')), images);
        } else if (extension === '.xlsx') {
            const module = await import('xlsx');
            const xlsx = ('default' in module ? module.default : module) as typeof import('xlsx');
            const workbook = xlsx.read(source, { type: 'buffer', cellText: true, cellDates: true });
            const zip = await JSZip.loadAsync(source);
            const byteBudget = { used: 0 };
            const images = await extractArchiveImages({
                zip,
                names: Object.keys(zip.files).filter(name => name.startsWith('xl/media/')),
                materialRoot,
                byteBudget,
            });
            slides = workbook.SheetNames.map((name, index) => {
                const rows = xlsx.utils.sheet_to_json<Array<string | number | boolean>>(workbook.Sheets[name], { header: 1, raw: false });
                const table = rows.map(row => row.map(cell => String(cell ?? '')));
                return {
                    number: index + 1,
                    text: [name, ...table.map(row => row.join('\t'))],
                    speakerNotes: [],
                    images: index === 0 ? images : [],
                    tables: table.length ? [table] : [],
                    charts: [],
                };
            });
        } else {
            slides = textUnits(
                source
                    .toString('utf8')
                    .split(/\r?\n/)
                    .map(line => line.trim())
                    .filter(Boolean)
            );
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
