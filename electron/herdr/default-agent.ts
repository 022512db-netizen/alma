/**
 * The agent `alma herdr new` opens when the caller names none: the one the
 * user picked as their coding agent (Settings → `chat.coderAgentProviderId`),
 * so the herdr skill and the coder-agent dropdown never disagree. Claude Code
 * when that setting is unset, is Auto/Claude Code/Built-in, or names an agent
 * herdr can't run.
 */
import type { TaskAgent } from './task';

/** The part of an ACP provider row that says which agent it runs. */
export interface CoderAgentProvider {
    type?: string | null;
    name?: string | null;
    acpCommand?: string | null;
    acpArgs?: string[] | null;
}

const base = (cmd: string) =>
    (cmd.trim().split(/[\\/]/).pop() ?? '')
        .replace(/\.(cmd|exe|ps1)$/i, '')
        .toLowerCase();

/** The herdr agent an ACP command runs (`codex-acp`, `npx -y @zed-industries/codex-acp`, `pi-acp`…), or null. */
export function herdrAgentForAcpCommand(command: string | null | undefined, args: string[] = []): TaskAgent | null {
    const words = [command ?? '', ...args].map(base).filter(Boolean);
    for (const w of words) {
        // `@zed-industries/codex-acp@1.2` → `codex-acp`
        const name = w.replace(/^@[^/]+\//, '').replace(/@[^@]*$/, '');
        if (name === 'codex' || name === 'codex-acp') return 'codex';
        if (name === 'claude' || name === 'claude-code-acp' || name === 'acp-extension-claude' || name === 'claude-agent-acp') return 'claude';
        if (name === 'pi' || name === 'pi-acp') return 'pi';
    }
    return null;
}

/**
 * The default herdr agent for a `chat.coderAgentProviderId` value.
 * `provider` looks up an ACP provider row by id.
 */
export function defaultHerdrAgent(selection: string | null | undefined, provider: (id: string) => CoderAgentProvider | null | undefined): TaskAgent {
    const id = selection?.trim();
    if (!id || id === '__auto__' || id === '__claude_code__' || id === '__builtin__') return 'claude';
    let row: CoderAgentProvider | null | undefined;
    try {
        row = provider(id);
    } catch {
        row = null;
    }
    if (!row || row.type !== 'acp') return 'claude';
    return herdrAgentForAcpCommand(row.acpCommand, row.acpArgs ?? []) ?? 'claude';
}
