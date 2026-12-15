import type { ModelCapabilities } from './model-capabilities';

// Retained as a compatibility fallback for providers whose catalog does not
// publish output modalities. Prefer the effective imageOutput capability.
const LEGACY_IMAGE_MODEL_NAME_RE =
    /gpt-image|chatgpt-image|mai-image|seedream|dall[\s.-]?e|stable[\s-]?diffusion|\bsdxl\b|\bflux\b|(?<![a-z])imagen(?![a-z])|nano-banana|grok.*imag/i;

export function isImageModelForPicker(modelId: string, capabilities?: Pick<ModelCapabilities, 'imageOutput'>): boolean {
    return capabilities?.imageOutput === true || LEGACY_IMAGE_MODEL_NAME_RE.test(modelId);
}

/**
 * "Auto" preference order for image generation, best first.
 *
 * Matched as a substring against the picker's values, which are
 * `providerId:modelId` everywhere except the Gemini section (plain ids) — so one
 * entry covers `openai:gpt-image-2.5`, `aihubmix:gpt-image-2.5` and
 * `openrouter:openai/gpt-image-2.5` alike. Order the longer id before the one it
 * contains (`gpt-image-2.5` before `gpt-image-2`).
 *
 * This ordering used to live inside getImageModels' Gemini branch, which meant
 * `best` was only ever ranked *among Gemini models*: with a Google provider
 * configured, Auto picked nano-banana even when a stronger model from another
 * provider was enabled, and the settings picker advertised it as "Auto · <that
 * Gemini model>" (alma-releases#65).
 */
export const AUTO_IMAGE_MODEL_PRIORITY = [
    'gpt-image-2.5',
    'gpt-image-2',
    'nano-banana-2',
    'nano-banana-pro',
    'nano-banana',
    'gemini-3-pro-image',
    'gemini-2.5-flash-image',
    'gemini-2.0-flash',
];

/**
 * Resolve "Auto" to a concrete model across every provider's enabled image
 * models. `values` are picker values in display order; anything unranked keeps
 * that order, so a user whose models are all unranked gets the first one rather
 * than nothing.
 */
export function pickAutoImageModel(values: string[]): string | null {
    for (const preferred of AUTO_IMAGE_MODEL_PRIORITY) {
        const match = values.find(value => value.toLowerCase().includes(preferred));
        if (match) return match;
    }
    return values[0] ?? null;
}
