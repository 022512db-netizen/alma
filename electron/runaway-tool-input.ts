/**
 * A tool call whose arguments degenerate into one short unit repeated without
 * end. A model wrote a run_script call whose `code` became "time" over and
 * over: 106 KB of it streamed for fifteen minutes before the connection
 * dropped, and only then did the turn move on (Discord: Been). Nothing that
 * repeats one unit for 16 KB is a script worth waiting for, so the stream is
 * stopped there: the call is left cut off, AutoContinue asks the model to
 * write it again (with the reason), and after MAX_CUT_OFF_CONTINUES the turn
 * stops and says why.
 *
 * Mirrored by server-go/internal/turns/runaway.go.
 */

/** How much of a call's arguments must be one unit, repeated, to stop it. */
export const RUNAWAY_WINDOW = 16 * 1024;
/** The longest unit counted as repeating. */
export const RUNAWAY_MAX_PERIOD = 256;
/** Arguments are checked after about this much more has arrived. */
const CHECK_EVERY = 1024;

/**
 * The unit the last RUNAWAY_WINDOW characters of `text` repeat, or null when
 * they are not one unit over and over (or there are fewer of them).
 */
export function repeatingUnit(text: string): string | null {
    if (text.length < RUNAWAY_WINDOW) return null;
    const s = text.length === RUNAWAY_WINDOW ? text : text.slice(-RUNAWAY_WINDOW);
    outer: for (let p = 1; p <= RUNAWAY_MAX_PERIOD; p++) {
        for (let i = p; i < s.length; i++) {
            if (s.charCodeAt(i) !== s.charCodeAt(i - p)) continue outer;
        }
        return s.slice(-p);
    }
    return null;
}

/**
 * The turn of `unit` that reads as one: where it starts depends on where the
 * window ended ("e tim" of "time time time"), so start it after its space or
 * punctuation ("time ") when it has one.
 */
export function readableUnit(unit: string): string {
    // After whitespace first ("time.sleep(1)\n"), else after punctuation.
    for (const isBreak of [(c: string) => /\s/.test(c), (c: string) => /[\s.,;:!?()[\]{}"'`]/.test(c)]) {
        for (let k = 0; k < unit.length; k++) {
            const turned = unit.slice(k) + unit.slice(0, k);
            if (!isBreak(turned[0]) && isBreak(turned[turned.length - 1])) return turned;
        }
    }
    return unit;
}

/** Calls stopped as runaways, by tool-call id: the unit they repeated. */
const stopped = new Map<string, string>();

/** The unit a call stopped as a runaway repeated (once; null if it wasn't one). */
export function takeRunawayToolInput(toolCallId: string | null | undefined): string | null {
    if (!toolCallId) return null;
    const unit = stopped.get(toolCallId);
    stopped.delete(toolCallId);
    return unit ?? null;
}

/** The unit as a model would read it in a sentence: quoted, short, escapes shown. */
function quoteUnit(unit: string): string {
    const shown = JSON.stringify(unit.length > 40 ? `${unit.slice(0, 40)}…` : unit);
    return shown;
}

/** What AutoContinue tells the model when its call was stopped as a runaway. */
export function runawayNudge(tool: string, unit: string): string {
    return `Your previous ${tool} tool call never ran: its arguments degenerated into ${quoteUnit(unit)} repeated over and over, so Alma stopped it. Write the call again from the start, with the arguments the task actually needs.`;
}

/** The error a turn ends with when its call ran away `times` times in a row. */
export function runawayStopMessage(tool: string, unit: string, times: number): string {
    return `The model's ${tool} call ran away ${times} times in a row: its arguments turned into ${quoteUnit(unit)} repeated over and over, so Alma stopped the call before it ran. Try again, or try another model.`;
}

type StreamPart = { type?: unknown; id?: unknown; delta?: unknown };

/**
 * Pass `stream` through until a tool call's arguments become one unit
 * repeated for RUNAWAY_WINDOW characters; then end it there, cancelling the
 * provider's response, with that call left open (cut off).
 */
export function stopRunawayToolInput<T>(stream: ReadableStream<T>): ReadableStream<T> {
    const inputs = new Map<string, { text: string; unchecked: number }>();
    const reader = stream.getReader();
    return new ReadableStream<T>({
        async pull(controller) {
            const { done, value } = await reader.read();
            if (done) {
                controller.close();
                return;
            }
            const part = value as StreamPart;
            const id = typeof part?.id === 'string' ? part.id : null;
            if (part?.type === 'tool-input-delta' && id && typeof part.delta === 'string') {
                const input = inputs.get(id) ?? { text: '', unchecked: 0 };
                input.text += part.delta;
                if (input.text.length > 2 * RUNAWAY_WINDOW) input.text = input.text.slice(-RUNAWAY_WINDOW);
                input.unchecked += part.delta.length;
                inputs.set(id, input);
                if (input.unchecked >= CHECK_EVERY) {
                    input.unchecked = 0;
                    const repeated = repeatingUnit(input.text);
                    if (repeated) {
                        const unit = readableUnit(repeated);
                        controller.enqueue(value);
                        stopped.set(id, unit);
                        console.warn(
                            `[RunawayToolInput] call ${id}: its arguments repeat ${quoteUnit(unit)} for ${RUNAWAY_WINDOW} characters — stopping the stream`
                        );
                        controller.close();
                        reader.cancel().catch(() => {});
                        return;
                    }
                }
            } else if (part?.type === 'tool-input-end' && id) {
                inputs.delete(id);
            }
            controller.enqueue(value);
        },
        cancel(reason) {
            return reader.cancel(reason);
        },
    });
}
