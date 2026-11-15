import fs from 'fs';

/**
 * An agent's turn as its own transcript tells it, for terminals hc reports
 * no status for. hc on Windows never learns which program runs in a shell
 * (herdrdev/herdr-core#70), and an agent without herdr's hooks reports
 * nothing anywhere; the old herdr knew from its hooks either way. Claude
 * Code, Codex and pi write every step of a turn as it happens, and say when
 * the turn ends, which is enough for working and done. Waiting on a person
 * is not written down: that is read off the screen (see `waitsOnPerson`).
 */
export type TurnState = 'working' | 'done' | 'idle';

export interface Turn {
    state: TurnState;
    /** A tool call has been made and its result hasn't come: it runs, or waits to be allowed. */
    toolPending: boolean;
    /**
     * The pending call is a question for the person (Claude Code's
     * AskUserQuestion): the agent waits on them whatever else reports it done.
     */
    asks?: boolean;
    /** When the line that settled it was written (ms), where the transcript says. */
    at?: number;
}

const parse = (line: string): Record<string, unknown> | null => {
    try {
        const j = JSON.parse(line);
        return j && typeof j === 'object' ? (j as Record<string, unknown>) : null;
    } catch {
        return null;
    }
};

type Block = { type?: string; text?: string; name?: string };
const blocks = (content: unknown): Block[] => (Array.isArray(content) ? (content as Block[]) : []);

/**
 * What a person runs in Claude Code without asking Claude (`/model`,
 * `/cost`, `/compact`, a `!` shell command…) is written in the user role as
 * the command and then its output, and no turn follows it.
 */
const LOCAL_OUTPUT = /^<(?:local-command-stdout|local-command-stderr|bash-stdout|bash-stderr)>/;
const LOCAL_COMMAND = /^<(?:command-name|bash-input)>/;

/**
 * Claude Code: a turn ends with `system/turn_duration` (after the stop
 * hooks), or with an answer that ended the turn in versions without it; a
 * person's interruption ends it too. A prompt or a tool's result means
 * Claude is at it. A command the person ran themselves leaves the turn as
 * it was: read as a prompt, `/model` after a turn had it working until the
 * next turn ended (Windows, where this is all Alma has to go on).
 */
export function claudeTurn(lines: string[]): Turn | null {
    // Output of a local command was passed, so its command line is skipped too.
    let local = false;
    // A manual /compact was passed: the conversation before it is not where things stand.
    let ranLocal = false;
    for (let i = lines.length - 1; i >= 0; i--) {
        const j = parse(lines[i]);
        if (!j) continue;
        if (j.isSidechain === true) continue;
        const stamp = typeof j.timestamp === 'string' ? Date.parse(j.timestamp) : NaN;
        const at = Number.isFinite(stamp) ? { at: stamp } : {};
        if (j.type === 'system') {
            if (j.subtype === 'turn_duration' || j.subtype === 'stop_hook_summary') return { state: 'done', toolPending: false, ...at };
            if (j.subtype === 'compact_boundary' && ranLocal) return { state: 'done', toolPending: false, ...at };
            continue;
        }
        const message = (j.message ?? {}) as { role?: string; stop_reason?: string | null; content?: unknown };
        if (j.type === 'user') {
            const content = message.content;
            const text = (
                typeof content === 'string'
                    ? content
                    : blocks(content)
                          .map(b => b.text ?? '')
                          .join('')
            ).trim();
            if (/^\[Request interrupted by user/.test(text)) return { state: 'done', toolPending: false, ...at };
            // Claude's own notes in the user role (command output, caveats,
            // the summary a compaction leaves) aren't a turn starting.
            if (j.isMeta === true || j.isCompactSummary === true) continue;
            if (LOCAL_OUTPUT.test(text)) {
                local = ranLocal = true;
                continue;
            }
            if (local && LOCAL_COMMAND.test(text)) {
                local = false;
                continue;
            }
            return { state: 'working', toolPending: false, ...at };
        }
        if (j.type === 'assistant') {
            const kinds = blocks(message.content).map(b => b.type);
            if (kinds.includes('tool_use')) {
                const asks = blocks(message.content).some(b => b.type === 'tool_use' && b.name === 'AskUserQuestion');
                return { state: 'working', toolPending: true, ...(asks ? { asks } : {}), ...at };
            }
            // Thinking comes before the answer, with the same stop reason.
            if (message.stop_reason === 'end_turn' && kinds.includes('text')) return { state: 'done', toolPending: false, ...at };
            return { state: 'working', toolPending: false, ...at };
        }
    }
    return null;
}

/**
 * Codex: `task_started` and `task_complete` / `turn_aborted` events bracket
 * each turn; a call with no output after it is a tool at work.
 */
export function codexTurn(lines: string[]): Turn | null {
    let newest: string | null = null;
    for (let i = lines.length - 1; i >= 0; i--) {
        const j = parse(lines[i]);
        const type = ((j?.payload ?? {}) as { type?: string }).type ?? '';
        if (j?.type === 'event_msg') {
            if (type === 'task_complete' || type === 'turn_aborted') return { state: 'done', toolPending: false };
            if (type === 'task_started') return { state: 'working', toolPending: /_call$/.test(newest ?? '') };
        } else if (j?.type === 'response_item') newest ??= type;
    }
    return null;
}

/** pi: an assistant message that stopped (not for a tool) ends the turn. */
export function piTurn(lines: string[]): Turn | null {
    for (let i = lines.length - 1; i >= 0; i--) {
        const j = parse(lines[i]);
        if (j?.type !== 'message') continue;
        const m = (j.message ?? {}) as { role?: string; stopReason?: string };
        if (m.role === 'assistant') {
            if (m.stopReason === 'toolUse') return { state: 'working', toolPending: true };
            if (m.stopReason === 'stop' || m.stopReason === 'aborted' || m.stopReason === 'error' || m.stopReason === 'length')
                return { state: 'done', toolPending: false };
            return { state: 'working', toolPending: false };
        }
        if (m.role === 'user' || m.role === 'toolResult') return { state: 'working', toolPending: false };
    }
    return null;
}

export const TURN_READERS: Record<string, (lines: string[]) => Turn | null> = { claude: claudeTurn, codex: codexTurn, pi: piTurn, omp: piTurn };

/** The last whole lines of a file, from its final `bytes`. */
export function tailLines(file: string, bytes = 256 * 1024): string[] {
    let fd: number;
    try {
        fd = fs.openSync(file, 'r');
    } catch {
        return [];
    }
    try {
        const size = fs.fstatSync(fd).size;
        const start = Math.max(0, size - bytes);
        const buf = Buffer.alloc(size - start);
        fs.readSync(fd, buf, 0, buf.length, start);
        const lines = buf.toString('utf8').split('\n');
        // The first is cut short unless the read began at the file's start.
        if (start > 0) lines.shift();
        return lines.filter(l => l.trim());
    } catch {
        return [];
    } finally {
        fs.closeSync(fd);
    }
}

const OPTION = /^\s*(?:[│|]\s*)?(?:[❯›>]\s*)?(\d+)\.\s+(.*?)\s*(?:│.*)?$/;

/**
 * Whether the bottom of a screen asks the person to allow something:
 * Claude's "Do you want to proceed? ❯ 1. Yes … No", Codex's "Would you like
 * to run the following command? › 1. Yes, proceed … No, and tell Codex…".
 */
export function waitsOnPerson(screen: string): boolean {
    const rows = screen
        .split(/\r?\n/)
        .map(l => l.replace(/\s+$/, ''))
        .filter(l => l.trim());
    const bottom = rows.slice(-30);
    const yes = bottom.findIndex(r => {
        const m = OPTION.exec(r);
        return m?.[1] === '1' && /^(Yes|Allow|Approve|Proceed)\b/i.test(m[2]);
    });
    if (yes < 0) return false;
    return bottom.slice(yes + 1).some(r => {
        const m = OPTION.exec(r);
        return !!m && /^(No|Deny|Reject|Cancel)\b/i.test(m[2]);
    });
}
