import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { compilePresentation } from './compiler';
import { presentationSchema } from './schema';
import { inspectPresentationTemplate, presentationTemplateInspectorInternals } from './templateInspector';

const tempDirs: string[] = [];

afterEach(async () => {
    await Promise.all(tempDirs.splice(0).map(dir => fs.rm(dir, { recursive: true, force: true })));
});

describe('presentation template inspector', () => {
    it('extracts theme colors and fonts from OOXML', () => {
        const theme = `
            <a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
              <a:themeElements>
                <a:clrScheme name="Test"><a:dk1><a:sysClr val="windowText" lastClr="112233"/></a:dk1><a:accent1><a:srgbClr val="ABCDEF"/></a:accent1></a:clrScheme>
                <a:fontScheme name="Test"><a:majorFont><a:latin typeface="Aptos Display"/></a:majorFont><a:minorFont><a:latin typeface="Aptos"/></a:minorFont></a:fontScheme>
              </a:themeElements>
            </a:theme>`;
        expect(presentationTemplateInspectorInternals.extractThemeColors(theme)).toEqual({ dk1: '112233', accent1: 'ABCDEF' });
        expect(presentationTemplateInspectorInternals.extractFonts(theme)).toEqual({ headFontFace: 'Aptos Display', bodyFontFace: 'Aptos' });
    });

    it('inspects a generated PPTX as a reusable template', async () => {
        const dir = await fs.mkdtemp(path.join(os.tmpdir(), 'alma-template-'));
        tempDirs.push(dir);
        const outputPath = path.join(dir, 'template.pptx');
        const now = new Date().toISOString();
        const spec = presentationSchema.parse({
            version: 1,
            revision: 1,
            id: 'template',
            title: 'Template',
            outputPath,
            assetBasePath: dir,
            theme: {
                name: 'Signal',
                headFontFace: 'Aptos Display',
                bodyFontFace: 'Aptos',
                background: 'FFFFFF',
                foreground: '111111',
                accent: '276EF1',
                muted: '777777',
            },
            story: { audience: 'Team', purpose: 'Template test', coreMessage: 'Preserve the theme', narrative: ['Cover'] },
            design: { visualDirection: 'Minimal', imageDirection: 'Editorial', density: 'airy', minimumBodyFontSize: 17, minimumTitleFontSize: 32 },
            slides: [
                {
                    id: 'cover',
                    role: 'hero',
                    layoutKey: 'hero',
                    elements: [{ id: 'title', type: 'text', text: 'Template', x: 1, y: 1, w: 6, h: 1, fontSize: 42 }],
                },
            ],
            createdAt: now,
            updatedAt: now,
        });
        await compilePresentation(spec);
        const inspection = await inspectPresentationTemplate(outputPath);
        expect(inspection.slideCount).toBe(1);
        expect(inspection.widthInches).toBeCloseTo(13.333, 2);
        expect(inspection.heightInches).toBeCloseTo(7.5, 2);
        expect(inspection.headFontFace).toBe('Aptos Display');
        expect(inspection.bodyFontFace).toBe('Aptos');
        expect(inspection.layouts.length).toBeGreaterThan(0);
    });
});
