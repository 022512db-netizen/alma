/**
 * go-bridge(telegram, server-go/PLAN.md "B19"): when the Go server says so
 * (ALMA_GO_TELEGRAM_URL), every Bot API request and file download this
 * process composes is sent by Go (POST/GET /__alma_go/telegram-wire), and
 * the bots' getUpdates long polls run there, handing each batch back here
 * in order (/__alma_go/telegram-rt). The bot's brain stays here.
 *
 * Without the gate (or for a URL that is not api.telegram.org) the request
 * goes out from here exactly as before.
 */
import { networkFetch } from '../network';
import { authEndpoint } from '../auth-endpoint';

const TELEGRAM_ORIGIN = 'https://api.telegram.org/';

let goBase = '';
let goSecret = '';

/** Turn the Go wire on (server.ts, when ALMA_GO_TELEGRAM_URL is set). */
export function useGoTelegram(base: string, secret: string): void {
    goBase = base.replace(/\/+$/, '');
    goSecret = secret;
}

export function goTelegramEnabled(): boolean {
    return !!goBase;
}

type Fallback = (url: string, init?: RequestInit) => Promise<Response>;

function inputURL(input: RequestInfo | URL): string | null {
    if (typeof input === 'string') return input;
    if (input instanceof URL) return input.href;
    return null;
}

function nullBodyStatus(status: number): boolean {
    return status === 101 || status === 103 || status === 204 || status === 205 || status === 304;
}

function isConnectRefused(err: unknown): boolean {
    const cause = (err as { cause?: { code?: string } } | null)?.cause;
    return cause?.code === 'ECONNREFUSED';
}

async function viaGo(mode: 'net' | 'bare', url: string, init: RequestInit, fallback: Fallback): Promise<Response> {
    const callerHeaders = [...new Headers(init.headers ?? undefined)];
    const headers: Record<string, string> = {
        'X-Alma-Go-Secret': goSecret,
        'X-Alma-Go-Target': encodeURIComponent(url),
        'X-Alma-Go-Headers': encodeURIComponent(JSON.stringify(callerHeaders)),
        'X-Alma-Go-Mode': mode,
    };
    let res: Response;
    try {
        res = await fetch(`${goBase}/__alma_go/telegram-wire`, {
            method: init.method ?? 'GET',
            headers,
            body: init.body ?? undefined,
            signal: init.signal ?? undefined,
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            ...(init.body instanceof ReadableStream ? ({ duplex: 'half' } as any) : {}),
        });
    } catch (err) {
        // Go never saw the request: send it from here.
        if (!init.signal?.aborted && isConnectRefused(err)) return fallback(authEndpoint(url), init);
        throw err;
    }
    switch (res.headers.get('x-alma-go-wire')) {
        case 'ok': {
            const out = new Headers(res.headers);
            const statusText = decodeURIComponent(out.get('x-alma-go-status-text') ?? '');
            for (const h of ['x-alma-go-wire', 'x-alma-go-status-text', 'content-length']) out.delete(h);
            const body = nullBodyStatus(res.status) ? null : await res.arrayBuffer();
            return new Response(body, { status: res.status, statusText, headers: out });
        }
        case 'error': {
            await res.arrayBuffer().catch(() => {});
            const message = decodeURIComponent(res.headers.get('x-alma-go-error') ?? 'fetch failed');
            throw res.headers.get('x-alma-go-error-kind') === 'type' ? new TypeError(message) : new Error(message);
        }
        case 'defer':
            await res.arrayBuffer().catch(() => {});
            return fallback(authEndpoint(url), init);
    }
    throw new Error(`Go telegram wire: HTTP ${res.status}`);
}

function wired(mode: 'net' | 'bare', fallback: Fallback): typeof fetch {
    return ((input: RequestInfo | URL, init: RequestInit = {}) => {
        const url = inputURL(input);
        if (url === null || !url.startsWith(TELEGRAM_ORIGIN)) return fallback(input as string, init);
        if (!goBase) return fallback(authEndpoint(url), init);
        return viaGo(mode, url, init, fallback);
    }) as typeof fetch;
}

/** networkFetch for the Telegram bot: through Go when it sends Bot API requests. */
export const telegramFetch: typeof fetch = wired('net', (url, init) => networkFetch(url, init));

/** A bare fetch() of a Bot API URL (heartbeat, cron delivery): through Go when it sends them. */
export const telegramBareFetch: typeof fetch = wired('bare', (url, init) => fetch(url, init));

// --- the getUpdates poll ---

/** What the Go poll needs of a bot. */
export interface GoPolledBot {
    /**
     * Takes one getUpdates batch, in order, as pollLoop does; returns the next offset (null: stopped).
     * claimed: the update_ids the Go brain preprocesses itself (offset and seen set only, no
     * handleUpdate); those not seen before are pushed to fresh, for Go to run.
     */
    ingestGoUpdates(updates: unknown[], claimed?: ReadonlySet<number>, fresh?: number[]): number | null;
    /**
     * Go cannot poll for this bot (its network settings): poll from here. state: Go's offset and
     * seen set (oldest first), when Go kept them (server-go/PLAN.md G13d).
     */
    pollFromNode(state?: { offset: unknown; seen: string[] }): void;
}

const polls = new Map<string, GoPolledBot>();
let pollSeq = 0;

async function postNode(body: unknown): Promise<void> {
    const res = await fetch(`${goBase}/__alma_go/telegram-node`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': goSecret },
        body: JSON.stringify(body),
    });
    if (!res.ok) throw new Error(`Go bridge /__alma_go/telegram-node: HTTP ${res.status}`);
    await res.arrayBuffer();
}

/**
 * Start Go's poll for bot from offset; returns its id. brain: the Go brain the bot hands its
 * messages to, whose update preprocessing Go may take over (server-go/PLAN.md "Telegram
 * handleUpdate in Go").
 */
export async function startGoPoll(bot: GoPolledBot, token: string, offset: number, brain?: string, key?: string): Promise<string> {
    const id = `tg-${process.pid}-${++pollSeq}`;
    polls.set(id, bot);
    try {
        // key: the bot's own, across its polls; with it Go keeps the offset and the seen set
        // (unless ALMA_NODE_CHANNEL_TELEGRAM / ALMA_NODE_TG_OFFSET), so a batch with nothing for
        // this process never reaches it.
        const body: Record<string, unknown> = { op: 'start', id, token, offset };
        if (brain) body.brain = brain;
        if (key) body.key = key;
        await postNode(body);
    } catch (err) {
        polls.delete(id);
        throw err;
    }
    return id;
}

/** Stop Go's poll id (its in-flight getUpdates is aborted). */
export async function stopGoPoll(id: string): Promise<void> {
    polls.delete(id);
    await postNode({ op: 'stop', id });
}

/**
 * The answer to Go's /__alma_go/telegram-rt: {op:'updates', id, updates} →
 * {ok, offset} (410 for a bot that stopped); {op:'defer', id} → the bot
 * polls from here.
 */
export function handleGoTelegramRT(body: Record<string, unknown>): { status: number; json: unknown } {
    const bot = typeof body.id === 'string' ? polls.get(body.id) : undefined;
    if (!bot) return { status: 410, json: { error: 'no such bot' } };
    switch (body.op) {
        case 'updates': {
            const updates = Array.isArray(body.updates) ? body.updates : [];
            if (Array.isArray(body.claim)) {
                const claimed = new Set(body.claim.filter((v): v is number => typeof v === 'number'));
                const fresh: number[] = [];
                const offset = bot.ingestGoUpdates(updates, claimed, fresh);
                if (offset === null) return { status: 410, json: { error: 'bot stopped' } };
                return { status: 200, json: { ok: true, offset, go: fresh } };
            }
            const offset = bot.ingestGoUpdates(updates);
            if (offset === null) return { status: 410, json: { error: 'bot stopped' } };
            return { status: 200, json: { ok: true, offset } };
        }
        case 'defer':
            polls.delete(body.id as string);
            bot.pollFromNode(
                Array.isArray(body.seen) ? { offset: body.offset, seen: body.seen.filter((v): v is string => typeof v === 'string') } : undefined
            );
            return { status: 200, json: { ok: true } };
    }
    return { status: 400, json: { error: 'unknown op' } };
}

// --- the bot's brain in Go (server-go/PLAN.md "Channel-bot brains in Go") ---
//
// With ALMA_GO_TELEGRAM_BRAIN=1 (set by Go at startup unless
// ALMA_NODE_TELEGRAM=1), the Go server owns the bot's brain: thread mapping,
// turn start and steer, slash commands, the model picker, the watchdog and
// the replies (server-go/internal/telegrambridge). This process keeps the
// TelegramBot (update preprocessing, media, voice) and answers the brain's
// calls (op 'bridge' on /__alma_go/telegram-rt).

/** What the Go brain calls on a bot. */
export interface GoTelegramBrainHost {
    goBridgeCall(call: string, args: Record<string, unknown>): Promise<unknown>;
}

let brainMode = false;
const brains = new Map<string, GoTelegramBrainHost>();
let brainSeq = 0;

/** Go owns the bot's brain (server.ts, when ALMA_GO_TELEGRAM_BRAIN=1). */
export function useGoTelegramBrain(on: boolean): void {
    brainMode = on;
}

export function goTelegramBrainEnabled(): boolean {
    return brainMode && !!goBase;
}

export function registerGoTelegramBrain(host: GoTelegramBrainHost): string {
    const id = `brain-${++brainSeq}-${Date.now().toString(36)}`;
    brains.set(id, host);
    return id;
}

export function unregisterGoTelegramBrain(id: string): void {
    brains.delete(id);
}

/** One op of the bot to the Go brain (/__alma_go/telegram-brain). */
export async function postGoTelegramBrain(body: Record<string, unknown>): Promise<unknown> {
    const res = await fetch(`${goBase}/__alma_go/telegram-brain`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': goSecret },
        body: JSON.stringify(body),
    });
    const text = await res.text();
    if (!res.ok) throw new Error(`telegram-brain ${String(body.op)}: HTTP ${res.status} ${text.slice(0, 300)}`);
    return text ? JSON.parse(text) : null;
}

let brainFallback: ((id: string) => GoTelegramBrainHost | undefined) | undefined;

/**
 * go-bridge(tg bot, G39): the host for a bot Go runs itself (the poll and the updates in Go), which
 * no registered bridge answers: server.ts gives it a headless MessageBridge, made on the first call.
 */
export function setGoTelegramFallback(fn: ((id: string) => GoTelegramBrainHost | undefined) | undefined): void {
    brainFallback = fn;
}

/** The Go brain's call into a bot (op 'bridge' on /__alma_go/telegram-rt). */
export async function handleGoTelegramBridge(body: Record<string, unknown>): Promise<{ status: number; json: unknown }> {
    const host = typeof body.id === 'string' ? (brains.get(body.id) ?? brainFallback?.(body.id)) : undefined;
    if (!host) return { status: 410, json: { error: 'no such bot' } };
    const args = body.args && typeof body.args === 'object' && !Array.isArray(body.args) ? (body.args as Record<string, unknown>) : {};
    try {
        const result = await host.goBridgeCall(typeof body.call === 'string' ? body.call : '', args);
        return { status: 200, json: { ok: true, result: result ?? null } };
    } catch (error) {
        return { status: 200, json: { ok: false, error: error instanceof Error ? error.message : String(error) } };
    }
}

/** Test hook: forget the gate and the polls. */
export function resetGoTelegramForTest(): void {
    goBase = '';
    goSecret = '';
    polls.clear();
    brainMode = false;
    brains.clear();
    brainFallback = undefined;
}
