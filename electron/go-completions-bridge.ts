/**
 * go-bridge(completions) B23: POST /api/chat/completions for the Go server
 * (server-go/PLAN.md "B23 design").
 *
 * The Go server serves the request only when it can answer it byte for byte
 * with no side effect Node would not also have: a database provider of a type
 * whose getAIModel construction Go reproduces, no tools, no Gemini
 * AttemptCompletion injection, text-only messages. For those, Node runs
 * chatCompletions' own message pipeline and hands Go the model messages
 * (`/__alma_go/completions/prepare`). Everything else answers
 * `{kind:'node'}` and Go replays the request to Node's handler unchanged.
 */
import { publicProviderConfig, toWire } from './go-turn-bridge';

/** The provider types Go builds a completions model for (chatCompletions' getAIModel). */
export const GO_COMPLETION_PROVIDER_TYPES: ReadonlySet<string> = new Set(['custom', 'openai', 'anthropic']);

export type CompletionPrepareAnswer =
    | { kind: 'node'; reason: string }
    | {
          kind: 'go';
          stream: boolean;
          providerId: string;
          modelId: string;
          provider: Record<string, unknown> | null;
          modelMessages: unknown;
      };

export interface CompletionPrepareHost {
    parseModelString(model: string): { providerId: string; modelId: string } | null;
    isPluginProvider(providerId: string): boolean;
    /** databaseService.getProviderByIdFromDatabaseOnly. */
    getProvider(providerId: string): Record<string, any> | null | undefined;
    /** Provider-level reasons a Go request would differ (headers shape, no baseURL, proxy port). */
    providerBlocker(provider: Record<string, any>): string | null;
    /** chatCompletions' pipeline: normalize … applyCaching, for a request with no tools. */
    convertMessages(
        messages: unknown[],
        ctx: { providerId: string; modelId: string; providerType: string; providerAvailableModels: unknown[] | undefined }
    ): Promise<unknown[]>;
    warn(message: string): void;
    /** getHostedProviderToolMiddleware's persistImage (persistInlineDataUrlToCache). */
    persistHostedImage(base64: string, mediaType: string): string | undefined;
}

function isRecord(v: unknown): v is Record<string, unknown> {
    return !!v && typeof v === 'object' && !Array.isArray(v);
}

/** UI messages with only text parts: the pipeline's rehydrate / file / vision steps then do nothing. */
export function completionMessagesAreText(messages: unknown[]): boolean {
    for (const m of messages) {
        if (!isRecord(m)) return false;
        if (m.role !== 'user' && m.role !== 'assistant' && m.role !== 'system') return false;
        if (!Array.isArray(m.parts)) return false;
        if ('content' in m && m.content !== undefined && m.content !== '') return false;
        for (const p of m.parts) {
            if (!isRecord(p) || p.type !== 'text' || typeof p.text !== 'string') return false;
        }
    }
    return true;
}

/** Model messages whose content is a string or text parts only. */
export function completionModelMessagesAreText(messages: unknown[]): boolean {
    for (const m of messages) {
        if (!isRecord(m)) return false;
        if (m.role !== 'user' && m.role !== 'assistant' && m.role !== 'system') return false;
        if (typeof m.content === 'string') continue;
        if (!Array.isArray(m.content)) return false;
        for (const p of m.content) {
            if (!isRecord(p) || p.type !== 'text' || typeof p.text !== 'string') return false;
        }
    }
    return true;
}

/** `/__alma_go/completions/prepare`: chatCompletions up to streamText / generateText. */
export async function prepareChatCompletion(body: unknown, host: CompletionPrepareHost): Promise<CompletionPrepareAnswer> {
    const node = (reason: string): CompletionPrepareAnswer => ({ kind: 'node', reason });
    try {
        if (!isRecord(body)) return node('body');
        const { messages, model, stream = true, tools } = body as Record<string, any>;
        // chatCompletions' 400s and 404s: Node answers them itself.
        if (!messages || !Array.isArray(messages)) return node('validation');
        if (!model || typeof model !== 'string') return node('validation');
        const parsed = host.parseModelString(model);
        if (!parsed) return node('validation');
        const { providerId, modelId } = parsed;
        // resolveToolSelection: any requested key (built-in, MCP, plugin) stays in Node.
        if (Array.isArray(tools) && tools.length > 0) return node('tools');
        if (host.isPluginProvider(providerId)) return node('plugin-provider');
        const provider = host.getProvider(providerId);
        if (!provider || !provider.enabled) return node('provider-unavailable');
        if (!GO_COMPLETION_PROVIDER_TYPES.has(provider.type)) return node(`provider-type:${provider.type}`);
        const blocker = host.providerBlocker(provider);
        if (blocker) return node(blocker);
        // The AttemptCompletion injection gives a Gemini model a tool.
        if (modelId.toLowerCase().includes('gemini')) return node('gemini');
        if (!completionMessagesAreText(messages)) return node('non-text');

        // chatCompletions' warning, logged where the request is served.
        const rawModels = (provider.models || []) as any[];
        const enabledModelIds = rawModels.map((m: any) => (typeof m === 'string' ? m : m?.id)).filter(Boolean);
        if (!enabledModelIds.includes(modelId)) {
            host.warn(`[REST] Model "${modelId}" is not in the enabled list for provider "${providerId}". Proceeding anyway.`);
        }
        const converted = await host.convertMessages(messages, {
            providerId,
            modelId,
            providerType: provider.type,
            providerAvailableModels: provider.availableModels,
        });
        if (!completionModelMessagesAreText(converted)) return node('non-text-model-messages');
        return {
            kind: 'go',
            stream: !!stream,
            providerId,
            modelId,
            provider: publicProviderConfig(provider),
            modelMessages: toWire(converted),
        };
    } catch (error) {
        // Node's handler meets the same failure and answers it its own way.
        console.warn('[GoCompletions] prepare failed, the request stays in Node:', error);
        return node('prepare-error');
    }
}

type RouteApp = { post: (path: string, handler: (req: any, res: any) => unknown) => unknown };

/**
 * Mounts `/__alma_go/completions/prepare` and `/__alma_go/completions/persist-image`
 * (a hosted image result of a Go-served completion goes to the gallery cache
 * like a Node one's). `authorized` checks X-Alma-Go-Secret.
 */
export function registerGoCompletionsBridge(app: RouteApp, host: CompletionPrepareHost, authorized: (req: any) => boolean): void {
    app.post('/__alma_go/completions/prepare', async (req: any, res: any) => {
        if (!authorized(req)) return res.status(403).end();
        res.status(200).json(await prepareChatCompletion(req.body, host));
    });
    app.post('/__alma_go/completions/persist-image', (req: any, res: any) => {
        if (!authorized(req)) return res.status(403).end();
        const body = req.body;
        if (!isRecord(body) || typeof body.base64 !== 'string' || typeof body.mediaType !== 'string') {
            return res.status(400).json({ error: 'base64 and mediaType are required' });
        }
        const url = host.persistHostedImage(body.base64, body.mediaType);
        res.status(200).json(url ? { url } : {});
    });
}
