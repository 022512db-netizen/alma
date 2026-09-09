import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import JSZip from 'jszip';
import * as XLSX from 'xlsx';
import { afterEach, describe, expect, it } from 'vitest';
import { compilePresentation } from './compiler';
import { extractPresentationMaterial } from './materialExtractor';
import { presentationSchema } from './schema';

const tempDirs: string[] = [];

afterEach(async () => {
    await Promise.all(tempDirs.splice(0).map(dir => fs.rm(dir, { recursive: true, force: true })));
});

describe('presentation material extractor', () => {
    it('extracts source content and reuses the content-addressed cache', async () => {
        const dir = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-presentation-material-'));
        tempDirs.push(dir);
        const sourcePath = path.join(dir, 'source.pptx');
        const imagePath = path.join(dir, 'pixel.png');
        await fs.writeFile(imagePath, Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64'));
        const now = new Date().toISOString();
        const spec = presentationSchema.parse({
            version: 1,
            id: 'source',
            revision: 1,
            title: 'Quarterly source',
            outputPath: sourcePath,
            assetBasePath: dir,
            theme: { name: 'Source', background: 'FFFFFF', foreground: '111111', accent: '276EF1', muted: '777777' },
            story: { audience: 'Board', purpose: 'Review', coreMessage: 'Revenue grew', narrative: ['Results'] },
            design: { visualDirection: 'Editorial', imageDirection: 'Documentary', density: 'balanced' },
            slides: [
                {
                    id: 'results',
                    role: 'data',
                    layoutKey: 'chart-with-takeaway',
                    speakerNotes: 'Source: finance system. Values are audited.',
                    elements: [
                        { id: 'title', type: 'text', text: 'Quarterly results', x: 0.7, y: 0.4, w: 5, h: 0.7, fontSize: 34 },
                        { id: 'photo', type: 'image', path: imagePath, altText: 'Source visual', x: 0.7, y: 1.3, w: 1, h: 1 },
                        {
                            id: 'chart',
                            type: 'chart',
                            chartType: 'column',
                            categories: ['Q1', 'Q2'],
                            series: [{ name: 'Revenue', values: [12.5, 18.75] }],
                            x: 2,
                            y: 1.3,
                            w: 5,
                            h: 3,
                        },
                        {
                            id: 'table',
                            type: 'table',
                            rows: [
                                ['Quarter', 'Revenue'],
                                ['Q2', '18.75'],
                            ],
                            x: 7.5,
                            y: 1.3,
                            w: 4,
                            h: 2,
                        },
                    ],
                },
            ],
            createdAt: now,
            updatedAt: now,
        });
        await compilePresentation(spec);

        const outputRoot = path.join(dir, 'material-cache');
        const first = await extractPresentationMaterial({ filePath: sourcePath, outputRoot });
        expect(first.cacheHit).toBe(false);
        expect(first.manifest.slideCount).toBe(1);
        expect(first.manifest.slides[0].text).toContain('Quarterly results');
        expect(first.manifest.slides[0].speakerNotes.join(' ')).toContain('Values are audited.');
        expect(first.manifest.slides[0].images).toHaveLength(1);
        expect(await fs.stat(first.manifest.slides[0].images[0].extractedPath)).toBeTruthy();
        expect(first.manifest.slides[0].tables).toContainEqual([
            ['Quarter', 'Revenue'],
            ['Q2', '18.75'],
        ]);
        expect(first.manifest.slides[0].charts).toEqual(
            expect.arrayContaining([
                expect.objectContaining({ categories: ['Q1', 'Q2'], series: [expect.objectContaining({ name: 'Revenue', values: [12.5, 18.75] })] }),
            ])
        );

        const second = await extractPresentationMaterial({ filePath: sourcePath, outputRoot });
        expect(second.cacheHit).toBe(true);
        expect(second.manifestPath).toBe(first.manifestPath);
    });

    it('extracts reusable text, tables, and images from DOCX and XLSX material', async () => {
        const dir = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-presentation-office-material-'));
        tempDirs.push(dir);
        const outputRoot = path.join(dir, 'material-cache');
        const pixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=', 'base64');

        const docx = new JSZip();
        docx.file(
            'word/document.xml',
            '<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Market context</w:t></w:r></w:p><w:p><w:r><w:t>Demand grew 18 percent.</w:t></w:r></w:p></w:body></w:document>'
        );
        docx.file('word/media/image1.png', pixel);
        const docxPath = path.join(dir, 'source.docx');
        await fs.writeFile(docxPath, await docx.generateAsync({ type: 'nodebuffer' }));
        const docxResult = await extractPresentationMaterial({ filePath: docxPath, outputRoot });
        expect(docxResult.manifest.slides[0].text).toEqual(['Market context', 'Demand grew 18 percent.']);
        expect(docxResult.manifest.slides[0].images).toHaveLength(1);

        const workbook = XLSX.utils.book_new();
        XLSX.utils.book_append_sheet(
            workbook,
            XLSX.utils.aoa_to_sheet([
                ['Quarter', 'Revenue'],
                ['Q1', 12.5],
            ]),
            'Data'
        );
        const xlsxPath = path.join(dir, 'source.xlsx');
        XLSX.writeFile(workbook, xlsxPath);
        const xlsxResult = await extractPresentationMaterial({ filePath: xlsxPath, outputRoot });
        expect(xlsxResult.manifest.slides[0].text).toEqual(expect.arrayContaining(['Data', 'Quarter\tRevenue', 'Q1\t12.5']));
        expect(xlsxResult.manifest.slides[0].tables[0]).toEqual([
            ['Quarter', 'Revenue'],
            ['Q1', '12.5'],
        ]);
    });
});
