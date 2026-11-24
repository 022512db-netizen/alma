/**
 * go-bridge(channel brains): a channel bot whose brain runs in the Go server
 * (server-go/PLAN.md "Channel-bot brains in Go").
 *
 * With ALMA_GO_<BOT>_BRAIN=1 (set by Go at startup unless ALMA_NODE_<BOT>=1)
 * the Go server owns the bot's brain: thread mapping, turn start, commands,
 * the watchdog, the typing indicator and the replies
 * (server-go/internal/<bot>bridge). This process keeps the bot's transport
 * and hands each message and command to Go (/__alma_go/<bot>-brain); Go
 * calls back for what needs this process (op 'bridge' on
 * /__alma_go/<bot>-rt, answered by the bot's goBridgeCall).
 */

/** What the Go brain calls on a bot. */
export interface GoBrainHost {
    goBridgeCall(call: string, args: Record<string, unknown>): Promise<unknown>;
}

export interface GoBrainWire {
    /** server.ts at startup: Go's base URL and secret, and whether Go owns the brain. */
    use(base: string, secret: string, on: boolean): void;
    enabled(): boolean;
    register(host: GoBrainHost): string;
    unregister(id: string): void;
    /** One op of the bot to the Go brain (/__alma_go/<bot>-brain). */
    post(body: Record<string, unknown>): Promise<unknown>;
    /** The host for an id no registered bot has (G21a: Go's own bots). */
    setFallback(fn: ((id: string) => GoBrainHost | undefined) | null): void;
    /** The Go brain's call into a bot (op 'bridge' on /__alma_go/<bot>-rt). */
    handle(body: Record<string, unknown>): Promise<{ status: number; json: unknown }>;
    resetForTest(): void;
}

export function createGoBrainWire(name: string): GoBrainWire {
    let goBase = '';
    let goSecret = '';
    let brainMode = false;
    const brains = new Map<string, GoBrainHost>();
    let brainSeq = 0;
    let fallback: ((id: string) => GoBrainHost | undefined) | null = null;
    return {
        use(base, secret, on) {
            goBase = base.replace(/\/+$/, '');
            goSecret = secret;
            brainMode = on;
        },
        enabled() {
            return brainMode && !!goBase;
        },
        register(host) {
            const id = `brain-${++brainSeq}-${Date.now().toString(36)}`;
            brains.set(id, host);
            return id;
        },
        unregister(id) {
            brains.delete(id);
        },
        async post(body) {
            const res = await fetch(`${goBase}/__alma_go/${name}-brain`, {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': goSecret },
                body: JSON.stringify(body),
            });
            const text = await res.text();
            if (!res.ok) throw new Error(`${name}-brain ${String(body.op)}: HTTP ${res.status} ${text.slice(0, 300)}`);
            return text ? JSON.parse(text) : null;
        },
        setFallback(fn) {
            fallback = fn;
        },
        async handle(body) {
            const host = typeof body.id === 'string' ? (brains.get(body.id) ?? fallback?.(body.id)) : undefined;
            if (!host) return { status: 410, json: { error: 'no such bot' } };
            const args = body.args && typeof body.args === 'object' && !Array.isArray(body.args) ? (body.args as Record<string, unknown>) : {};
            try {
                const result = await host.goBridgeCall(typeof body.call === 'string' ? body.call : '', args);
                return { status: 200, json: { ok: true, result: result ?? null } };
            } catch (error) {
                return { status: 200, json: { ok: false, error: error instanceof Error ? error.message : String(error) } };
            }
        },
        resetForTest() {
            goBase = '';
            goSecret = '';
            brainMode = false;
            brains.clear();
            fallback = null;
        },
    };
}

/** The Feishu / Lark bots (feishu-bridge.ts, server-go/internal/feishubridge). */
export const goFeishuBrain = createGoBrainWire('feishu');
/** The WeChat bot (weixin-bridge.ts, server-go/internal/weixinbridge). */
export const goWeixinBrain = createGoBrainWire('weixin');
