export type ImageGenerationMode = 'sync' | 'async';

export interface AsyncImageResult {
    url?: string;
    b64Json?: string;
    mimeType?: string;
}

interface AsyncImageGenerationOptions {
    baseURL: string;
    apiKey: string;
    body: Record<string, unknown>;
    customHeaders?: Record<string, string>;
    fetch: (input: string, init?: RequestInit) => Promise<Response>;
    signal?: AbortSignal;
    initialDelayMs?: number;
    pollIntervalMs?: number;
    timeoutMs?: number;
    sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
}

type JsonObject = Record<string, unknown>;
type AsyncProtocol = 'modelscope' | 'openai-task';

const SUCCESS_STATES = new Set(['SUCCEED', 'SUCCEEDED', 'SUCCESS', 'COMPLETED', 'COMPLETE', 'DONE']);
const FAILURE_STATES = new Set(['FAILED', 'FAILURE', 'ERROR', 'CANCELLED', 'CANCELED']);

function asObject(value: unknown): JsonObject | undefined {
    return value !== null && typeof value === 'object' && !Array.isArray(value) ? (value as JsonObject) : undefined;
}

function asNonEmptyString(value: unknown): string | undefined {
    return typeof value === 'string' && value.trim() ? value : undefined;
}

function extractCandidate(value: unknown): AsyncImageResult | undefined {
    if (typeof value === 'string' && value.trim()) {
        return { url: value };
    }
    const object = asObject(value);
    if (!object) return undefined;

    const url = asNonEmptyString(object.url) ?? asNonEmptyString(object.image_url);
    if (url) return { url };

    const b64Json = asNonEmptyString(object.b64_json) ?? asNonEmptyString(object.image_base64) ?? asNonEmptyString(object.base64);
    if (b64Json) {
        return {
            b64Json,
            mimeType: asNonEmptyString(object.mime_type) ?? asNonEmptyString(object.media_type) ?? 'image/png',
        };
    }
    return undefined;
}

/** Accept the result envelopes used by ModelScope, ToAPIs, and OpenAI-compatible task APIs. */
export function extractAsyncImageResult(payload: unknown): AsyncImageResult | undefined {
    const root = asObject(payload);
    if (!root) return extractCandidate(payload);

    const direct = extractCandidate(root);
    if (direct) return direct;

    const collections: unknown[] = [root.output_images, root.images, root.data];
    const result = asObject(root.result);
    if (result) collections.push(result.data, result.images, result.output_images);
    const output = asObject(root.output);
    if (output) collections.push(output.data, output.images, output.output_images);

    for (const collection of collections) {
        if (!Array.isArray(collection)) continue;
        for (const item of collection) {
            const candidate = extractCandidate(item);
            if (candidate) return candidate;
        }
    }
    return undefined;
}

function taskStatus(payload: JsonObject): string {
    return String(payload.task_status ?? payload.status ?? '')
        .trim()
        .toUpperCase();
}

function taskError(payload: JsonObject): string {
    const error = asObject(payload.error);
    return (
        asNonEmptyString(error?.message) ??
        asNonEmptyString(error?.detail) ??
        asNonEmptyString(payload.message) ??
        asNonEmptyString(payload.error) ??
        'Image generation task failed'
    );
}

function inferProtocol(baseURL: string, submission: JsonObject): AsyncProtocol {
    if (/modelscope/i.test(baseURL) || asNonEmptyString(submission.task_id)) return 'modelscope';
    return 'openai-task';
}

function taskId(payload: JsonObject): string | undefined {
    return asNonEmptyString(payload.task_id) ?? asNonEmptyString(payload.id);
}

function defaultSleep(ms: number, signal?: AbortSignal): Promise<void> {
    return new Promise((resolve, reject) => {
        if (signal?.aborted) {
            reject(signal.reason ?? new DOMException('Aborted', 'AbortError'));
            return;
        }
        const onAbort = () => {
            clearTimeout(timer);
            reject(signal?.reason ?? new DOMException('Aborted', 'AbortError'));
        };
        const timer = setTimeout(() => {
            signal?.removeEventListener('abort', onAbort);
            resolve();
        }, ms);
        signal?.addEventListener('abort', onAbort, { once: true });
    });
}

async function readJson(response: Response, context: string): Promise<JsonObject> {
    const raw = await response.text();
    if (!response.ok) {
        throw new Error(`${context} failed: ${response.status} ${raw || response.statusText}`);
    }
    try {
        const parsed = JSON.parse(raw) as unknown;
        const object = asObject(parsed);
        if (!object) throw new Error('response is not an object');
        return object;
    } catch (error) {
        throw new Error(`${context} returned invalid JSON: ${error instanceof Error ? error.message : String(error)}`);
    }
}

/**
 * Submit an asynchronous image task and poll it to a terminal state.
 *
 * ModelScope is selected by its base URL or a `task_id` submission response;
 * task-style OpenAI-compatible services such as ToAPIs use `id` and
 * `/images/generations/{id}`. A provider that completes immediately is also
 * accepted, which keeps the switch safe with compatible proxy layers.
 */
export async function generateImageAsynchronously(options: AsyncImageGenerationOptions): Promise<AsyncImageResult> {
    const baseURL = options.baseURL.replace(/\/+$/, '');
    const isModelScope = /modelscope/i.test(baseURL);
    const commonHeaders: Record<string, string> = {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${options.apiKey}`,
        ...options.customHeaders,
        ...(isModelScope
            ? {
                  'X-ModelScope-Async-Mode': 'true',
                  'X-ModelScope-Task-Type': 'image_generation',
              }
            : {}),
    };
    const sleep = options.sleep ?? defaultSleep;
    const initialDelayMs = options.initialDelayMs ?? 2_000;
    const pollIntervalMs = options.pollIntervalMs ?? 3_000;
    const timeoutMs = options.timeoutMs ?? 5 * 60_000;

    const submissionResponse = await options.fetch(`${baseURL}/images/generations`, {
        method: 'POST',
        headers: commonHeaders,
        body: JSON.stringify(options.body),
        signal: options.signal,
    });
    const submission = await readJson(submissionResponse, 'Async image generation submission');
    const immediate = extractAsyncImageResult(submission);
    if (immediate) return immediate;

    const submissionState = taskStatus(submission);
    if (FAILURE_STATES.has(submissionState)) throw new Error(taskError(submission));
    if (SUCCESS_STATES.has(submissionState)) throw new Error('Async image generation completed without an image');

    const id = taskId(submission);
    if (!id) throw new Error('Async image generation response did not include a task ID');
    const protocol = inferProtocol(baseURL, submission);
    const statusURL = protocol === 'modelscope' ? `${baseURL}/tasks/${encodeURIComponent(id)}` : `${baseURL}/images/generations/${encodeURIComponent(id)}`;
    const statusHeaders = protocol === 'modelscope' ? { ...commonHeaders, 'X-ModelScope-Task-Type': 'image_generation' } : commonHeaders;

    const startedAt = Date.now();
    if (initialDelayMs > 0) await sleep(initialDelayMs, options.signal);

    while (Date.now() - startedAt < timeoutMs) {
        const statusResponse = await options.fetch(statusURL, {
            method: 'GET',
            headers: statusHeaders,
            signal: options.signal,
        });
        const payload = await readJson(statusResponse, 'Async image generation status query');
        const state = taskStatus(payload);
        const result = extractAsyncImageResult(payload);
        if (result && (!state || SUCCESS_STATES.has(state))) return result;
        if (FAILURE_STATES.has(state)) throw new Error(taskError(payload));
        if (SUCCESS_STATES.has(state)) throw new Error('Async image generation completed without an image');
        await sleep(pollIntervalMs, options.signal);
    }

    throw new Error(`Async image generation timed out after ${Math.round(timeoutMs / 1000)} seconds`);
}
