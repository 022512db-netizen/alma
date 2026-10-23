/**
 * readUIMessageStream throws ("Received text-delta for missing text part with
 * ID ...") when a delta or end chunk arrives for a text/reasoning part that was
 * never started, or was already closed by its end chunk or a step boundary.
 * Some OpenAI-compatible relays do exactly that — e.g. stream output_text
 * deltas under a function-call item id (`fc_...`) — and one such chunk breaks
 * the whole reply. Repair the sequence instead: open the part on its first
 * orphan delta, and drop end chunks for parts that are not open.
 */
type Chunk = { type: string; id?: string };

const KINDS = ['text', 'reasoning'] as const;

export function repairUIMessageChunks<T extends Chunk>(stream: ReadableStream<T>): ReadableStream<T> {
    const open = { text: new Set<string>(), reasoning: new Set<string>() };

    return stream.pipeThrough(
        new TransformStream<T, T>({
            transform(chunk, controller) {
                if (chunk.type === 'finish-step') {
                    // The SDK forgets every active part at a step boundary.
                    open.text.clear();
                    open.reasoning.clear();
                    controller.enqueue(chunk);
                    return;
                }
                for (const kind of KINDS) {
                    if (!chunk.type.startsWith(`${kind}-`) || typeof chunk.id !== 'string') continue;
                    const ids = open[kind];
                    const phase = chunk.type.slice(kind.length + 1);
                    if (phase === 'start') {
                        ids.add(chunk.id);
                    } else if (phase === 'delta') {
                        if (!ids.has(chunk.id)) {
                            console.warn(`[StreamRepair] ${kind}-delta for unopened part "${chunk.id}" — opening it`);
                            ids.add(chunk.id);
                            controller.enqueue({ type: `${kind}-start`, id: chunk.id } as T);
                        }
                    } else if (phase === 'end') {
                        if (!ids.delete(chunk.id)) {
                            console.warn(`[StreamRepair] dropping ${kind}-end for unopened part "${chunk.id}"`);
                            return;
                        }
                    }
                    break;
                }
                controller.enqueue(chunk);
            },
        })
    );
}
