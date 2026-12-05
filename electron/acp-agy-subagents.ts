/**
 * Antigravity (`agy acp`) subagents in Alma's chat (Discord: GuanM).
 *
 * agy forwards a subagent's tool calls on the main session, told apart only by
 * their toolCallId: `<conversation-uuid>:<n>`, where a subagent's calls carry
 * its own conversation's uuid. Unfolded, they land in the reply as top-level
 * tool calls and split the text the main agent is streaming at that moment.
 *
 * This folds them the way Claude Code's subagents are folded: each subagent
 * gets one synthetic `Task` tool call, opened at its first call, and its calls
 * are tagged with that Task as their parent, which the stream layer and every
 * client already nest.
 *
 * The Task stays open until the turn ends (the stream layer settles it then),
 * not when the main call that launched it finishes: agy's `invoke_subagent`
 * returns at once and the subagent works on in the background, with the turn
 * held open until it is done. Closing the Task with its launcher left the turn
 * with nothing running, so the stream idle timer ran again and a subagent
 * thinking for a minute between steps timed the turn out — and the cancel
 * stopped the subagent (Discord: GuanM).
 *
 * It also gives agy's tool calls a one-line title: its own `toolSummary` when
 * the call carries one, else the first line of the title, cut short — agy puts
 * a whole multi-line command in the title.
 */

/** The toolCallId prefix of a synthetic subagent Task. */
export const AGY_SUBAGENT_TASK_PREFIX = 'agy-subagent:';

const TITLE_MAX = 80;

type Update = Record<string, unknown> & { sessionUpdate?: string; toolCallId?: string; title?: string; status?: string; rawInput?: unknown };

/** `<prefix>:<rest>` → prefix, '' when the id has none. */
export function agyCallPrefix(toolCallId: string): string {
    const i = toolCallId.indexOf(':');
    return i > 0 && i < toolCallId.length - 1 ? toolCallId.slice(0, i) : '';
}

/** agy sends some argument values JSON-encoded (`"\"Listing files\""`). */
function agyString(v: unknown): string {
    if (typeof v !== 'string') return '';
    if (v.startsWith('"')) {
        try {
            const p = JSON.parse(v);
            if (typeof p === 'string') return p;
        } catch {
            return v.slice(1).replace(/"$/, '');
        }
    }
    return v;
}

/** One line, at most TITLE_MAX characters. */
export function oneLineTitle(text: string): string {
    const line =
        text
            .split('\n')
            .map(l => l.trim())
            .find(l => l) ?? '';
    const more = line !== text.trim();
    if (line.length > TITLE_MAX) return `${line.slice(0, TITLE_MAX - 1).trimEnd()}…`;
    return more ? `${line} …` : line;
}

/** The title an agy tool call should show, or undefined to leave it as is. */
export function agyToolTitle(update: Update): string | undefined {
    const raw = update.rawInput && typeof update.rawInput === 'object' ? (update.rawInput as Record<string, unknown>) : undefined;
    const summary = raw ? agyString(raw.toolSummary).trim() : '';
    if (summary) return oneLineTitle(summary);
    const title = typeof update.title === 'string' ? update.title : '';
    if (!title) return undefined;
    const short = oneLineTitle(title);
    return short !== title ? short : undefined;
}

interface Group {
    id: string;
}

interface SessionState {
    /** The main conversation's prefix ('' when its calls have none). */
    main?: string;
    /** Main tool calls not finished yet, oldest first. */
    open: string[];
    /** Main tool call titles, for the Task's description. */
    titles: Map<string, string>;
    /** The title of the main call that finished last: a background subagent's launcher. */
    lastTitle?: string;
    /** This turn's subagents, by conversation prefix. */
    groups: Map<string, Group>;
}

export interface AgyFoldResult {
    /** The notifications' updates to deliver, in order (the original among them). */
    updates: Update[];
    /** Child call id → its subagent Task's id, to record as the parent. */
    parent?: [string, string];
}

/** Per ACP connection: folds agy's subagent tool calls under synthetic Tasks. */
export class AgySubagentFolder {
    private sessions = new Map<string, SessionState>();
    private turn = 0;

    /**
     * A new prompt: its subagents get Tasks of their own. The last turn's were
     * settled with it, so a subagent still calling now opens a new Task in
     * this turn's reply instead of nesting under one in an earlier message.
     */
    newTurn(): void {
        this.turn++;
        for (const s of this.sessions.values()) s.groups.clear();
    }

    fold(sessionId: string, update: Update): AgyFoldResult {
        const kind = update.sessionUpdate;
        if ((kind !== 'tool_call' && kind !== 'tool_call_update') || typeof update.toolCallId !== 'string' || !update.toolCallId) {
            return { updates: [update] };
        }
        const title = agyToolTitle(update);
        const u: Update = title !== undefined ? { ...update, title } : update;
        const id = update.toolCallId;
        let s = this.sessions.get(sessionId);
        if (!s) {
            if (this.sessions.size > 200) this.sessions.clear();
            s = { open: [], titles: new Map(), groups: new Map() };
            this.sessions.set(sessionId, s);
        }
        const prefix = agyCallPrefix(id);
        // The first tool call of a session is the main agent's (a subagent only
        // exists once a main call launched it); a prefix naming the session is too.
        if (s.main === undefined) s.main = prefix;
        else if (prefix === sessionId && s.main !== prefix) s.main = prefix;
        const finished = u.status === 'completed' || u.status === 'failed';

        if (prefix === s.main || prefix === '' || prefix === sessionId) {
            if (finished) {
                s.open = s.open.filter(x => x !== id);
                const t = s.titles.get(id) ?? (typeof u.title === 'string' && u.title ? u.title : undefined);
                if (t) s.lastTitle = t;
                s.titles.delete(id);
            } else {
                if (!s.open.includes(id)) s.open.push(id);
                if (typeof u.title === 'string' && u.title) s.titles.set(id, u.title);
            }
            return { updates: [u] };
        }

        // A subagent's call.
        let g = s.groups.get(prefix);
        const updates: Update[] = [];
        if (!g) {
            // Its launcher: the main call running now, else the one that just
            // finished (invoke_subagent returns before the subagent's first call).
            const launcher = s.open[s.open.length - 1];
            g = { id: `${AGY_SUBAGENT_TASK_PREFIX}${prefix}${this.turn ? `~${this.turn}` : ''}` };
            s.groups.set(prefix, g);
            const description = (launcher && s.titles.get(launcher)) || s.lastTitle || 'Subagent';
            updates.push({
                sessionUpdate: 'tool_call',
                toolCallId: g.id,
                title: 'Task',
                kind: 'think',
                status: 'in_progress',
                rawInput: { description, subagent_type: 'subagent' },
            });
        }
        updates.push(u);
        return { updates, parent: [id, g.id] };
    }
}
