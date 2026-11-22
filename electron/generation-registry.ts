/**
 * go-bridge(turns) B24: the server's `activeGenerations` map, reporting its
 * changes.
 *
 * Node's map still holds the AbortController every running turn's tools,
 * bash and subagents listen on, and ~50 places read it. With Go streaming
 * turns (ALMA_GO_TURNS=1) the registry of record is the Go server's
 * (server-go/internal/genreg): thread → {owner node|go, turnId}. This map
 * is its mirror. Each change goes to Go over the /ws/threads bridge socket,
 * in order with the broadcasts, so both sides hold the same keys at every
 * frame boundary (server-go/PLAN.md "B24 design").
 *
 * Without a listener it is an ordinary Map.
 */
export type GenerationChange = { action: 'set'; threadId: string; gid?: number } | { action: 'delete'; threadId: string } | { action: 'clear' };

let nextGid = 0;
const gids = new WeakMap<object, number>();

/**
 * B28: a generation's id — one per controller object, so Go's mirror can tell
 * a thread's newer generation from the one a reader holds (0 for a primitive).
 */
export function generationId(value: unknown): number {
    if (!value || (typeof value !== 'object' && typeof value !== 'function')) return 0;
    let gid = gids.get(value as object);
    if (gid === undefined) {
        gid = ++nextGid;
        gids.set(value as object, gid);
    }
    return gid;
}

/**
 * Lifecycle endgame F1: the ids the Go server mints for a Go turn's generation
 * (server-go/internal/genreg/create.go GoGidBase) start above 2^40 — far
 * above this file's own counter, and below 2^53.
 */
export const GO_GID_BASE = 2 ** 40;

/** F1: whether gid is one the Go server minted. */
export function isGoGid(gid: unknown): gid is number {
    return typeof gid === 'number' && Number.isSafeInteger(gid) && gid > GO_GID_BASE;
}

const assignedGoGids = new Set<number>();
const MAX_ASSIGNED_GO_GIDS = 4096;

/**
 * F1: give a new controller the generation id Go reserved for it, before it
 * is set in activeGenerations (whose change then carries Go's id). false — and
 * the controller keeps a Node id — when the id is not Go's, the controller
 * already has an id, or the id was given to another controller already.
 */
export function assignGenerationId(value: object, gid: unknown): boolean {
    if (!isGoGid(gid) || gids.has(value) || assignedGoGids.has(gid)) return false;
    gids.set(value, gid);
    assignedGoGids.add(gid);
    if (assignedGoGids.size > MAX_ASSIGNED_GO_GIDS) {
        const oldest = assignedGoGids.values().next().value;
        if (oldest !== undefined) assignedGoGids.delete(oldest);
    }
    return true;
}

export class GenerationRegistry<V> extends Map<string, V> {
    private listener: ((change: GenerationChange) => void) | null = null;

    /** Reports every set / delete / clear that changes the map (one listener). */
    onChange(listener: ((change: GenerationChange) => void) | null): void {
        this.listener = listener;
    }

    override set(key: string, value: V): this {
        super.set(key, value);
        const gid = generationId(value);
        this.emit(gid ? { action: 'set', threadId: key, gid } : { action: 'set', threadId: key });
        return this;
    }

    override delete(key: string): boolean {
        const had = super.delete(key);
        if (had) this.emit({ action: 'delete', threadId: key });
        return had;
    }

    override clear(): void {
        const had = this.size > 0;
        super.clear();
        if (had) this.emit({ action: 'clear' });
    }

    private emit(change: GenerationChange): void {
        // A field initializer runs after super(): Map's constructor never calls set here.
        const listener = this.listener;
        if (!listener) return;
        try {
            listener(change);
        } catch (err) {
            console.warn('[GenRegistry] change listener failed:', err);
        }
    }
}

/**
 * go-bridge(turns) B28: the server's `pendingSteeringMessages` (thread → the
 * steering messages waiting for the live turn), reporting its changes. The
 * queue of record is the Go server's registry (genreg: the message ids in
 * order); every set / delete / clear of any writer goes to Go as
 * {op:"steer"}, and this map keeps the bodies (the model copies with their
 * parts) for the take. Writers push onto the array and then `set` it, so
 * `set` carries the whole list.
 */
export type SteeringChange =
    | { action: 'set'; threadId: string; ids: string[]; msgs?: readonly unknown[] }
    | { action: 'delete'; threadId: string }
    | { action: 'clear' };

export class SteeringQueues<M extends { id?: string }> extends Map<string, M[]> {
    private listener: ((change: SteeringChange) => void) | null = null;

    onChange(listener: ((change: SteeringChange) => void) | null): void {
        this.listener = listener;
    }

    private queuedListener: ((threadId: string) => void) | null = null;

    /**
     * Called when a thread's queue is set non-empty: a steer waits for the
     * turn (foregroundTaskPromotion moves a foreground Task out of its way).
     */
    onQueued(listener: ((threadId: string) => void) | null): void {
        this.queuedListener = listener;
    }

    override set(key: string, value: M[]): this {
        super.set(key, value);
        // B30: the bodies too (only TURNS sends them on, under a size cap).
        this.emit({ action: 'set', threadId: key, ids: steerIds(value), msgs: value });
        if (value.length > 0 && this.queuedListener) {
            try {
                this.queuedListener(key);
            } catch (err) {
                console.warn('[SteeringQueues] queued listener failed:', err);
            }
        }
        return this;
    }

    override delete(key: string): boolean {
        const had = super.delete(key);
        if (had) this.emit({ action: 'delete', threadId: key });
        return had;
    }

    override clear(): void {
        const had = this.size > 0;
        super.clear();
        if (had) this.emit({ action: 'clear' });
    }

    /** Every queue's ids (a bridge connect's sync). */
    snapshot(): Record<string, string[]> {
        const out: Record<string, string[]> = {};
        for (const [threadId, queue] of this) if (queue.length > 0) out[threadId] = steerIds(queue);
        return out;
    }

    /** B30: every queue's bodies (a bridge connect's sync). */
    snapshotBodies(): Record<string, M[]> {
        const out: Record<string, M[]> = {};
        for (const [threadId, queue] of this) if (queue.length > 0) out[threadId] = queue;
        return out;
    }

    private emit(change: SteeringChange): void {
        const listener = this.listener;
        if (!listener) return;
        try {
            listener(change);
        } catch (err) {
            console.warn('[SteeringQueues] change listener failed:', err);
        }
    }
}

/**
 * go-bridge(turns) B30: a steer frame carries the queued messages to Go only
 * below this size (their JSON, UTF-8); above it, the ids only, and Go keeps
 * no bodies for that queue (the take then folds Node's).
 */
export const STEER_BODIES_MAX_BYTES = 1 << 20;

/** B30: the bodies to send when their JSON fits the cap, else null (ids only). */
export function steerBodiesJSON(msgs: readonly unknown[] | undefined, max = STEER_BODIES_MAX_BYTES): unknown[] | null {
    if (!msgs || msgs.length === 0) return null;
    try {
        if (Buffer.byteLength(JSON.stringify(msgs), 'utf8') > max) return null;
    } catch {
        return null;
    }
    return [...msgs];
}

/**
 * go-bridge(turns) B30: the steering take folds the bodies Go holds. Go's
 * queue is read after a fence and Node's later, so Go's is a prefix of
 * Node's; each of Go's bodies is used when its id is Node's at the same
 * place and its JSON equals Node's message's. Node's newer steers follow.
 * Any other difference is a mismatch: every body is Node's.
 *
 * B31: `compareBodies` false (a take the sampler left out) skips the JSON
 * compare — Go's body stands on its id — and the answer says `checked:
 * false`. The ids, their count and their order are checked every time.
 */
export function foldSteerBodies<M extends { id?: string }>(
    node: readonly M[],
    goIds: readonly string[] | undefined,
    goBodies: readonly unknown[] | undefined,
    compareBodies = true
): { msgs: M[]; fromGo: number; fromNode: number; mismatch: string | null; checked: boolean } {
    const all = { msgs: [...node], fromGo: 0, fromNode: node.length, mismatch: null as string | null, checked: compareBodies };
    if (!goBodies || goBodies.length === 0) return all;
    if (!goIds || goIds.length !== goBodies.length) return { ...all, mismatch: `${goBodies.length} bodies for ${goIds?.length ?? 0} ids` };
    if (goIds.length > node.length) return { ...all, mismatch: `go holds ${goIds.length}, node ${node.length}` };
    const msgs: M[] = [];
    for (let i = 0; i < goIds.length; i++) {
        const n = node[i];
        if (n.id !== goIds[i]) return { ...all, mismatch: `id ${i}: go ${goIds[i]}, node ${String(n.id)}` };
        if (compareBodies) {
            let same = false;
            try {
                same = JSON.stringify(goBodies[i]) === JSON.stringify(n);
            } catch {
                same = false;
            }
            if (!same) return { ...all, mismatch: `body ${i} (${goIds[i]}) differs` };
        }
        msgs.push(goBodies[i] as M);
    }
    for (let i = goIds.length; i < node.length; i++) msgs.push(node[i]);
    return { msgs, fromGo: goIds.length, fromNode: node.length - goIds.length, mismatch: null, checked: compareBodies };
}

export function steerIds(queue: readonly { id?: string }[] | undefined): string[] {
    return (queue ?? []).map(m => (typeof m.id === 'string' ? m.id : ''));
}

/** One thread in Go's registry state frame (server-go genreg.ThreadState). */
export type GoThreadState = { running: boolean; owner?: string; turnId?: string; gid?: number; claims?: number; claimIds?: string[]; steers?: string[] };

export type MirrorVerdict = 'agrees' | 'disagrees' | 'lagging' | 'no-mirror';

/**
 * go-bridge(turns) B30: which of Node's mirror reads are compared with Node's
 * own state. B28 and B29 ran with 0 disagreements, so Go's answer stands on
 * its own once Go is caught up: a read is compared on 1 in `every` per site
 * (the first one included); `debug` (ALMA_GEN_MIRROR_DEBUG=1, set by the
 * contract runs) compares every read. Lagging is not a compare: the caller
 * checks it on every read, before asking. The counters are reported every
 * `reportEvery` reads and on flush().
 */
export class MirrorSampler {
    reads = 0;
    compared = 0;
    disagrees = 0;
    private perSite = new Map<string, number>();

    constructor(
        readonly every: number,
        readonly debug: boolean,
        private readonly report: (line: string) => void,
        readonly reportEvery = 1000
    ) {}

    /** One caught-up read at `site`: whether to compare it. Numbers in the site (a generation id) do not make a new site. */
    sample(site: string): boolean {
        this.reads++;
        const key = site.replace(/\d+/g, '#');
        const n = (this.perSite.get(key) ?? 0) + 1;
        this.perSite.set(key, n);
        const yes = this.debug || this.every <= 1 || n % this.every === 1;
        if (yes) this.compared++;
        if (this.reads % this.reportEvery === 0) this.flush();
        return yes;
    }

    disagreed(): void {
        this.disagrees++;
    }

    flush(): void {
        if (this.reads === 0) return;
        this.report(
            `[GenMirror] sampler: ${this.reads} read(s), ${this.compared} compared, ${this.disagrees} disagreement(s) (${this.debug ? 'debug: every read' : `1 in ${this.every} per site`})`
        );
    }
}

/**
 * go-bridge(turns) B28: Node's synchronous mirror of the Go server's registry.
 * Go sends its whole state after every change ({op:"genreg", ver, ack,
 * threads}); `ack` is the last Node frame (gen / steer / claim_end /
 * turn_run, numbered `seq` per bridge socket) Go had applied. The mirror is
 * caught up when its ack is Node's last seq: every change Node made is in
 * it, so its running set and generation ids must equal activeGenerations'.
 */
export class GoRegistryMirror {
    private ver = 0;
    private ack = 0;
    private frames = 0;
    private threads: Record<string, GoThreadState> = {};

    /** Applies a state frame; false for a malformed or out-of-order one. */
    apply(frame: unknown): boolean {
        if (!frame || typeof frame !== 'object') return false;
        const f = frame as { ver?: unknown; ack?: unknown; threads?: unknown };
        if (typeof f.ver !== 'number' || typeof f.ack !== 'number' || f.ver <= this.ver) return false;
        const threads: Record<string, GoThreadState> = {};
        if (f.threads && typeof f.threads === 'object') {
            for (const [id, raw] of Object.entries(f.threads as Record<string, unknown>)) {
                if (!raw || typeof raw !== 'object') continue;
                const t = raw as Record<string, unknown>;
                threads[id] = {
                    running: t.running === true,
                    ...(typeof t.owner === 'string' ? { owner: t.owner } : {}),
                    ...(typeof t.turnId === 'string' ? { turnId: t.turnId } : {}),
                    ...(typeof t.gid === 'number' ? { gid: t.gid } : {}),
                    ...(typeof t.claims === 'number' ? { claims: t.claims } : {}),
                    ...(Array.isArray(t.claimIds) ? { claimIds: t.claimIds.filter((x): x is string => typeof x === 'string') } : {}),
                    ...(Array.isArray(t.steers) ? { steers: t.steers.filter((x): x is string => typeof x === 'string') } : {}),
                };
            }
        }
        this.ver = f.ver;
        this.ack = f.ack;
        this.threads = threads;
        this.frames++;
        return true;
    }

    /**
     * Go has applied every Node frame up to seq (Node's last sent, or the last
     * one that moved a given thread: B28's per-thread reads).
     */
    caughtUp(seq: number): boolean {
        return this.frames > 0 && this.ack >= seq;
    }

    get acked(): number {
        return this.ack;
    }

    thread(threadId: string): GoThreadState | undefined {
        return this.threads[threadId];
    }

    running(threadId: string): boolean {
        return this.threads[threadId]?.running === true;
    }

    gid(threadId: string): number {
        return this.threads[threadId]?.gid ?? 0;
    }

    /** A send Go forwarded whose prepare has not ended (B26 claim). */
    claimed(threadId: string): boolean {
        return (this.threads[threadId]?.claims ?? 0) > 0;
    }

    steers(threadId: string): string[] {
        return this.threads[threadId]?.steers ?? [];
    }

    /** B29: the ids of Go's claims on the thread (B26). */
    claimIds(threadId: string): string[] {
        return this.threads[threadId]?.claimIds ?? [];
    }

    goTurnId(threadId: string): string | null {
        const t = this.threads[threadId];
        return t?.running && t.owner === 'go' && t.turnId ? t.turnId : null;
    }

    /**
     * Compares the thread's generation with Node's (nodeGid: the id of
     * activeGenerations.get(threadId), 0 for none). `go` is Go's answer to
     * "is a generation registered", valid when the verdict is 'agrees'.
     */
    compareGeneration(seq: number, threadId: string, nodeGid: number): { verdict: MirrorVerdict; goRunning: boolean; goGid: number } {
        const goRunning = this.running(threadId);
        const goGid = this.gid(threadId);
        if (!this.caughtUp(seq)) return { verdict: 'lagging', goRunning, goGid };
        const same = goRunning === (nodeGid > 0) && (!goRunning || goGid === nodeGid);
        return { verdict: same ? 'agrees' : 'disagrees', goRunning, goGid };
    }
}

/**
 * B28: Go's steering queue against Node's. Go's is read after a fence, Node's
 * later, so Node may hold newer steers: Go's list must be a prefix of Node's.
 */
export function compareSteerQueues(goIds: readonly string[], nodeIds: readonly string[]): 'agrees' | 'disagrees' {
    if (goIds.length > nodeIds.length) return 'disagrees';
    for (let i = 0; i < goIds.length; i++) if (goIds[i] !== nodeIds[i]) return 'disagrees';
    return 'agrees';
}

/**
 * go-bridge(turns) B29: Node's numbered registry frames on one bridge socket
 * (B28's seq), and what each read must wait for.
 *
 * A generation read waits only for the frames that move a generation:
 * `gen` and `turn_run` for the thread (genSeq), or a frame with no thread
 * (allSeq: a sync or a clear). Steer frames and `claim_end` do not move a
 * generation. A claim count is projected instead of waited for: the ids of
 * the claim_end frames Go has not acked are taken out of Go's claim ids,
 * which is Go's state once they land (a claim_end only removes its own
 * claim).
 */
export class GoFrameLedger {
    seq = 0;
    allSeq = 0;
    private genSeq = new Map<string, number>();
    private claimEnds = new Map<string, { threadId: string; seq: number }>();

    /** Numbers the next frame (op, the thread it moves, claim_end's claim id). */
    record(op: string, threadId?: string, claimId?: string, steerOnly = op === 'steer'): number {
        const seq = ++this.seq;
        if (op === 'claim_end') {
            if (claimId && threadId) this.claimEnds.set(claimId, { threadId, seq });
            return seq;
        }
        if (steerOnly) return seq;
        if (threadId) this.genSeq.set(threadId, seq);
        else this.allSeq = seq;
        return seq;
    }

    /** The frame a generation read of the thread must see acked. */
    genUpTo(threadId: string): number {
        return Math.max(this.allSeq, this.genSeq.get(threadId) ?? 0);
    }

    /** Drops what Go has acked. */
    prune(ack: number): void {
        for (const [id, c] of this.claimEnds) if (c.seq <= ack) this.claimEnds.delete(id);
        for (const [id, s] of this.genSeq) if (s <= ack) this.genSeq.delete(id);
    }

    /** Go's claim ids for the thread with the ones Node has ended but Go has not acked removed. */
    projectClaims(threadId: string, goClaimIds: readonly string[], ack: number): string[] {
        return goClaimIds.filter(id => {
            const c = this.claimEnds.get(id);
            return !(c && c.threadId === threadId && c.seq > ack);
        });
    }
}

/** B28/B31: work waiting for Go to ack Node's frame `upTo` on one bridge socket. */
export type AckWaiter = { upTo: number; run: () => void };

/**
 * go-bridge(turns) B31: resolves true once the mirror has applied Node's
 * frame `upTo` (at once when it has), false after `ms` without it. The
 * waiter is queued on `link.waiters`, which the state-frame handler runs.
 */
export function waitForAck(link: { mirror: { caughtUp(seq: number): boolean }; waiters: AckWaiter[] }, upTo: number, ms: number): Promise<boolean> {
    if (link.mirror.caughtUp(upTo)) return Promise.resolve(true);
    return new Promise(resolve => {
        let done = false;
        const waiter: AckWaiter = {
            upTo,
            run: () => {
                if (done) return;
                done = true;
                clearTimeout(timer);
                resolve(true);
            },
        };
        const timer = setTimeout(() => {
            if (done) return;
            done = true;
            link.waiters = link.waiters.filter(w => w !== waiter);
            resolve(false);
        }, ms);
        (timer as { unref?: () => void }).unref?.();
        link.waiters.push(waiter);
    });
}

/**
 * go-bridge(turns) B31: the gen set frames Go has not acked yet, per thread
 * (the last one's generation id and frame number). A mirror read lagging on
 * one of them is prepareTurn's placeholder window, not a fault.
 */
export class PendingGenSets {
    private sets = new Map<string, { gid: number; seq: number; at: number }>();

    record(threadId: string, gid: number, seq: number, at = Date.now()): void {
        this.sets.set(threadId, { gid, seq, at });
    }

    /** The thread's unacked set, when it is for generation `gid`. */
    pending(threadId: string, gid: number): { seq: number; at: number } | null {
        const s = this.sets.get(threadId);
        return s && gid > 0 && s.gid === gid ? { seq: s.seq, at: s.at } : null;
    }

    /** Drops what Go has acked. */
    prune(ack: number): void {
        for (const [id, s] of this.sets) if (s.seq <= ack) this.sets.delete(id);
    }

    get size(): number {
        return this.sets.size;
    }
}
