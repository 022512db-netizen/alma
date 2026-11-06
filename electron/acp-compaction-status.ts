/**
 * Claude Code's ACP adapters (acp-extension-claude, Zed's claude-agent-acp)
 * report the agent's own context compaction as plain assistant text:
 * "Compacting..." when it starts, "\n\nCompacting completed." when it ends,
 * "\n\nCompacting failed: <reason>" when it fails. Alma persisted those as
 * the assistant's reply, so a thread showed Alma's "Context compacted" card
 * with "Compacting... Compacting completed." printed underneath it
 * (Discord: ferock).
 *
 * The start and success lines are status, not content: Alma shows them with
 * its own compacting indicator instead. The failure line stays in the reply —
 * it is the only place the user learns why the agent could not compact.
 */

export type AcpCompactionStatus = { kind: 'started' } | { kind: 'completed' } | { kind: 'failed'; text: string };

const STARTED = 'Compacting...';
const COMPLETED = 'Compacting completed.';
const FAILED = /^Compacting failed(?:[.:]|$)/;

/** The compaction status an ACP `session/update` carries, or null for anything else. */
export function acpCompactionStatus(update: unknown): AcpCompactionStatus | null {
    if (!update || typeof update !== 'object') return null;
    const u = update as { sessionUpdate?: unknown; content?: { type?: unknown; text?: unknown } };
    if (u.sessionUpdate !== 'agent_message_chunk') return null;
    if (u.content?.type !== 'text' || typeof u.content.text !== 'string') return null;
    // The adapter sends each status as one whole chunk; model text that merely
    // mentions compaction arrives in other chunks and never matches exactly.
    const text = u.content.text.trim();
    if (text === STARTED) return { kind: 'started' };
    if (text === COMPLETED) return { kind: 'completed' };
    if (FAILED.test(text)) return { kind: 'failed', text: formatAcpCompactionFailure(text) };
    return null;
}

/**
 * Claude Code reports some compaction failures as a reason code glued to the
 * API error ("too_few_groupsPrompt is too long"), and the adapter prints that
 * verbatim. Split them: "Compacting failed: Prompt is too long (too_few_groups)".
 */
export function formatAcpCompactionFailure(text: string): string {
    const match = /^(Compacting failed:\s*)([a-z0-9]+(?:_[a-z0-9]+)+)(?=[A-Z])(.+)$/s.exec(text.trim());
    if (!match) return text.trim();
    const [, prefix, code, message] = match;
    return `${prefix}${message.trim()} (${code})`;
}

/** Status lines that Alma shows with its own indicator rather than as reply text. */
export function isAcpCompactionStatusOnly(status: AcpCompactionStatus | null): boolean {
    return status?.kind === 'started' || status?.kind === 'completed';
}
