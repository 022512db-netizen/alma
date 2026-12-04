import type { LanguageModelV3 } from '@ai-sdk/provider';

/**
 * A model built on its first call, not when it is handed out.
 *
 * An ACP model is an agent session: building one starts the agent for the
 * thread and stops the Go server's agent for it (getAIModel's `acp` case). A
 * turn's prepare built the compaction summary model up front, and with no
 * compaction model of its own that is the chat's ACP provider, so every turn
 * on an ACP thread spawned a Node agent, killed the Go agent holding the
 * conversation, and the Go turn then started a new session and replayed the
 * whole history into it (Discord: watsonldac). Deferred, the agent starts
 * only when a summary is actually made.
 */
export function lazyLanguageModelV3(info: { provider: string; modelId: string }, load: () => Promise<LanguageModelV3>): LanguageModelV3 {
    let pending: Promise<LanguageModelV3> | undefined;
    const get = () =>
        (pending ??= load().catch(error => {
            pending = undefined;
            throw error;
        }));
    // A thenable, so that copying the field (wrapLanguageModel) does not build the model.
    const supportedUrls: PromiseLike<Awaited<LanguageModelV3['supportedUrls']>> = {
        then: (resolve, reject) => get().then(m => m.supportedUrls).then(resolve, reject),
    };
    return {
        specificationVersion: 'v3',
        provider: info.provider,
        modelId: info.modelId,
        supportedUrls,
        doGenerate: async options => (await get()).doGenerate(options),
        doStream: async options => (await get()).doStream(options),
    };
}
