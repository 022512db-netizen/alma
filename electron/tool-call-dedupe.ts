/**
 * Duplicate tool-call ids in one request.
 *
 * Responses-style upstreams reject a prompt that names the same `call_id`
 * twice ("Duplicate 'call_id': call_00_…" — Discord: haohaolalahao, magpie →
 * OpenCode Go). Neither the AI SDK's stream parsers nor `ai` core keep a set
 * of ids already seen, so a proxy that re-emits a finished function call lands
 * two tool-call parts with one id in a step, and the NEXT step of the same
 * turn sends both. The saved message merges parts by id, so the repeat only
 * ever exists inside the live turn — which is why the history-time dedupe in
 * `normalizeMessagesForConversion` never saw it.
 *
 * Both halves live at the model boundary so every caller (first request,
 * in-turn steps, continuations, compaction, subagents, channel bots) is
 * covered without each one remembering to dedupe.
 */

type LoosePart = { type?: unknown; toolCallId?: unknown; toolName?: unknown; input?: unknown };
type LooseMessage = { role?: unknown; content?: unknown };

function callSignature(part: LoosePart): string {
    let input: string;
    try {
        input = typeof part.input === 'string' ? part.input : JSON.stringify(part.input ?? null);
    } catch {
        input = String(part.input);
    }
    return `${String(part.toolName)}\u0000${input}`;
}

/**
 * Make every tool-call id in a prompt unique, keeping each call paired with
 * its result:
 * - an exact repeat (same id, tool and input in the same assistant message)
 *   is a re-emission: the extra call and the extra result for it are dropped;
 * - any other reuse is a genuinely different call: it and its result are
 *   renamed `${id}_dup_N`, results matched to calls in order.
 * Returns the input unchanged (same reference) when no id repeats.
 */
export function dedupeToolCallIds<P extends readonly unknown[]>(prompt: P): P {
    const firstCall = new Map<string, { messageIndex: number; signature: string }>();
    const dropResults = new Map<string, number>();
    const renameResults = new Map<string, string[]>();
    const resultsSeen = new Map<string, number>();
    let dupCounter = 0;
    let changed = false;

    const out: unknown[] = [];
    (prompt as readonly LooseMessage[]).forEach((message, messageIndex) => {
        if (!message || !Array.isArray(message.content) || (message.role !== 'assistant' && message.role !== 'tool')) {
            out.push(message);
            return;
        }
        let messageChanged = false;
        const content: unknown[] = [];
        for (const raw of message.content as LoosePart[]) {
            const id = raw && typeof raw.toolCallId === 'string' ? raw.toolCallId : null;
            if (!id) {
                content.push(raw);
                continue;
            }
            if (raw.type === 'tool-call') {
                const first = firstCall.get(id);
                if (!first) {
                    firstCall.set(id, { messageIndex, signature: callSignature(raw) });
                    content.push(raw);
                    continue;
                }
                messageChanged = true;
                if (first.messageIndex === messageIndex && first.signature === callSignature(raw)) {
                    console.warn(`[ToolCallDedupe] dropped a re-emitted tool call ${id} (${String(raw.toolName)})`);
                    dropResults.set(id, (dropResults.get(id) ?? 0) + 1);
                    continue;
                }
                let renamed: string;
                do {
                    renamed = `${id}_dup_${++dupCounter}`;
                } while (firstCall.has(renamed));
                firstCall.set(renamed, { messageIndex, signature: callSignature(raw) });
                renameResults.set(id, [...(renameResults.get(id) ?? []), renamed]);
                console.warn(`[ToolCallDedupe] renamed a reused tool call id ${id} → ${renamed}`);
                content.push({ ...raw, toolCallId: renamed });
                continue;
            }
            if (raw.type === 'tool-result') {
                const seen = resultsSeen.get(id) ?? 0;
                resultsSeen.set(id, seen + 1);
                // The first result pairs with the first call.
                if (seen === 0) {
                    content.push(raw);
                    continue;
                }
                const drops = dropResults.get(id) ?? 0;
                if (drops > 0) {
                    dropResults.set(id, drops - 1);
                    messageChanged = true;
                    continue;
                }
                const queue = renameResults.get(id);
                const renamed = queue?.shift();
                if (renamed) {
                    messageChanged = true;
                    content.push({ ...raw, toolCallId: renamed });
                    continue;
                }
                // A second result with no second call: nothing it could pair
                // with, and an upstream would reject it as a duplicate too.
                messageChanged = true;
                continue;
            }
            content.push(raw);
        }
        if (!messageChanged) {
            out.push(message);
            return;
        }
        changed = true;
        if (content.length > 0) out.push({ ...message, content });
    });
    return (changed ? out : prompt) as P;
}

type StreamPart = { type?: unknown; id?: unknown; toolCallId?: unknown };

/**
 * Drop a tool call the provider streams a second time within one response, so
 * the tool does not RUN twice (Bash, Write) before the prompt-side pass ever
 * sees the repeat.
 */
export function dedupeToolCallStream<T>(stream: ReadableStream<T>): ReadableStream<T> {
    const calls = new Set<string>();
    const started = new Set<string>();
    const ended = new Set<string>();
    const suppressed = new Set<string>();
    return stream.pipeThrough(
        new TransformStream<T, T>({
            transform(chunk, controller) {
                const part = chunk as StreamPart;
                const inputId = typeof part?.id === 'string' ? part.id : null;
                switch (part?.type) {
                    case 'tool-input-start':
                        if (inputId && started.has(inputId)) {
                            suppressed.add(inputId);
                            return;
                        }
                        if (inputId) started.add(inputId);
                        break;
                    case 'tool-input-delta':
                        if (inputId && (suppressed.has(inputId) || ended.has(inputId))) return;
                        break;
                    case 'tool-input-end':
                        if (inputId && suppressed.has(inputId)) {
                            suppressed.delete(inputId);
                            return;
                        }
                        if (inputId && ended.has(inputId)) return;
                        if (inputId) ended.add(inputId);
                        break;
                    case 'tool-call': {
                        const id = typeof part.toolCallId === 'string' ? part.toolCallId : null;
                        if (id && calls.has(id)) {
                            console.warn(`[ToolCallDedupe] dropped a re-streamed tool call ${id}`);
                            return;
                        }
                        if (id) calls.add(id);
                        break;
                    }
                }
                controller.enqueue(chunk);
            },
        })
    );
}
