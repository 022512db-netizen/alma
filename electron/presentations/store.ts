import fs from 'node:fs/promises';
import path from 'node:path';
import { createHash, randomUUID } from 'node:crypto';
import { presentationSchema, type DesignContract, type PresentationSpec, type PresentationTheme, type SlideSpec, type StoryContract } from './schema';
import { compilePresentationOffMainThread } from './compilerClient';
import { validatePresentation } from './validation';

function statePath(workspaceRoot: string, presentationId: string): string {
    return path.join(workspaceRoot, '.alma', 'presentations', presentationId, 'presentation.json');
}

const presentationLocks = new Map<string, Promise<void>>();

async function withPresentationLock<T>(key: string, operation: () => Promise<T>): Promise<T> {
    const previous = presentationLocks.get(key) ?? Promise.resolve();
    let releaseCurrent: () => void = () => undefined;
    const current = new Promise<void>(resolve => {
        releaseCurrent = resolve;
    });
    const tail = previous.then(() => current);
    presentationLocks.set(key, tail);
    await previous;
    try {
        return await operation();
    } finally {
        releaseCurrent();
        if (presentationLocks.get(key) === tail) presentationLocks.delete(key);
    }
}

async function atomicWriteJson(filePath: string, value: unknown): Promise<void> {
    await fs.mkdir(path.dirname(filePath), { recursive: true });
    const tempPath = `${filePath}.${randomUUID()}.tmp`;
    await fs.writeFile(tempPath, `${JSON.stringify(value, null, 2)}\n`, 'utf8');
    await fs.rename(tempPath, filePath);
}

const SUPPORTED_IMAGE_EXTENSIONS = new Set(['.png', '.jpg', '.jpeg', '.gif', '.svg', '.webp']);

async function importSlideAssets(workspaceRoot: string, presentationId: string, slide: SlideSpec): Promise<SlideSpec> {
    const assetsDir = path.join(path.dirname(statePath(workspaceRoot, presentationId)), 'assets');
    const elements = await Promise.all(
        slide.elements.map(async element => {
            if (element.type !== 'image') return element;
            const sourcePath = path.isAbsolute(element.path) ? element.path : path.resolve(workspaceRoot, element.path);
            const extension = path.extname(sourcePath).toLowerCase();
            if (!SUPPORTED_IMAGE_EXTENSIONS.has(extension)) {
                throw new Error(`Unsupported presentation image format: ${extension || '(none)'}`);
            }
            const data = await fs.readFile(sourcePath);
            const digest = createHash('sha256').update(data).digest('hex');
            const normalizedExtension = extension === '.jpeg' ? '.jpg' : extension;
            const destination = path.join(assetsDir, `${digest}${normalizedExtension}`);
            await fs.mkdir(assetsDir, { recursive: true });
            try {
                await fs.access(destination);
            } catch {
                const temporary = `${destination}.${randomUUID()}.tmp`;
                try {
                    await fs.writeFile(temporary, data);
                    await fs.rename(temporary, destination);
                } finally {
                    await fs.rm(temporary, { force: true }).catch(() => undefined);
                }
            }
            return { ...element, path: path.relative(workspaceRoot, destination) };
        })
    );
    return { ...slide, elements };
}

export async function createPresentationState(input: {
    workspaceRoot: string;
    outputPath: string;
    title: string;
    author?: string;
    company?: string;
    subject?: string;
    layout?: 'wide' | 'standard';
    theme: PresentationTheme;
    story: StoryContract;
    design: DesignContract;
}): Promise<PresentationSpec> {
    const now = new Date().toISOString();
    const presentationId = randomUUID();
    const spec = presentationSchema.parse({
        version: 1,
        revision: 0,
        id: presentationId,
        title: input.title,
        author: input.author,
        company: input.company,
        subject: input.subject,
        layout: input.layout ?? 'wide',
        outputPath: input.outputPath,
        assetBasePath: input.workspaceRoot,
        theme: input.theme,
        story: input.story,
        design: input.design,
        slides: [],
        createdAt: now,
        updatedAt: now,
    });
    await atomicWriteJson(statePath(input.workspaceRoot, presentationId), spec);
    return spec;
}

export async function loadPresentationState(workspaceRoot: string, presentationId: string): Promise<PresentationSpec> {
    const raw = await fs.readFile(statePath(workspaceRoot, presentationId), 'utf8');
    return presentationSchema.parse(JSON.parse(raw));
}

/**
 * Resolve the durable Alma presentation behind a PPTX path. The explicit id is
 * the fast path used while a deck is being generated; the bounded scan keeps
 * Design Mode available after reopening an older generated deck.
 */
export async function findPresentationStateByOutputPath(workspaceRoot: string, outputPath: string, presentationId?: string): Promise<PresentationSpec | null> {
    const resolvedOutput = path.resolve(outputPath);
    const matches = (spec: PresentationSpec) => path.resolve(workspaceRoot, spec.outputPath) === resolvedOutput;

    if (presentationId) {
        try {
            const spec = await loadPresentationState(workspaceRoot, presentationId);
            if (matches(spec)) return spec;
        } catch {
            // Fall through to discovery. A stale UI checkpoint must not make an
            // otherwise valid generated deck lose its edit metadata.
        }
    }

    const root = path.join(workspaceRoot, '.alma', 'presentations');
    let entries: import('node:fs').Dirent[];
    try {
        entries = await fs.readdir(root, { withFileTypes: true });
    } catch {
        return null;
    }
    let latestMatch: PresentationSpec | null = null;
    for (const entry of entries.slice(0, 500)) {
        if (!entry.isDirectory()) continue;
        try {
            const spec = await loadPresentationState(workspaceRoot, entry.name);
            if (!matches(spec)) continue;
            // A model can restart a deck at the same output path, leaving an
            // earlier durable state beside the final one. Directory order is
            // not chronological, so returning the first match can expose only
            // a partial deck and silently disable Design Mode on later slides.
            const specUpdatedAt = Date.parse(spec.updatedAt) || 0;
            const latestUpdatedAt = latestMatch ? Date.parse(latestMatch.updatedAt) || 0 : -1;
            if (
                !latestMatch ||
                specUpdatedAt > latestUpdatedAt ||
                (specUpdatedAt === latestUpdatedAt && spec.revision > latestMatch.revision) ||
                (specUpdatedAt === latestUpdatedAt && spec.revision === latestMatch.revision && spec.slides.length > latestMatch.slides.length)
            ) {
                latestMatch = spec;
            }
        } catch {
            // Ignore malformed or half-written state directories individually.
        }
    }
    return latestMatch;
}

export async function upsertSlide(input: {
    workspaceRoot: string;
    presentationId: string;
    expectedRevision: number;
    slide: SlideSpec;
}): Promise<PresentationSpec> {
    return withPresentationLock(input.presentationId, async () => {
        const current = await loadPresentationState(input.workspaceRoot, input.presentationId);
        if (current.revision !== input.expectedRevision) {
            throw new Error(`Presentation revision conflict: expected ${input.expectedRevision}, current revision is ${current.revision}`);
        }
        const durableSlide = await importSlideAssets(input.workspaceRoot, input.presentationId, input.slide);
        const slideIndex = current.slides.findIndex(slide => slide.id === durableSlide.id);
        const slides = [...current.slides];
        if (slideIndex >= 0) slides[slideIndex] = durableSlide;
        else slides.push(durableSlide);

        const next = presentationSchema.parse({ ...current, revision: current.revision + 1, slides, updatedAt: new Date().toISOString() });
        const validation = validatePresentation(next);
        if (!validation.valid) {
            throw new Error(`Slide rejected: ${validation.errors.map(issue => issue.message).join('; ')}`);
        }

        const outputPath = next.outputPath;
        await fs.mkdir(path.dirname(outputPath), { recursive: true });
        const tempOutput = path.join(path.dirname(outputPath), `.${path.basename(outputPath)}.${randomUUID()}.tmp.pptx`);
        try {
            await compilePresentationOffMainThread(next, tempOutput);
            await fs.rename(tempOutput, outputPath);
            await atomicWriteJson(statePath(input.workspaceRoot, input.presentationId), next);
        } catch (error) {
            await fs.rm(tempOutput, { force: true }).catch(() => undefined);
            throw error;
        }
        return next;
    });
}

export function getPresentationStatePath(workspaceRoot: string, presentationId: string): string {
    return statePath(workspaceRoot, presentationId);
}

export const presentationStoreInternals = { importSlideAssets };
