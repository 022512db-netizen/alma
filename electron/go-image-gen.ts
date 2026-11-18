/**
 * go-bridge(imagegen): an image generation's provider call (the volcengine,
 * openrouter and gpt-image branches of handleImageGenerationRequest) and
 * the generated image's gallery_cache file run in the Go server
 * (server-go/internal/threadshttp/imagegen.go). Node keeps the prompt and
 * reference extraction, the message row, the broadcasts, and the async,
 * plugin and AI SDK branches. ALMA_NODE_IMAGE_GEN=1 keeps it all here.
 *
 * Wire: POST /__alma_go/image-gen/run answers
 *   {fallback}                    nothing sent; run the branch here
 *   {done, cacheUrl, mediaType}   the image, already in gallery_cache
 *   {done, dataUrl}               the image, for persistUIMessageImages
 *   {error}                       the branch's thrown Error's message
 *   {json}                        an OK response body (base64) to read here
 */
import { Agent } from 'undici';

export type GoImageBranch = 'volcengine' | 'openrouter' | 'openai';

export type GoImageRequest = {
    branch: GoImageBranch;
    modelId: string;
    prompt: string;
    referenceImages: string[];
    rawAspect: unknown;
    imgSize: string;
    baseURL: string | null;
    apiKey: string;
    customHeaders: string | null;
};

export type GoImageResult =
    | { kind: 'done'; cacheUrl: string; mediaType: string }
    | { kind: 'done'; dataUrl: string }
    | { kind: 'error'; message: string }
    | { kind: 'response'; response: Response };

let goServer: { base: string; secret: string } | null = null;
// The call runs as long as the provider takes (a 3 min header timer, then
// the download): no undici header or body timeout on the bridge itself.
let dispatcher: Agent | null = null;

export function useGoImageGen(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

/** null: Go did not take it (nothing was sent); run the branch here. */
export async function generateImageInGo(req: GoImageRequest): Promise<GoImageResult | null> {
    const server = goServer;
    if (!server) return null;
    dispatcher ??= new Agent({ headersTimeout: 0, bodyTimeout: 0 });
    let out: { done?: boolean; cacheUrl?: string; mediaType?: string; dataUrl?: string; error?: string; json?: string; fallback?: string };
    try {
        const res = await fetch(server.base + '/__alma_go/image-gen/run', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
            body: JSON.stringify(req),
            dispatcher,
        } as RequestInit);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        out = (await res.json()) as typeof out;
    } catch (error) {
        console.warn('[GoImageGen] bridge failed, generating here:', error);
        return null;
    }
    if (typeof out.error === 'string') return { kind: 'error', message: out.error };
    if (typeof out.json === 'string') return { kind: 'response', response: new Response(Buffer.from(out.json, 'base64')) };
    if (out.done === true && typeof out.cacheUrl === 'string' && typeof out.mediaType === 'string') {
        return { kind: 'done', cacheUrl: out.cacheUrl, mediaType: out.mediaType };
    }
    if (out.done === true && typeof out.dataUrl === 'string') return { kind: 'done', dataUrl: out.dataUrl };
    if (out.fallback) console.log('[GoImageGen] fallback:', out.fallback);
    return null;
}
