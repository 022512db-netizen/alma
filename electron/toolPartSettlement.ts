/**
 * What a tool part becomes when a turn ends while it never reported a result.
 *
 * Three places used to "settle" such a part by marking it output-available with
 * `output: ''`: the end of the ACP stream, the post-generation safety net and the
 * subagent executor. That turned "Alma never received this tool's result" into
 * "this tool ran and printed nothing" — a user looking at eleven Bash calls with
 * empty output cannot tell whether any of them ran. A part with no result is
 * settled as what it is: either the result Alma did receive through a side
 * channel, or an explicit error saying no result was recorded.
 */

export const NO_TOOL_RESULT_RECORDED = 'No result was recorded for this tool call (the turn ended before its output reached Alma).';

type SideChannelResult = { output: unknown; isError: boolean };
type SideChannelEntry = { result: SideChannelResult; seq: number };

// ACP agents (Claude Code, Codex) run their tools themselves and may report the
// result only through a `tool_call_update` session notification, not through the
// stream. That handler writes the result into the stored message, but the stream
// keeps its own copy of every tool part and rewrites the row from it on each
// yield, so the stored result was overwritten by the stream's still-running part
// and the end-of-stream fixup then filled in `''`. The stream reads results from
// here instead, so the one it persists is the one the agent reported.
const MAX_SIDE_CHANNEL_RESULTS = 2_000;
let sideChannelSeq = 0;
const sideChannelResults = new Map<string, SideChannelEntry>();

function baseToolCallId(toolCallId: string): string {
    return toolCallId.replace(/_dup_\d+$/, '');
}

export function getSideChannelSeq(): number {
    return sideChannelSeq;
}

export function recordSideChannelToolResult(toolCallId: string, result: SideChannelResult): void {
    if (!toolCallId) return;
    sideChannelSeq++;
    sideChannelResults.delete(toolCallId);
    sideChannelResults.set(toolCallId, { result, seq: sideChannelSeq });
    while (sideChannelResults.size > MAX_SIDE_CHANNEL_RESULTS) {
        const oldest = sideChannelResults.keys().next().value;
        if (oldest === undefined) break;
        sideChannelResults.delete(oldest);
    }
}

export function deleteSideChannelToolResult(toolCallId: string): void {
    if (!toolCallId) return;
    sideChannelResults.delete(toolCallId);
    const base = baseToolCallId(toolCallId);
    if (base !== toolCallId) {
        sideChannelResults.delete(base);
    }
}

export function getSideChannelToolResult(toolCallId: string, minSeq = 0): SideChannelResult | undefined {
    const exact = sideChannelResults.get(toolCallId);
    if (exact && exact.seq > minSeq) return exact.result;
    const base = baseToolCallId(toolCallId);
    if (base !== toolCallId) {
        const baseEntry = sideChannelResults.get(base);
        if (baseEntry && baseEntry.seq > minSeq) return baseEntry.result;
    }
    return undefined;
}

export function clearSideChannelToolResults(): void {
    sideChannelResults.clear();
}

function isUnfinishedState(state: unknown): boolean {
    return state === 'input-streaming' || state === 'input-available';
}

function hasOutput(output: unknown): boolean {
    return output !== undefined && output !== null && output !== '';
}

/**
 * Settle a tool part whose turn has ended. Parts that already reached a terminal
 * (or approval) state are returned unchanged. An unfinished part takes the
 * side-channel result when one is known, keeps an output it already carries,
 * and otherwise becomes an output-error naming the missing result — never a
 * success with an empty output.
 */
export function settleUnfinishedToolPart<T extends Record<string, unknown>>(part: T, sideChannel?: SideChannelResult): T {
    if (!isUnfinishedState(part.state)) return part;

    if (sideChannel) {
        if (sideChannel.isError) {
            const errorText = typeof sideChannel.output === 'string' && sideChannel.output ? sideChannel.output : 'Tool execution failed';
            return { ...part, state: 'output-error', errorText };
        }
        return { ...part, state: 'output-available', output: sideChannel.output ?? '' };
    }

    if (hasOutput(part.output)) {
        return { ...part, state: 'output-available' };
    }

    const { output: _dropped, ...rest } = part;
    void _dropped;
    return { ...rest, state: 'output-error', errorText: NO_TOOL_RESULT_RECORDED } as unknown as T;
}
