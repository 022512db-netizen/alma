/**
 * A bot's turn in a Bot Room or Team channel, seen from that bot's side —
 * server-go/internal/threadshttp/turnmsgs.go projectBotPerspective and
 * BotTurnCue, for the turns whose messages this process builds.
 *
 * Without it every peer bot's reply reached the model as the model's own
 * assistant message, and a member's turn ended on the previous speaker's
 * reply: a thinking-mode model takes a request ending on an assistant
 * message as one to continue, and DeepSeek refuses it outright with "The
 * reasoning_text in the thinking mode must be passed back" (Discord:
 * wembyfmvp). The room's prompt rode on the thread's first user message.
 */

export const BOT_TURN_CUE_ID = 'bot-turn-cue';
const DEFAULT_BOT_ID = 'alma';

interface PerspectiveMessage {
    id?: string;
    role: string;
    parts?: ReadonlyArray<unknown>;
    metadata?: unknown;
}

function record(value: unknown): Record<string, unknown> | null {
    return value && typeof value === 'object' && !Array.isArray(value) ? (value as Record<string, unknown>) : null;
}

function textOf(part: unknown): string | undefined {
    const p = record(part);
    return p?.type === 'text' && typeof p.text === 'string' ? p.text : undefined;
}

function str(value: unknown, fallback: string): string {
    return typeof value === 'string' && value ? value : fallback;
}

/** Whether a turn speaks for one bot among others (Go: botPromptOverrides). */
export function isBotPerspectiveTurn(source: string | undefined, roomThreadId: string | undefined): boolean {
    return !!roomThreadId || source === 'bot-room' || source === 'team-bot';
}

/**
 * Rewrites a shared room/group thread from `botId`'s point of view:
 * hidden duplicates dropped, its own replies kept whole, other bots' replies
 * turned into `[Name (@slug)]: …` user messages (text only), and the human's
 * messages tagged `[Owner (User)]: …`.
 */
export function projectBotPerspective<M extends PerspectiveMessage>(messages: M[], botId: string | undefined, ownerName = 'Owner'): M[] {
    const self = botId || DEFAULT_BOT_ID;
    const owner = ownerName.trim() || 'Owner';
    const out: M[] = [];
    for (const m of messages) {
        if (!m) continue;
        const meta = record(m.metadata);
        if (meta?.personalDuplicateOf) continue;
        if (m.role === 'assistant') {
            if (meta?.threadNotice === true) {
                out.push(m);
                continue;
            }
            const author = record(meta?.botAuthor);
            const authorId = str(author?.botId, DEFAULT_BOT_ID);
            if (authorId === self) {
                out.push(m);
                continue;
            }
            const texts = (m.parts ?? []).map(textOf).filter((t): t is string => t !== undefined && t.trim() !== '');
            if (texts.length === 0) continue;
            const name = str(author?.name, 'Alma');
            const slug = str(author?.slug, 'alma');
            out.push({
                ...(m.id !== undefined ? { id: m.id } : {}),
                role: 'user',
                parts: [{ type: 'text', text: `[${name} (@${slug})]: ${texts.join('\n')}` }],
            } as unknown as M);
            continue;
        }
        if (m.role === 'user' && meta?.isCompactionSummary !== true && Array.isArray(m.parts)) {
            const i = m.parts.findIndex(p => record(p)?.type === 'text');
            const text = i >= 0 ? textOf(m.parts[i]) : undefined;
            if (typeof text === 'string' && text !== '' && !text.startsWith('[')) {
                const parts = [...m.parts];
                parts[i] = { type: 'text', text: `[${owner} (User)]: ${text}` };
                out.push({ ...m, parts });
                continue;
            }
        }
        out.push(m);
    }
    return out;
}

/** The room context as a bot turn's own trailing user message, never stored. */
export function botTurnCue(text: string): { id: string; role: 'user'; parts: Array<{ type: 'text'; text: string }> } {
    return { id: BOT_TURN_CUE_ID, role: 'user', parts: [{ type: 'text', text }] };
}

/** Whether the history already ends on a user message. */
export function endsOnUser(messages: ReadonlyArray<{ role: string }>): boolean {
    return messages.length > 0 && messages[messages.length - 1].role === 'user';
}
