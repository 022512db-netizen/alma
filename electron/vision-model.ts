/**
 * Vision-model preprocessing.
 *
 * When the user's main chat model has no vision capability but they have
 * configured a dedicated "vision model" in settings, we run attached images
 * through the vision model first to get a text description, then feed that text
 * to the main model in place of the image. This lets non-vision models still
 * "see" the images the user attaches.
 *
 * Mirrors the tool-model pattern (a secondary, user-configured model). Unlike the
 * tool model there is NO auto-detect: the feature is strictly opt-in. If the
 * main model is explicitly known to be text-only and no vision model is
 * configured, image parts become an honest text notice instead of being sent to
 * an incompatible model.
 */

import crypto from 'node:crypto';
import { ModelMessage, UserContent, LanguageModel, generateText } from 'ai';
import { databaseService } from './database-sqlite';
import { parseModelString } from './model-utils';
import { getAIModelByProviderId } from './ai-model';
import { getModelCapabilitiesWithOverrides, type ModelCapabilities } from './model-capabilities';
import type { StoredModelCapabilities } from './database-schema';
import { replaceImagesWithUnsupportedNotice } from './visionImagePolicy';

// Per-image description cache. The full chat history (including every previously
// attached image) is re-sent on every turn, so without a cache we'd re-describe
// the same images on each generation. Keyed by visionModel + image-content hash.
const descriptionCache = new Map<string, string>();
const MAX_CACHE_ENTRIES = 256;

function cacheGet(key: string): string | undefined {
    const v = descriptionCache.get(key);
    if (v !== undefined) {
        // Refresh LRU position.
        descriptionCache.delete(key);
        descriptionCache.set(key, v);
    }
    return v;
}

function cacheSet(key: string, value: string): void {
    descriptionCache.set(key, value);
    if (descriptionCache.size > MAX_CACHE_ENTRIES) {
        const oldest = descriptionCache.keys().next().value;
        if (oldest !== undefined) descriptionCache.delete(oldest);
    }
}

/**
 * Read the user-configured vision model (format: providerId:modelId), or null if
 * the feature is disabled (master toggle off — the default) or no model is set.
 */
export function getConfiguredVisionModel(): string | null {
    const settings = databaseService.getSettings();
    if (!settings) return null;
    try {
        const parsed = JSON.parse(settings.settingsData);
        const vision = parsed?.visionModel;
        // Master toggle, default off. Capability handling for the main model is
        // separate; this only controls the dedicated fallback model.
        if (!vision?.enabled) return null;
        const model = vision.model;
        return typeof model === 'string' && model.trim() ? model.trim() : null;
    } catch {
        return null;
    }
}

const VISION_SYSTEM_PROMPT = `You are an image-understanding assistant. Describe the given image as completely and objectively as possible, so that someone who cannot see it can fully understand and reason about its content.

Rules:
- Transcribe ALL text in the image VERBATIM (UI labels, code, tables, handwriting, captions). Preserve structure: render tables as tables and code as code blocks.
- Describe layout, charts/diagrams, colors, people, objects, and the overall scene.
- Be factual. Do not speculate beyond what is visible. No preamble or "this image shows" filler — output only the description.
- Respond in the same language as the text in the image; if there is little or no text, respond in English.`;

interface FilePartLike {
    type: 'file';
    mediaType?: string;
    data?: unknown;
    filename?: string;
}

function isImageFilePart(part: unknown): part is FilePartLike {
    if (!part || typeof part !== 'object') return false;
    const p = part as { type?: string; mediaType?: string };
    return p.type === 'file' && typeof p.mediaType === 'string' && p.mediaType.startsWith('image/');
}

function hasAnyImage(messages: ModelMessage[]): boolean {
    for (const m of messages) {
        if (!m || m.role !== 'user' || !Array.isArray(m.content)) continue;
        for (const part of m.content) {
            if (isImageFilePart(part)) return true;
        }
    }
    return false;
}

async function describeImage(visionModel: LanguageModel, dataUrl: string, mediaType: string): Promise<string | null> {
    try {
        const result = await generateText({
            model: visionModel,
            instructions: VISION_SYSTEM_PROMPT,
            messages: [
                {
                    role: 'user',
                    content: [
                        { type: 'text', text: 'Describe this image in full detail. Transcribe any text verbatim.' },
                        { type: 'file', mediaType, data: dataUrl },
                    ],
                },
            ],
        });
        const text = result.text?.trim();
        return text || null;
    } catch (err) {
        console.error('[VisionModel] describeImage failed:', err);
        return null;
    }
}

export interface VisionPreprocessOpts {
    /** Main model id (without provider prefix), e.g. "gpt-4.1-mini". */
    mainModelId: string;
    /** Effective provider/SDK type of the main model, for capability lookup. */
    mainProviderType: string;
    /** Full main model string "providerId:modelId" (used to skip self-reference). */
    mainModelString?: string;
    /**
     * User-set capability overrides for the main model (from
     * provider.availableModels[].capabilityOverrides). MUST be passed so that a
     * user marking their model as vision-capable is respected — otherwise we'd
     * wrongly route a vision-capable model's images through the vision model.
     */
    mainCapabilityOverrides?: StoredModelCapabilities;
    /** Pre-computed auto-detected capabilities for the main model, if available. */
    mainAutoCapabilities?: ModelCapabilities;
}

/**
 * If the main model is known not to see images and a vision model is configured, replace image
 * file parts in user messages with text descriptions produced by the vision
 * model. Returns the (possibly) transformed message array.
 *
 * No-ops cheaply when there are no images or the main model supports vision.
 * Explicitly text-only models never receive raw image parts.
 */
export async function preprocessImagesWithVisionModel(messages: ModelMessage[], opts: VisionPreprocessOpts): Promise<ModelMessage[]> {
    // Fast path: nothing to do if there are no images at all.
    if (!hasAnyImage(messages)) return messages;

    // If the main model can already see, leave images untouched. Resolve with
    // user capability overrides applied — a user who flagged their model as
    // vision-capable must win over the models.dev capability database.
    const mainCaps = await getModelCapabilitiesWithOverrides(opts.mainModelId, opts.mainProviderType, {
        userCapabilities: opts.mainCapabilityOverrides,
        autoCapabilities: opts.mainAutoCapabilities && Object.keys(opts.mainAutoCapabilities).length > 0 ? opts.mainAutoCapabilities : undefined,
        forApiResponse: false,
    });
    // Fail open: only a model KNOWN not to see (vision === false) has its images
    // described by the vision model. One merely not confirmed to see gets the
    // images themselves (most such models do — visionImagePolicy.ts); if it
    // refuses them, the IMAGE_INPUT_REJECTED retry comes back here with
    // vision: false and the vision model takes over.
    if (mainCaps.vision !== false) return messages;

    const visionModelString = getConfiguredVisionModel();
    if (!visionModelString || (opts.mainModelString && visionModelString === opts.mainModelString)) {
        return replaceImagesWithUnsupportedNotice(messages, opts.mainModelId, mainCaps.vision);
    }

    const parsed = parseModelString(visionModelString);
    if (!parsed) return messages;

    const visionModel = await getAIModelByProviderId(parsed.providerId, parsed.modelId, { usage: { purpose: 'vision' } });
    if (!visionModel) {
        console.warn(`[VisionModel] Configured vision model unavailable: ${visionModelString}; leaving images untouched`);
        return messages;
    }

    let imageCount = 0;
    let describedCount = 0;
    const out: ModelMessage[] = [];
    for (const m of messages) {
        if (!m || m.role !== 'user' || !Array.isArray(m.content)) {
            out.push(m);
            continue;
        }
        const newContent: UserContent = [];
        for (const part of m.content) {
            if (!isImageFilePart(part)) {
                newContent.push(part);
                continue;
            }
            imageCount++;
            const data = part.data;
            const dataUrl = typeof data === 'string' ? data : data instanceof URL ? data.href : undefined;
            // Only handle inline base64 data URLs. processFilePartsToText already
            // inlined local gallery-cache files, so anything still non-data here is
            // unreachable by a remote vision provider — leave it as-is.
            if (!dataUrl || !dataUrl.startsWith('data:')) {
                newContent.push(part);
                continue;
            }
            const mediaType = part.mediaType || 'image/png';
            const hash = crypto.createHash('sha256').update(dataUrl).digest('hex');
            const cacheKey = `${visionModelString}:${hash}`;
            let desc = cacheGet(cacheKey);
            if (desc === undefined) {
                const got = await describeImage(visionModel, dataUrl, mediaType);
                if (got) {
                    desc = got;
                    cacheSet(cacheKey, got);
                }
            }
            if (desc) {
                describedCount++;
                const label = part.filename ? `图片「${part.filename}」` : '图片';
                newContent.push({ type: 'text', text: `[${label}内容（由视觉模型 ${parsed.modelId} 识别）：\n${desc}\n]` });
            } else {
                // Description failed — replace with a placeholder rather than send
                // an image to a non-vision model (which would error).
                newContent.push({ type: 'text', text: '[图片无法识别：视觉模型识别失败]' });
            }
        }
        out.push({ ...m, content: newContent });
    }

    if (imageCount > 0) {
        console.log(
            `[VisionModel] Preprocessed ${describedCount}/${imageCount} image(s) via ${visionModelString} for non-vision main model ${opts.mainModelId}`
        );
    }
    return out;
}
