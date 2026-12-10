/**
 * Alma's system prompt, handed to agy the way agy takes one.
 *
 * acp-ai-provider has no system prompt to give an ACP agent: it pastes it into
 * the first prompt of a session as user text ("System: …"). agy then answers as
 * Antigravity, with Alma's instructions quoted to it by the "user", and later
 * turns never see a changed prompt (X: @Xezn_w).
 *
 * `agy acp` takes a client's system prompt as
 * `_meta.antigravity.systemPrompt.append` on session/new and session/resume,
 * appended to its own (initialize advertises it as
 * `agentCapabilities._meta.antigravity.systemPrompt.append: true`; on
 * session/prompt it is ignored). For an agent that advertises it:
 *
 *   - doStream takes the leading system messages out of the prompt, so no
 *     "System:" block goes out, and puts them in the session config's `_meta`,
 *     so a session/new carries them;
 *   - before each session/prompt, a session that holds another append (or
 *     none) gets the current one through session/resume with the same cwd and
 *     mcpServers. agy keeps every append it was given in the conversation, so a
 *     changed prompt goes again only after RESEND_INTERVAL_MS (Alma's system
 *     prompt is the cache-stable part: per-turn context rides on the user
 *     message, which agy gets every turn).
 *
 * An agent without the capability keeps the provider's inline "System:"
 * text; so does a session whose resume failed before it held any append.
 */

export const RESEND_INTERVAL_MS = 15 * 60_000;

const STATE = Symbol.for('alma.acpSystemPromptAppend');
const PATCHED = Symbol.for('alma.acpSystemPromptAppend.connection');

type Rec = Record<string, unknown>;

interface PromptMessage {
    role?: string;
    content?: unknown;
}

interface AcpConnectionLike {
    initialize?: (params: unknown) => Promise<unknown>;
    newSession?: (params: Rec) => Promise<unknown>;
    unstable_resumeSession?: (params: Rec) => Promise<unknown>;
    prompt?: (params: { sessionId?: string | null; prompt?: unknown[]; [key: string]: unknown }) => Promise<unknown>;
}

interface AcpModelLike {
    doStream: (options: { prompt?: unknown; [key: string]: unknown }) => Promise<unknown>;
    connectClient?: () => Promise<void>;
    connection?: AcpConnectionLike | null;
    config?: { session?: Rec };
}

interface SessionState {
    /** session/new's cwd, mcpServers, additionalDirectories and _meta: a resume names them again. */
    params: Rec;
    applied?: { text: string; at: number };
}

interface State {
    /** initialize said the agent takes the append (null: not seen). */
    supported: boolean | null;
    canResume: boolean;
    /** The system prompt of the doStream about to call prompt(). */
    pending: string | null;
    sessions: Map<string, SessionState>;
    /** Sessions that have had a prompt (the provider's inline "System:" goes with the first only). */
    prompted: Set<string>;
    now: () => number;
    resendIntervalMs: number;
    log: (message: string) => void;
}

export interface AgySystemPromptOptions {
    now?: () => number;
    resendIntervalMs?: number;
    log?: (message: string) => void;
}

const isRec = (v: unknown): v is Rec => typeof v === 'object' && v !== null && !Array.isArray(v);

/** initialize's answer offers `_meta.antigravity.systemPrompt.append`. */
export function agentTakesSystemPromptAppend(initResult: unknown): boolean {
    const caps = isRec(initResult) ? initResult.agentCapabilities : undefined;
    const meta = isRec(caps) ? caps._meta : undefined;
    const ag = isRec(meta) ? meta.antigravity : undefined;
    const sp = isRec(ag) ? ag.systemPrompt : undefined;
    return isRec(sp) && sp.append === true;
}

function agentCanResume(initResult: unknown): boolean {
    const caps = isRec(initResult) ? initResult.agentCapabilities : undefined;
    const sc = isRec(caps) ? caps.sessionCapabilities : undefined;
    return isRec(sc) && isRec(sc.resume);
}

/** `_meta` with `antigravity.systemPrompt.append` set to text, its other keys kept. */
export function withSystemPromptAppend(meta: unknown, text: string): Rec {
    const base = isRec(meta) ? meta : {};
    const ag = isRec(base.antigravity) ? base.antigravity : {};
    return { ...base, antigravity: { ...ag, systemPrompt: { append: text } } };
}

function appendOf(meta: unknown): string | undefined {
    const ag = isRec(meta) ? meta.antigravity : undefined;
    const sp = isRec(ag) ? ag.systemPrompt : undefined;
    return isRec(sp) && typeof sp.append === 'string' ? sp.append : undefined;
}

/**
 * The system prompt (the leading system messages, joined) and the prompt
 * without it. A system message further down (a legacy thread's) stays.
 */
export function splitLeadingSystem<T extends PromptMessage>(prompt: readonly T[]): { system: string; rest: T[] } {
    let i = 0;
    const parts: string[] = [];
    while (i < prompt.length && prompt[i]?.role === 'system' && typeof prompt[i].content === 'string') {
        const text = (prompt[i].content as string).trim();
        if (text) parts.push(text);
        i++;
    }
    return { system: parts.join('\n\n'), rest: prompt.slice(i) };
}

function stateOf(model: unknown): State | undefined {
    return (model as { [STATE]?: State } | null)?.[STATE];
}

function patchConnection(connection: AcpConnectionLike, state: State): void {
    const c = connection as AcpConnectionLike & { [PATCHED]?: boolean };
    if (c[PATCHED]) return;
    c[PATCHED] = true;
    if (typeof c.initialize === 'function') {
        const initialize = c.initialize.bind(c);
        c.initialize = async params => {
            const result = await initialize(params);
            state.supported = agentTakesSystemPromptAppend(result);
            state.canResume = agentCanResume(result);
            return result;
        };
    }
    if (typeof c.newSession === 'function') {
        const newSession = c.newSession.bind(c);
        c.newSession = async params => {
            const result = await newSession(params);
            const sessionId = isRec(result) ? result.sessionId : undefined;
            if (typeof sessionId === 'string') {
                const { cwd, mcpServers, additionalDirectories, _meta } = params ?? {};
                const text = appendOf(_meta);
                state.sessions.set(sessionId, {
                    params: { cwd, mcpServers, ...(additionalDirectories ? { additionalDirectories } : {}), ...(_meta ? { _meta } : {}) },
                    ...(text ? { applied: { text, at: state.now() } } : {}),
                });
            }
            return result;
        };
    }
    if (typeof c.prompt === 'function') {
        const prompt = c.prompt.bind(c);
        c.prompt = params => {
            // Taken now: the provider calls prompt() inside its doStream.
            const text = state.pending;
            state.pending = null;
            const sessionId = params?.sessionId;
            if (typeof sessionId !== 'string') return prompt(params);
            const first = !state.prompted.has(sessionId);
            state.prompted.add(sessionId);
            if (!text) return prompt(params);
            // Not handed over: the first prompt carries it inline, as the provider's does.
            return ensureApplied(c, state, sessionId, text).then(held =>
                prompt(held || !first ? params : { ...params, prompt: [{ type: 'text', text: `System: ${text} ` }, ...(params.prompt ?? [])] })
            );
        };
    }
}

/** The session holds an append (true), sending the current one when it should. */
async function ensureApplied(connection: AcpConnectionLike, state: State, sessionId: string, text: string): Promise<boolean> {
    const session = state.sessions.get(sessionId);
    if (!session) return false;
    const applied = session.applied;
    if (applied?.text === text) return true;
    // agy keeps every append it was given: a change waits out the interval.
    if (applied && state.now() - applied.at < state.resendIntervalMs) return true;
    if (!state.canResume || typeof connection.unstable_resumeSession !== 'function') return !!applied;
    const _meta = withSystemPromptAppend(session.params._meta, text);
    try {
        await connection.unstable_resumeSession({ ...session.params, sessionId, _meta });
        session.params = { ...session.params, _meta };
        session.applied = { text, at: state.now() };
        state.log(`[ACP] Handed the system prompt to agy (${text.length} chars, session ${sessionId})`);
        return true;
    } catch (err) {
        state.log(`[ACP] Could not hand the system prompt to agy: ${err instanceof Error ? err.message : String(err)}`);
        return !!applied;
    }
}

/**
 * Give an agy ACP model its system prompt as the `_meta` append (see above).
 * Idempotent. Install it before the first connect: initialize's answer is
 * read as the connection is made.
 */
export function installAgySystemPrompt(model: unknown, options: AgySystemPromptOptions = {}): boolean {
    const m = model as (AcpModelLike & { [STATE]?: State }) | null;
    if (!m || typeof m.doStream !== 'function' || m[STATE]) return !!m?.[STATE];
    const state: State = {
        supported: null,
        canResume: false,
        pending: null,
        sessions: new Map(),
        prompted: new Set(),
        now: options.now ?? Date.now,
        resendIntervalMs: options.resendIntervalMs ?? RESEND_INTERVAL_MS,
        log: options.log ?? (msg => console.log(msg)),
    };
    m[STATE] = state;

    // The provider makes its connection and calls initialize() in one go, so
    // the connection is patched as it is set.
    let connection = m.connection ?? null;
    if (connection) patchConnection(connection, state);
    Object.defineProperty(m, 'connection', {
        configurable: true,
        enumerable: true,
        get: () => connection,
        set: (value: AcpConnectionLike | null) => {
            if (value !== connection) {
                state.supported = null;
                state.canResume = false;
                state.sessions.clear();
                state.prompted.clear();
            }
            connection = value;
            if (value) patchConnection(value, state);
        },
    });

    const doStream = m.doStream.bind(m);
    m.doStream = async options => {
        const prompt = Array.isArray(options?.prompt) ? (options.prompt as PromptMessage[]) : null;
        const { system, rest } = prompt ? splitLeadingSystem(prompt) : { system: '', rest: [] };
        if (!system) return doStream(options);
        if (typeof m.connectClient === 'function') await m.connectClient();
        if (state.supported !== true) return doStream(options);
        if (m.config) m.config.session = { ...m.config.session, _meta: withSystemPromptAppend(m.config.session?._meta, system) };
        state.pending = system;
        try {
            return await doStream({ ...options, prompt: rest });
        } finally {
            state.pending = null;
        }
    };
    return true;
}

/** For tests: what the model knows of a session's append. */
export function appliedSystemPrompt(model: unknown, sessionId: string): string | undefined {
    return stateOf(model)?.sessions.get(sessionId)?.applied?.text;
}
