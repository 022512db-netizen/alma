/**
 * Name-based guesses for "this is an image-generation model". They only exist
 * for providers that don't tell us; a wrong `true` is costly — the model loses
 * its tools, can't be the default, and every chat is sent down the
 * image-generation path.
 *
 * `imagen` must stand as a word of its own (`imagen-4.0-generate-001`,
 * `google/imagen4`): as a bare substring it also matches ids that merely contain
 * those letters (`<team>imagenai/qwen3`), turning a text model into an image one.
 */
export const IMAGEN_MODEL_NAME_RE = /(?<![a-z])imagen(?![a-z])/i;

const IMAGE_ONLY_MODEL_NAME_PATTERNS = ['nano-banana', 'image-generation', 'dall-e', 'stable-diffusion', 'seedream'];

/** An image-only model, which can't hold a text chat (default model, tools). */
export function isImageOnlyModelName(modelId: string): boolean {
    const id = modelId.toLowerCase();
    return IMAGE_ONLY_MODEL_NAME_PATTERNS.some(p => id.includes(p)) || IMAGEN_MODEL_NAME_RE.test(id);
}
