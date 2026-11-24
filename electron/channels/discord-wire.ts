/**
 * go-bridge(discord, server-go/PLAN.md "B20"): when the Go server says so
 * (ALMA_GO_DISCORD_URL), the discord.js Client's network runs there:
 *
 *  - REST: @discordjs/rest's makeRequest sends every request to
 *    /__alma_go/discord-wire, where Go applies the rate-limit buckets, the
 *    global limit, 429 waits, the per-attempt timeout and the retries, and
 *    answers with the final response (rate-limit headers stripped, so this
 *    side's SequentialHandler never waits a second time). This side runs with
 *    retries 0 and throws HTTPError / DiscordAPIError from that response as
 *    before.
 *  - Gateway: GoShardingStrategy (an IShardingStrategy, like
 *    SimpleShardingStrategy) drives Go's WebSocketShard port over
 *    /__alma_go/discord-node, and re-emits the shard events Go hands back on
 *    /__alma_go/discord-rt on the @discordjs/ws manager, exactly as
 *    SimpleShardingStrategy does ({...payload, shardId}). discord.js's
 *    WebSocketManager, its WebSocketShard objects, caches and actions consume
 *    them unchanged.
 *
 * The bot's brain stays here. Without the gate the Client is untouched (in
 * contract tests its REST goes to the mock through authEndpoint).
 */
/* eslint-disable @typescript-eslint/no-explicit-any */
import { STATUS_CODES } from 'node:http';
import { authEndpoint, authTesting } from '../auth-endpoint';

const DISCORD_API = 'https://discord.com/api/';

/** setTimeout's largest delay: this side's REST timer must never fire first. */
const NEVER_MS = 2 ** 31 - 1;

let goBase = '';
let goSecret = '';
let seq = 0;

/** Turn the Go network on (server.ts, when ALMA_GO_DISCORD_URL is set). */
export function useGoDiscord(base: string, secret: string): void {
    goBase = base.replace(/\/+$/, '');
    goSecret = secret;
}

export function goDiscordEnabled(): boolean {
    return !!goBase;
}

/** What makeRequest resolves to (ResponseLike). */
type MakeRequest = (url: string, init: any) => Promise<any>;

function nullBodyStatus(status: number): boolean {
    return status === 101 || status === 103 || status === 204 || status === 205 || status === 304;
}

function isConnectRefused(err: unknown): boolean {
    const cause = (err as { cause?: { code?: string } } | null)?.cause;
    return cause?.code === 'ECONNREFUSED';
}

/** The caller's headers in their own spelling and order. */
function headerPairs(h: unknown): [string, string][] {
    if (!h) return [];
    if (h instanceof Headers) return [...h];
    if (Array.isArray(h)) return h.map(([k, v]) => [String(k), String(v)]);
    return Object.entries(h as Record<string, unknown>)
        .filter(([, v]) => v !== undefined)
        .map(([k, v]) => [k, String(v)]);
}

/** The body as bytes; a FormData brings its multipart Content-Type. */
async function wireBody(body: unknown): Promise<{ bytes?: ArrayBuffer; contentType?: string }> {
    if (body == null) return {};
    const res = new Response(body as BodyInit);
    const bytes = await res.arrayBuffer();
    return { bytes, contentType: body instanceof FormData ? (res.headers.get('content-type') ?? undefined) : undefined };
}

/** An error as undici would have thrown it. */
function wireError(message: string, kind: string, code: string): Error {
    const err = new Error(message) as Error & { code?: string };
    if (kind === 'abort') err.name = 'AbortError';
    if (code && kind !== 'abort') err.code = code;
    return err;
}

/** makeRequest through Go's REST runtime; fallback sends it from here. */
export function goMakeRequest(restId: string, timeout: number, fallback: MakeRequest): MakeRequest {
    return async (url, init = {}) => {
        if (typeof url !== 'string' || !url.startsWith(DISCORD_API) || !goBase) return fallback(url, init);
        const { bytes, contentType } = await wireBody(init.body);
        const headers: Record<string, string> = {
            'X-Alma-Go-Secret': goSecret,
            'X-Alma-Go-Target': encodeURIComponent(url),
            'X-Alma-Go-Headers': encodeURIComponent(JSON.stringify(headerPairs(init.headers))),
            'X-Alma-Go-Rest': restId,
            'X-Alma-Go-Timeout': String(timeout),
        };
        if (contentType) headers['Content-Type'] = contentType;
        let res: Response;
        try {
            res = await fetch(`${goBase}/__alma_go/discord-wire`, {
                method: init.method ?? 'GET',
                headers,
                body: bytes,
                signal: init.signal ?? undefined,
            });
        } catch (err) {
            // Go never saw the request: send it from here.
            if (!init.signal?.aborted && isConnectRefused(err)) return fallback(url, init);
            throw err;
        }
        switch (res.headers.get('x-alma-go-wire')) {
            case 'ok': {
                const out = new Headers(res.headers);
                const statusText = decodeURIComponent(out.get('x-alma-go-status-text') ?? '') || STATUS_CODES[res.status] || '';
                for (const h of ['x-alma-go-wire', 'x-alma-go-status-text', 'content-length']) out.delete(h);
                const body = nullBodyStatus(res.status) ? null : await res.arrayBuffer();
                return new Response(body, { status: res.status, statusText, headers: out });
            }
            case 'error': {
                await res.arrayBuffer().catch(() => {});
                throw wireError(
                    decodeURIComponent(res.headers.get('x-alma-go-error') ?? 'fetch failed'),
                    res.headers.get('x-alma-go-error-kind') ?? 'net',
                    res.headers.get('x-alma-go-error-code') ?? ''
                );
            }
            case 'defer':
                await res.arrayBuffer().catch(() => {});
                return fallback(url, init);
        }
        throw new Error(`Go discord wire: HTTP ${res.status}`);
    };
}

// --- the gateway ---

async function postNode(body: unknown): Promise<any> {
    const res = await fetch(`${goBase}/__alma_go/discord-node`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': goSecret },
        body: JSON.stringify(body),
    });
    const text = await res.text();
    let json: any = null;
    try {
        json = text ? JSON.parse(text) : null;
    } catch {
        /* not JSON */
    }
    if (!res.ok) {
        const message = json?.error ?? `Go bridge /__alma_go/discord-node: HTTP ${res.status}`;
        throw res.status === 400 && /^Shard \d+ not found$/.test(message) ? new RangeError(message) : new Error(message);
    }
    return json;
}

interface Waiter {
    resolve: () => void;
    reject: (error: unknown) => void;
}

const strategies = new Map<string, GoShardingStrategy>();

/**
 * An @discordjs/ws IShardingStrategy whose shards run in Go. Under the
 * "system" proxy (Go answers {defer}) it hands over to a
 * SimpleShardingStrategy here.
 */
export class GoShardingStrategy {
    readonly id = `dc-${process.pid}-${++seq}`;
    private shardIds: number[] = [];
    private options: any = null;
    private fallback: any = null;
    private waiters = new Map<number, Waiter>();

    constructor(
        private readonly manager: any,
        private readonly djs: any
    ) {}

    async spawn(shardIds: number[]): Promise<void> {
        this.shardIds = [...shardIds];
        this.fallback = null;
        this.options = await this.djs.managerToFetchingStrategyOptions(this.manager);
    }

    async connect(): Promise<void> {
        const o = this.options;
        const sessions: Record<string, unknown> = {};
        for (const shardId of this.shardIds) sessions[shardId] = (await this.manager.options.retrieveSessionInfo(shardId)) ?? null;
        const ready = this.shardIds.map(
            shardId => new Promise<void>((resolve, reject) => this.waiters.set(shardId, { resolve, reject }))
        );
        strategies.set(this.id, this);
        let answer: any;
        try {
            answer = await postNode({
                op: 'start',
                id: this.id,
                token: o.token,
                intents: o.intents,
                largeThreshold: o.largeThreshold ?? null,
                initialPresence: o.initialPresence ?? null,
                identifyProperties: o.identifyProperties,
                version: o.version,
                encoding: o.encoding,
                url: o.gatewayInformation.url,
                shardCount: o.shardCount,
                shardIds: this.shardIds,
                maxConcurrency: o.gatewayInformation.session_start_limit.max_concurrency,
                handshakeTimeout: o.handshakeTimeout ?? null,
                helloTimeout: o.helloTimeout ?? null,
                readyTimeout: o.readyTimeout ?? null,
                sessions,
            });
        } catch (err) {
            strategies.delete(this.id);
            this.waiters.clear();
            throw err;
        }
        if (answer?.defer) {
            strategies.delete(this.id);
            this.waiters.clear();
            this.fallback = new this.djs.SimpleShardingStrategy(this.manager);
            await this.fallback.spawn(this.shardIds);
            return this.fallback.connect();
        }
        try {
            await Promise.all(ready);
        } finally {
            this.waiters.clear();
        }
    }

    async destroy(options: { code?: number; reason?: string } = {}): Promise<void> {
        if (this.fallback) return this.fallback.destroy(options);
        if (!strategies.has(this.id)) return;
        try {
            // Go answers once the shards' last events (their closed) arrived here.
            await postNode({ op: 'destroy', id: this.id, code: options.code, reason: options.reason });
        } finally {
            strategies.delete(this.id);
        }
    }

    async send(shardId: number, payload: unknown): Promise<void> {
        if (this.fallback) return this.fallback.send(shardId, payload);
        await postNode({ op: 'send', id: this.id, shardId, payload });
    }

    async fetchStatus(): Promise<any> {
        if (this.fallback) return this.fallback.fetchStatus();
        const out = new this.djs.Collection();
        if (!strategies.has(this.id)) return out;
        const answer = await postNode({ op: 'status', id: this.id });
        for (const [k, v] of Object.entries(answer?.status ?? {})) out.set(Number(k), v);
        return out;
    }

    /** One shard event from Go, as WebSocketShard would have emitted it. */
    onEvent(ev: Record<string, any>): void {
        const shardId = Number(ev.shardId);
        const emit = (event: string, payload: Record<string, unknown>) => this.manager.emit(event, { ...payload, shardId });
        switch (ev.t) {
            case 'session':
                this.manager.options.updateSessionInfo(shardId, ev.info ?? null);
                return;
            case 'hello':
                emit('hello', {});
                return;
            case 'ready':
                emit('ready', { data: ev.data });
                this.waiters.get(shardId)?.resolve();
                return;
            case 'resumed':
                emit('resumed', {});
                this.waiters.get(shardId)?.resolve();
                return;
            case 'dispatch':
                emit('dispatch', { data: ev.data });
                return;
            case 'heartbeat':
                emit('heartbeat', { ackAt: ev.ackAt, heartbeatAt: ev.heartbeatAt, latency: ev.latency });
                return;
            case 'closed':
                emit('closed', { code: ev.code });
                return;
            case 'error': {
                const error = new Error(String(ev.message ?? 'Unknown gateway error'));
                const waiter = this.waiters.get(shardId);
                emit('error', { error });
                waiter?.reject(error);
                return;
            }
        }
    }
}

/**
 * The answer to Go's /__alma_go/discord-rt: {op:'events', id, events} →
 * {ok} (410 for a strategy that is gone).
 */
export function handleGoDiscordRT(body: Record<string, unknown>): { status: number; json: unknown } {
    const strategy = typeof body.id === 'string' ? strategies.get(body.id) : undefined;
    if (!strategy) return { status: 410, json: { error: 'no such strategy' } };
    if (body.op !== 'events') return { status: 400, json: { error: 'unknown op' } };
    for (const ev of Array.isArray(body.events) ? body.events : []) {
        try {
            strategy.onEvent(ev as Record<string, any>);
        } catch (err) {
            // A listener's throw must not stop the stream.
            console.error('[DiscordBot] gateway event handler failed:', err);
        }
    }
    return { status: 200, json: { ok: true } };
}

/** A per-attempt timeout for a request this side sends itself. */
function withTimeout(init: any, timeout: number): any {
    if (!(timeout > 0) || timeout >= NEVER_MS) return init;
    const t = AbortSignal.timeout(timeout);
    return { ...init, signal: init?.signal ? AbortSignal.any([init.signal, t]) : t };
}

/** The Go REST manager each wired Client's requests go through. */
const wiredRests = new WeakMap<object, { restId: string; timeout: number }>();

/**
 * go-bridge(b91): the REST manager id and per-attempt timeout a Client was
 * wired with (null: its requests do not go through Go), so the
 * /api/discord/* routes Go serves share the bot's rate-limit buckets.
 */
export function goDiscordRestOf(client: object | null | undefined): { restId: string; timeout: number } | null {
    return (client && goBase && wiredRests.get(client)) || null;
}

/**
 * Point a discord.js Client's network at Go (with the gate), or at the
 * contract mock (ALMA_TEST_AUTH_BASE without the gate). Call before login.
 */
export function wireDiscordClient(client: any, djs: any): void {
    const rest = client.rest;
    const base: MakeRequest = (url, init) => djs.DefaultRestOptions.makeRequest(authEndpoint(url), init);
    if (!goBase) {
        if (authTesting()) rest.options.makeRequest = base;
        return;
    }
    const timeout = typeof rest.options.timeout === 'number' ? rest.options.timeout : 15_000;
    const restId = `dc-rest-${process.pid}-${++seq}`;
    wiredRests.set(client, { restId, timeout });
    rest.options.makeRequest = goMakeRequest(restId, timeout, (url, init) => base(url, withTimeout(init, timeout)));
    // Go retries and rate-limits; this side throws from its final answer.
    rest.options.retries = 0;
    rest.options.timeout = NEVER_MS;
    rest.options.globalRequestsPerSecond = Infinity;
    client.options.ws = { ...client.options.ws, buildStrategy: (manager: any) => new GoShardingStrategy(manager, djs) };
}

/** Test hook: forget the gate and the strategies. */
// --- the bot's brain in Go (server-go/PLAN.md "Channel-bot brains in Go") ---
//
// With ALMA_GO_DISCORD_BRAIN=1 (set by Go at startup unless
// ALMA_NODE_DISCORD=1), the Go server owns the bot's brain: thread mapping,
// turn start, slash commands, the watchdog, the typing loop and the replies
// (server-go/internal/discordbridge). This process keeps the DiscordBot
// (gateway, filters, components) and answers the brain's calls (op 'bridge'
// on /__alma_go/discord-rt).

/** What the Go brain calls on a bot. */
export interface GoDiscordBrainHost {
    goBridgeCall(call: string, args: Record<string, unknown>): Promise<unknown>;
}

let brainMode = false;
const brains = new Map<string, GoDiscordBrainHost>();
let brainSeq = 0;

/** Go owns the bot's brain (server.ts, when ALMA_GO_DISCORD_BRAIN=1). */
export function useGoDiscordBrain(on: boolean): void {
    brainMode = on;
}

export function goDiscordBrainEnabled(): boolean {
    return brainMode && !!goBase;
}

export function registerGoDiscordBrain(host: GoDiscordBrainHost): string {
    const id = `brain-${++brainSeq}-${Date.now().toString(36)}`;
    brains.set(id, host);
    return id;
}

export function unregisterGoDiscordBrain(id: string): void {
    brains.delete(id);
}

/** One op of the bot to the Go brain (/__alma_go/discord-brain). */
export async function postGoDiscordBrain(body: Record<string, unknown>): Promise<unknown> {
    const res = await fetch(`${goBase}/__alma_go/discord-brain`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': goSecret },
        body: JSON.stringify(body),
    });
    const text = await res.text();
    if (!res.ok) throw new Error(`discord-brain ${String(body.op)}: HTTP ${res.status} ${text.slice(0, 300)}`);
    return text ? JSON.parse(text) : null;
}

/**
 * G21b: with the whole bot in Go (ALMA_GO_DISCORD_BOT=1) no DiscordBridge
 * registers; the calls Go still makes of Node (the model picker, the reply
 * media, the fallback image) go to a host made on first use (server.ts).
 */
let brainFallback: ((id: string) => GoDiscordBrainHost | undefined) | null = null;

export function setGoDiscordFallback(fn: ((id: string) => GoDiscordBrainHost | undefined) | null): void {
    brainFallback = fn;
}

/** The Go brain's call into a bot (op 'bridge' on /__alma_go/discord-rt). */
export async function handleGoDiscordBridge(body: Record<string, unknown>): Promise<{ status: number; json: unknown }> {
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

export function resetGoDiscordForTest(): void {
    goBase = '';
    goSecret = '';
    strategies.clear();
    brainMode = false;
    brains.clear();
    brainFallback = null;
}
