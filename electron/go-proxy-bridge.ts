/**
 * go-bridge(proxy) B36: the Responses / Anthropic proxy routes for the Go
 * server (server-go/PLAN.md "B36 design").
 *
 *   POST /proxy/:providerId/v1/responses, /proxy/:providerId/responses
 *   POST /anthropic-proxy/:providerId/v1/messages
 *
 * Go runs the upstream request and the stream conversion; this process keeps
 * what only it knows: the provider lookup (resolveProxyRoute in server.ts),
 * the zod request schemas, the model capability caps, the OpenAI SDK's request
 * shape (URL, headers, body) and the model API-type cache.
 *
 * `/__alma_go/proxy/prepare` answers
 *   - `reply`: the route's error answer (status + JSON text), Go writes it;
 *   - `node`: Go replays the request to Node's handler (plugin providers, Gemini,
 *     a request this side cannot describe up front);
 *   - `go`: everything Go needs to serve the request itself.
 */
import OpenAI from 'openai';
import {
    buildAnthropicChatPayload,
    buildAnthropicResponsesRequest,
    anthropicMessagesRequestSchema,
    getModelApiType,
    markModelAsChatCompletions,
    markModelAsResponsesApiRequired,
} from './anthropic-api';
import { buildChatCompletionPayload, buildResponseObject, createResponseParamsSchema, RESPONSES_UPSTREAM_TIMEOUT_MS, type ProxyOptions } from './responses-api';

/** resolveProxyRoute's answer: what a proxy route does before its converter runs. */
export type ProxyRouteResolution =
    | { kind: 'reply'; status: number; body: Record<string, unknown> }
    | { kind: 'plugin'; providerId: string }
    | { kind: 'proxy'; options: ProxyOptions; google: boolean };

export type ProxyRoute = 'responses' | 'anthropic';

export interface ProxyBridgeHost {
    resolve(route: ProxyRoute, providerId: string | undefined, authorization: string | undefined, body: unknown): Promise<ProxyRouteResolution>;
}

/** An upstream request exactly as the OpenAI SDK's first attempt sends it. */
export interface UpstreamRequest {
    url: string;
    /** Header pairs in send order (the SDK's Headers object, lowercase names). */
    headers: [string, string][];
    body: string;
    /** The SDK's per-attempt timeout (ms), cleared once the headers arrive. */
    timeoutMs?: number;
    /** The SDK's retry budget (maxRetries). */
    maxRetries?: number;
}

export type ProxyPrepareAnswer =
    | { kind: 'node'; reason: string }
    | { kind: 'reply'; status: number; body: string }
    | {
          kind: 'go';
          route: 'responses';
          stream: boolean;
          responseObject: unknown;
          chat: UpstreamRequest;
      }
    | {
          kind: 'go';
          route: 'anthropic';
          stream: boolean;
          model: string;
          baseUrl: string;
          /** getModelApiType at request time: 'responses' skips the chat attempt. */
          cachedApiType: string | null;
          /** Absent when the model is cached as Responses-only. */
          chat?: UpstreamRequest;
          /** The Responses API request (networkFetch) for a model that is not a chat model. */
          responses: UpstreamRequest;
      };

/** The request `client.chat.completions.create(payload)` sends first (retry count 0). */
export async function sdkChatRequest(options: ProxyOptions, payload: Record<string, unknown>, timeoutMs?: number): Promise<UpstreamRequest> {
    const client = new OpenAI({
        baseURL: options.baseUrl,
        apiKey: options.apiKey,
        ...(timeoutMs !== undefined ? { timeout: timeoutMs } : {}),
        ...(options.headers ? { defaultHeaders: options.headers } : {}),
    });
    const opts: Record<string, unknown> = { method: 'post', path: '/chat/completions', body: payload, stream: payload.stream ?? false };
    // makeRequest's steps up to fetch (prepareOptions, buildRequest, prepareRequest).
    const sdk = client as any;
    await sdk.prepareOptions(opts);
    const { req, url, timeout } = await sdk.buildRequest(opts, { retryCount: 0 });
    await sdk.prepareRequest(req, { url, options: opts });
    const headers: [string, string][] = [];
    (req.headers as Headers).forEach((value, name) => headers.push([name, value]));
    if (typeof req.body !== 'string') throw new Error('unexpected SDK request body');
    return { url, headers, body: req.body, timeoutMs: timeout, maxRetries: client.maxRetries };
}

function asRecord(v: unknown): Record<string, unknown> {
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
}

/** `/__alma_go/proxy/prepare`: the route up to its first upstream request. */
export async function prepareProxyRequest(input: unknown, host: ProxyBridgeHost): Promise<ProxyPrepareAnswer> {
    const req = asRecord(input);
    const route = req.route;
    if (route !== 'responses' && route !== 'anthropic') return { kind: 'node', reason: 'route' };
    const providerId = typeof req.providerId === 'string' && req.providerId ? req.providerId : undefined;
    const authorization = typeof req.authorization === 'string' ? req.authorization : undefined;
    const body = req.body;

    const resolved = await host.resolve(route, providerId, authorization, body);
    if (resolved.kind === 'reply') return { kind: 'reply', status: resolved.status, body: JSON.stringify(resolved.body) };
    if (resolved.kind === 'plugin') return { kind: 'node', reason: 'plugin-provider' };
    if (resolved.google) return { kind: 'node', reason: 'google' };
    const options = resolved.options;
    if (options.useResponsesAPI) return { kind: 'node', reason: 'use-responses-api' };

    if (route === 'responses') {
        const parsed = createResponseParamsSchema.safeParse(body);
        if (!parsed.success) {
            console.error(`[Responses API] Validation failed:`, JSON.stringify(parsed.error.issues, null, 2));
            return { kind: 'reply', status: 400, body: JSON.stringify({ error: { message: 'Invalid request body', details: parsed.error.issues } }) };
        }
        const data = parsed.data;
        try {
            const responseObject = buildResponseObject(data);
            const chat = await sdkChatRequest(options, buildChatCompletionPayload(data) as unknown as Record<string, unknown>, RESPONSES_UPSTREAM_TIMEOUT_MS);
            console.log(`[Responses API] Go serves the request (stream: ${!!data.stream})`);
            return { kind: 'go', route, stream: !!data.stream, responseObject, chat };
        } catch (error) {
            return { kind: 'node', reason: `build: ${error instanceof Error ? error.message : String(error)}` };
        }
    }

    const parsed = anthropicMessagesRequestSchema.safeParse(body);
    if (!parsed.success) {
        console.error(`[Anthropic API] Validation failed:`, JSON.stringify(parsed.error.issues, null, 2));
        return {
            kind: 'reply',
            status: 400,
            body: JSON.stringify({ type: 'error', error: { type: 'invalid_request_error', message: 'Invalid request body', details: parsed.error.issues } }),
        };
    }
    const data = parsed.data;
    const stream = !!data.stream;
    try {
        const cachedApiType = getModelApiType(options.baseUrl, data.model) ?? null;
        if (cachedApiType) console.log(`[Anthropic API] Using cached API type "${cachedApiType}" for model "${data.model}"`);
        const chat =
            cachedApiType === 'responses'
                ? undefined
                : await sdkChatRequest(
                      options,
                      (stream ? await buildAnthropicChatPayload(data, options, true) : await buildAnthropicChatPayload(data, options, false)) as unknown as Record<
                          string,
                          unknown
                      >
                  );
        const r = await buildAnthropicResponsesRequest(data, options, stream);
        const responses: UpstreamRequest = { url: r.url, headers: Object.entries(r.headers), body: JSON.stringify(r.payload) };
        console.log(`[Anthropic API] Go serves the request (stream: ${stream})`);
        return { kind: 'go', route, stream, model: data.model, baseUrl: options.baseUrl, cachedApiType, ...(chat ? { chat } : {}), responses };
    } catch (error) {
        return { kind: 'node', reason: `build: ${error instanceof Error ? error.message : String(error)}` };
    }
}

/** V8's JSON.parse error message for `text` (null when it parses). */
export function jsonParseErrorMessage(text: string): string | null {
    try {
        JSON.parse(text);
        return null;
    } catch (error) {
        return error instanceof Error ? error.message : String(error);
    }
}

/** Record what a request learned about a model (anthropic-api.ts's API-type cache). */
export function markModelApiType(baseUrl: string, model: string, type: string): void {
    if (type === 'chat') markModelAsChatCompletions(baseUrl, model);
    else if (type === 'responses') markModelAsResponsesApiRequired(baseUrl, model);
}

type RouteApp = { post(path: string, handler: (req: any, res: any) => unknown): unknown };

export function registerGoProxyBridge(app: RouteApp, host: ProxyBridgeHost, authorized: (req: any) => boolean): void {
    app.post('/__alma_go/proxy/prepare', async (req: any, res: any) => {
        if (!authorized(req)) return res.status(403).end();
        try {
            res.json(await prepareProxyRequest(req.body, host));
        } catch (error) {
            res.json({ kind: 'node', reason: `prepare: ${error instanceof Error ? error.message : String(error)}` });
        }
    });
    app.post('/__alma_go/proxy/json-error', (req: any, res: any) => {
        if (!authorized(req)) return res.status(403).end();
        const text = typeof req.body?.text === 'string' ? req.body.text : '';
        res.json({ message: jsonParseErrorMessage(text) });
    });
    app.post('/__alma_go/proxy/api-type', (req: any, res: any) => {
        if (!authorized(req)) return res.status(403).end();
        const b = asRecord(req.body);
        if (typeof b.baseUrl === 'string' && typeof b.model === 'string' && typeof b.type === 'string') markModelApiType(b.baseUrl, b.model, b.type);
        res.json({ ok: true });
    });
}
