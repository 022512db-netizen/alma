import type { ModelCapabilities } from './model-capabilities';

// Retained as a compatibility fallback for providers whose catalog does not
// publish output modalities. Prefer the effective imageOutput capability.
const LEGACY_IMAGE_MODEL_NAME_RE = /gpt-image|chatgpt-image|mai-image|dall[\s.-]?e|stable[\s-]?diffusion|\bsdxl\b|\bflux\b|imagen|nano-banana|grok.*imag/i;

export function isImageModelForPicker(modelId: string, capabilities?: Pick<ModelCapabilities, 'imageOutput'>): boolean {
    return capabilities?.imageOutput === true || LEGACY_IMAGE_MODEL_NAME_RE.test(modelId);
}
