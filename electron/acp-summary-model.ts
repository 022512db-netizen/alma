import type { LanguageModelV3, LanguageModelV3StreamPart } from '@ai-sdk/provider';

/**
 * The summary model of a thread whose summary model is an ACP provider (with
 * no compaction model of its own, the chat's agent): each summariser call runs
 * in an agent session of its own, started for that call and stopped after it.
 *
 * Built for the thread itself, the summary prompt went into the agent session
 * holding the conversation. That session is what was full: a Claude Code chat
 * at 975K of 1M got the transcript to summarise on top of it, the agent could
 * not answer, and the manual compaction failed with "No output generated.
 * Check the stream for errors." (Discord: xiaoyumuxi). Building it also
 * stopped the Go server's agent for the thread. A session of its own starts
 * empty, and starting one per call keeps an earlier summary out of the next.
 */
export const ACP_SUMMARY_SESSION_MARK = '#alma-summary-';

let seq = 0;

/** The session key a summariser call runs under: never a thread id. */
export function acpSummarySessionKey(threadId: string): string {
    seq += 1;
    return `${threadId}${ACP_SUMMARY_SESSION_MARK}${seq}`;
}

export function acpSummaryLanguageModelV3(
    info: { provider: string; modelId: string; threadId: string },
    build: (sessionKey: string) => Promise<LanguageModelV3>,
    dispose: (sessionKey: string) => Promise<void>
): LanguageModelV3 {
    const done = (key: string) => {
        void dispose(key).catch(error => console.warn(`[ACP] Could not stop summary session ${key}:`, error));
    };
    return {
        specificationVersion: 'v3',
        provider: info.provider,
        modelId: info.modelId,
        supportedUrls: {},
        doGenerate: async options => {
            const key = acpSummarySessionKey(info.threadId);
            try {
                return await (await build(key)).doGenerate(options);
            } finally {
                done(key);
            }
        },
        doStream: async options => {
            const key = acpSummarySessionKey(info.threadId);
            let result: Awaited<ReturnType<LanguageModelV3['doStream']>>;
            try {
                result = await (await build(key)).doStream(options);
            } catch (error) {
                done(key);
                throw error;
            }
            let stopped = false;
            const stop = () => {
                if (stopped) return;
                stopped = true;
                done(key);
            };
            // The session ends with the stream: read to the end, failed, or given up.
            const reader = result.stream.getReader();
            const guarded = new ReadableStream<LanguageModelV3StreamPart>({
                async pull(controller) {
                    try {
                        const { done: end, value } = await reader.read();
                        if (end) {
                            stop();
                            controller.close();
                        } else controller.enqueue(value);
                    } catch (error) {
                        stop();
                        controller.error(error);
                    }
                },
                cancel(reason) {
                    stop();
                    return reader.cancel(reason);
                },
            });
            return { ...result, stream: guarded };
        },
    };
}
