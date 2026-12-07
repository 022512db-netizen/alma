import { wrapLanguageModel } from 'ai';

type Params = { providerOptions?: Record<string, Record<string, unknown> | undefined> };

/**
 * Tool-model calls (titles, memory query rewrites, skill matching, command
 * risk…) gain nothing from reasoning but pay for it in latency and quota, and
 * DeepSeek behind OpenCode Go thinks at medium unless told otherwise. This
 * sends `thinking: {type: 'disabled'}` under the given providerOptions key
 * unless the caller already chose a `thinking` (Discord: Bmj0yp, #860).
 */
export function withThinkingDisabled<T>(model: T, optionsKey: string): T {
    if (!model || typeof model !== 'object') return model;
    const { specificationVersion } = model as { specificationVersion?: string };
    if (specificationVersion !== 'v3' && specificationVersion !== 'v4') return model;
    const transformParams = async ({ params }: { params: Params }) => addThinkingDisabled(params, optionsKey);
    return wrapLanguageModel({ model: model as never, middleware: { specificationVersion, transformParams } as never }) as unknown as T;
}

export function addThinkingDisabled<P extends Params>(params: P, optionsKey: string): P {
    const own = params.providerOptions?.[optionsKey];
    if (own && own.thinking !== undefined) return params;
    return { ...params, providerOptions: { ...(params.providerOptions || {}), [optionsKey]: { ...(own || {}), thinking: { type: 'disabled' } } } };
}
