// go-bridge(media, B32): the image and presentation routes Go serves
// (server-go/PLAN.md "B32 design" §3–5) keep their heavy work here: plugin
// providers and their image generation, the presentation state store and
// the PowerPoint renderer. Go validates, resolves paths and answers; these
// endpoints only run what Go cannot. Every endpoint answers 200 with an
// explicit shape, so a non-200 always means "bridge failed" to Go.

import path from 'node:path';
import type express from 'express';
import { buildPresentationElementModels } from './presentations/model';
import { renderPresentationPreview } from './presentations/preview';
import { resolvePresentationRenderer } from './presentations/rendererInstall';
import { findPresentationStateByOutputPath, getPresentationStatePath } from './presentations/store';

export type ImagePickerEntry = { value: string; label: string; provider: string };

export interface GoMediaHost {
    /** getImageModels' plugin-provider step (shared with that route). */
    pluginImageModels: () => Promise<ImagePickerEntry[]>;
    /** G46: the boot's plugin activation and provider registrations are over. */
    pluginsSettled?: () => boolean;
    /** providerRegistry.get(id) is set. */
    hasPluginProvider: (providerId: string) => boolean;
    generateImageViaPluginProvider: (providerId: string, modelId: string, prompt: string, refs: string[], aspectRatio?: string) => Promise<string>;
    /** resolvePresentationRenderer's arguments from the process. */
    rendererLocation: () => { resourcesPath: string; devCwd: string | undefined };
}

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));

const asRecord = (v: unknown): Record<string, unknown> => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {});

/** The presentation model getPresentationModel answers, for a resolved path. */
export async function presentationModel(workspaceRoot: string, resolvedPath: string, presentationId: unknown) {
    const spec = await findPresentationStateByOutputPath(workspaceRoot, resolvedPath, presentationId as string | undefined);
    if (!spec) return null;
    return {
        id: spec.id,
        revision: spec.revision,
        title: spec.title,
        layout: spec.layout,
        statePath: path.relative(workspaceRoot, getPresentationStatePath(workspaceRoot, spec.id)),
        slides: spec.slides.map((slide, index) => ({
            id: slide.id,
            index,
            elements: buildPresentationElementModels(slide.elements),
        })),
    };
}

export function registerMediaGoBridge(app: express.Express, authorized: (req: express.Request) => boolean, host: GoMediaHost): void {
    app.post('/__alma_go/image/plugin-models', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        try {
            const settled = host.pluginsSettled?.() ?? false; // G46: before the read
            res.json({ data: await host.pluginImageModels(), settled });
        } catch (error) {
            res.status(500).json({ error: message(error) });
        }
    });

    // generateImageApi after its validation: {found:false} | {result} | {error}.
    app.post('/__alma_go/image/generate', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const { providerId, modelId, prompt, images, aspectRatio } = asRecord(req.body);
        try {
            if (typeof providerId !== 'string' || typeof modelId !== 'string' || typeof prompt !== 'string') {
                return res.status(400).json({ error: 'bad bridge request' });
            }
            if (!host.hasPluginProvider(providerId)) return res.json({ found: false });
            const refs = Array.isArray(images) ? images.filter((s): s is string => typeof s === 'string' && s.startsWith('data:')) : [];
            const dataUrl = await host.generateImageViaPluginProvider(
                providerId,
                modelId,
                prompt,
                refs,
                typeof aspectRatio === 'string' && aspectRatio !== 'auto' ? aspectRatio : undefined
            );
            res.json({ result: { dataUrl } });
        } catch (error) {
            res.json({ error: message(error) });
        }
    });

    // getPresentationModel after its path checks: {presentation} | {error}.
    app.post('/__alma_go/presentations/model', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const { workspaceRoot, resolvedPath, presentationId } = asRecord(req.body);
        if (typeof workspaceRoot !== 'string' || typeof resolvedPath !== 'string') return res.status(400).json({ error: 'bad bridge request' });
        try {
            res.json({ presentation: await presentationModel(workspaceRoot, resolvedPath, presentationId) });
        } catch (error) {
            console.error('Error loading presentation model:', error);
            res.json({ error: message(error) });
        }
    });

    // previewPresentationFile after its path checks: {result} | {error:{name,message}}.
    // Go closes this request when its client hangs up; that aborts the render
    // exactly as the route's own res 'close' handler does.
    app.post('/__alma_go/presentations/preview', async (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const { presentationPath, slideIndex, previewSessionId } = asRecord(req.body);
        if (typeof presentationPath !== 'string') return res.status(400).json({ error: 'bad bridge request' });
        const controller = new AbortController();
        const cancelDisconnectedPreview = () => {
            if (!res.writableEnded) controller.abort();
        };
        try {
            const where = host.rendererLocation();
            const rendererPath = await resolvePresentationRenderer(where.resourcesPath, where.devCwd, { install: false });
            res.once('close', cancelDisconnectedPreview);
            const preview = await renderPresentationPreview({
                presentationPath,
                rendererPath,
                slideIndex: slideIndex as number | undefined,
                supersedeKey: previewSessionId as string | undefined,
                signal: controller.signal,
            }).finally(() => res.off('close', cancelDisconnectedPreview));
            res.json({
                result: {
                    imagePaths: preview.images,
                    slideCount: preview.slideCount,
                    width: preview.width,
                    height: preview.height,
                    cacheHit: preview.cacheHit,
                },
            });
        } catch (error) {
            const name = error instanceof Error ? error.name : '';
            if (name !== 'AbortError') console.error('Error rendering presentation preview:', error);
            if (!res.destroyed && !res.writableEnded) res.json({ error: { name, message: message(error) } });
        }
    });
}
