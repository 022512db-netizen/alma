/**
 * Which backend runs a coder Task that names no model (Settings → Coding Agent).
 *
 * Auto is the built-in agent on the conversation's model. It used to prefer a
 * local Claude Code CLI whenever `claude` was on disk, so installing the CLI
 * (for herdr, say) silently moved every Developer/coder task onto it — and with
 * no Anthropic login or key that run could do nothing (Discord: Lifesign).
 * Claude Code runs only when it is picked explicitly.
 */
export const CODER_AGENT_SELECTION_AUTO = '__auto__';
export const CODER_AGENT_SELECTION_CLAUDE_CODE = '__claude_code__';
export const CODER_AGENT_SELECTION_BUILTIN = '__builtin__';

export type CoderStrategyPick<P> =
    | { kind: 'builtin'; displayName: string; warning?: string }
    | { kind: 'claude-code'; displayName: string; warning?: string }
    | { kind: 'acp'; displayName: string; provider: P; warning?: string };

export function pickCoderStrategy<P extends { type?: string; name: string }>(
    selection: string | undefined,
    env: { claudeCodePath: () => string | null; provider: (id: string) => P | null | undefined }
): CoderStrategyPick<P> {
    const sel = selection || CODER_AGENT_SELECTION_AUTO;
    const builtin = { kind: 'builtin' as const, displayName: 'Built-in agent' };

    if (sel === CODER_AGENT_SELECTION_AUTO || sel === CODER_AGENT_SELECTION_BUILTIN) return builtin;

    if (sel === CODER_AGENT_SELECTION_CLAUDE_CODE) {
        if (env.claudeCodePath()) return { kind: 'claude-code', displayName: 'Claude Code' };
        return { ...builtin, warning: 'Configured Claude Code is unavailable. Falling back to the built-in agent.' };
    }

    const provider = env.provider(sel);
    if (provider?.type === 'acp') return { kind: 'acp', displayName: provider.name, provider };
    return { ...builtin, warning: 'Configured coding agent provider was not found. Falling back to the built-in agent.' };
}
