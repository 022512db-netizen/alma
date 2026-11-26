/**
 * 倒后镜 (Rearview) — a privacy-preserving, append-only ledger of the SYSTEM
 * WAYPOINTS each run actually passed through.
 *
 *   turn > reference > task > provider ?     (one line per execution context)
 *
 * Principles (non-negotiable):
 * - CLOSED VOCABULARY. Only waypoints named in WAYPOINT_SET may ever be
 *   written; everything else collapses to a generic family ('mcp', 'tool')
 *   or is dropped. No prompts, answers, file names, object names, tool
 *   arguments, stdout, error text, or user identity — fail-closed.
 * - HONEST RECEIPTS. '✓' means a real completion receipt was observed;
 *   '!' means an explicit failure; '?' means no reliable receipt exists and
 *   MUST NOT be coerced into success or failure.
 * - NO ROUTES. The ledger never compares, ranks, learns or recommends, and
 *   is never injected into model context unless the user @-references it.
 * - TWO COLUMNS. Each JSONL row has public fields (id, time, chain, mark)
 *   and a local-only field (threadId) used purely for @-navigation back to
 *   the source thread. Frozen snapshots export the public columns ONLY, so
 *   what the user reviews is byte-for-byte what they could share.
 */
import fs from 'fs';
import path from 'path';
import { app, Notification } from './headless/electron-shim';
import type { Express, Request } from 'express';

export type RearviewMark = '✓' | '!' | '?';

/** Every system location the ledger is allowed to name. */
const WAYPOINTS = [
    // execution-context roots
    'turn',
    'agent',
    'support',
    // boundaries
    'provider',
    'reference',
    // built-in tool families (predefined names only)
    'bash',
    'read',
    'edit',
    'write',
    'glob',
    'grep',
    'task',
    'skill',
    'websearch',
    'webfetch',
    'run_script',
    'browser',
    'computer_use',
    'send_file',
    'image',
    'todo',
    'mail',
    // families for everything not individually predefined
    'mcp',
    'plugin_tool',
    'tool',
] as const;
export type RearviewWaypoint = (typeof WAYPOINTS)[number];
const WAYPOINT_SET: ReadonlySet<string> = new Set(WAYPOINTS);

/** Built-in tool name → waypoint. Anything absent collapses to a family. */
const TOOL_WAYPOINTS: Record<string, RearviewWaypoint> = {
    Bash: 'bash',
    Read: 'read',
    Edit: 'edit',
    MultiEdit: 'edit',
    Write: 'write',
    Glob: 'glob',
    Grep: 'grep',
    Task: 'task',
    Skill: 'skill',
    WebSearch: 'websearch',
    WebFetch: 'webfetch',
    run_script: 'run_script',
    TodoWrite: 'todo',
    send_file: 'send_file',
};

export function toolToWaypoint(toolName: string): RearviewWaypoint {
    if (TOOL_WAYPOINTS[toolName]) return TOOL_WAYPOINTS[toolName];
    const lower = toolName.toLowerCase();
    if (WAYPOINT_SET.has(lower)) return lower as RearviewWaypoint;
    if (lower.startsWith('mcp__') || lower.includes('__mcp') || lower.startsWith('mcp_')) return 'mcp';
    if (lower.startsWith('plugin--') || lower.startsWith('alma_')) return 'plugin_tool';
    if (lower.includes('browser') || lower.startsWith('iab_')) return 'browser';
    if (lower.includes('computer')) return 'computer_use';
    if (lower.includes('image')) return 'image';
    return 'tool';
}

interface Station {
    w: RearviewWaypoint;
    mark: RearviewMark;
}

interface OpenChain {
    root: 'turn' | 'agent' | 'support';
    stations: Station[];
    threadId: string | null;
    startedAt: number;
}

export interface RearviewEntry {
    /** Public columns — exactly what a frozen snapshot contains. */
    i: string; // line id (random, structural)
    t: string; // ISO timestamp (minute precision — no fine-grained identity)
    c: string; // chain, e.g. "turn>reference>task!>provider"
    m: RearviewMark; // final receipt of the whole run
    /** Local-only column: never exported in snapshots. */
    x?: { threadId?: string };
}

const MILESTONES = [100, 500, 1000, 5000, 10000, 50000];
/** A run left open this long with no end receipt is honestly a '?'. */
const STALE_CHAIN_MS = 60 * 60_000;

/** POST to the Go server's ledger (go-bridge(rearview ledger)). */
export type RearviewGoPost = (body: Record<string, unknown>) => Promise<any>;

function showMilestone(hit: number): void {
    try {
        if (Notification.isSupported()) {
            new Notification({
                title: '倒后镜 · Rearview',
                body: `足迹已累计 ${hit} 条。可随时 @倒后镜 查看，或在设置 → 数据 中冻结快照检查。`,
            }).show();
        }
    } catch {
        /* notifications are garnish */
    }
}

class RearviewLedger {
    private chains = new Map<string, OpenChain>();
    // go-bridge(rearview ledger): while the Go server owns the ledger, the
    // chain marks go there in call order and the readers ask it first.
    private goPost: RearviewGoPost | null = null;
    private goQueue: Promise<void> = Promise.resolve();
    private dir: string | null = null;
    private writeQueue: string[] = [];
    private flushTimer: ReturnType<typeof setTimeout> | null = null;
    private count = 0;
    private lastMilestone = 0;
    private loaded = false;
    private sweepTimer: ReturnType<typeof setInterval> | null = null;

    private ensureLoaded(): void {
        if (this.loaded) return;
        this.loaded = true;
        try {
            this.dir = path.join(app.getPath('userData'), 'rearview');
            fs.mkdirSync(this.dir, { recursive: true });
            const meta = this.metaPath();
            if (fs.existsSync(meta)) {
                const parsed = JSON.parse(fs.readFileSync(meta, 'utf8'));
                this.count = Number(parsed.count) || 0;
                this.lastMilestone = Number(parsed.lastMilestone) || 0;
            } else if (fs.existsSync(this.ledgerPath())) {
                this.count = fs
                    .readFileSync(this.ledgerPath(), 'utf8')
                    .split('\n')
                    .filter(l => l.trim()).length;
            }
            this.sweepTimer = setInterval(() => this.sweepStale(), 10 * 60_000);
            // setInterval keeps the process alive in headless mode without unref
            this.sweepTimer.unref?.();
        } catch (err) {
            console.error('[Rearview] init failed (ledger disabled):', err);
            this.dir = null;
        }
    }

    private ledgerPath(): string {
        return path.join(this.dir!, 'ledger.jsonl');
    }

    private metaPath(): string {
        return path.join(this.dir!, 'meta.json');
    }

    /**
     * go-bridge(rearview ledger): hand the ledger to the Go server
     * (ALMA_GO_REARVIEW_URL). Nothing is loaded or written here after this:
     * begin/visit/end are forwarded in order, and syncFromGo() takes the
     * folder, count and milestone from it before a read.
     */
    useGoServer(post: RearviewGoPost): void {
        this.goPost = post;
        this.loaded = true;
        this.dir = null;
    }

    private forward(body: Record<string, unknown>): void {
        const post = this.goPost!;
        this.goQueue = this.goQueue.then(
            () => post(body).then(
                () => undefined,
                err => console.error(`[Rearview] Go ledger ${String(body.op)} failed:`, err instanceof Error ? err.message : err)
            )
        );
    }

    /**
     * Before a read while the Go server owns the ledger: the marks sent so
     * far land, Go writes its queue out, and its folder, count and milestone
     * become this reader's. A no-op otherwise.
     */
    async syncFromGo(): Promise<void> {
        if (!this.goPost) return;
        await this.goQueue;
        try {
            const st = await this.goPost({ op: 'sync' });
            this.dir = st?.enabled && typeof st.dir === 'string' ? st.dir : null;
            this.count = Number(st?.count) || 0;
            this.lastMilestone = Number(st?.lastMilestone) || 0;
        } catch (err) {
            console.error('[Rearview] Go ledger sync failed:', err instanceof Error ? err.message : err);
            this.dir = null;
        }
    }

    snapshotDir(): string {
        this.ensureLoaded();
        return path.join(this.dir ?? '', 'snapshots');
    }

    /** Open a new chain for an execution context; flushes any stale previous one as '?'. */
    begin(key: string, root: 'turn' | 'agent' | 'support', threadId?: string | null): void {
        if (this.goPost) return this.forward({ op: 'begin', key, root, threadId: threadId ?? null });
        this.ensureLoaded();
        if (!this.dir) return;
        const previous = this.chains.get(key);
        if (previous) this.close(key, previous, '?');
        this.chains.set(key, { root, stations: [], threadId: threadId ?? null, startedAt: Date.now() });
    }

    /**
     * Record that a chain passed a waypoint. First visit appends the station;
     * later visits only downgrade its mark (✓ → ? → !): a station that failed
     * once stays failed on the line even if a retry succeeded — the trail
     * records what happened, not the best case.
     */
    visit(key: string, waypoint: RearviewWaypoint, mark: RearviewMark = '✓'): void {
        if (this.goPost) {
            if (WAYPOINT_SET.has(waypoint)) this.forward({ op: 'visit', key, waypoint, mark });
            return;
        }
        this.ensureLoaded();
        if (!this.dir || !WAYPOINT_SET.has(waypoint)) return;
        const chain = this.chains.get(key);
        if (!chain) return;
        const existing = chain.stations.find(s => s.w === waypoint);
        if (!existing) {
            chain.stations.push({ w: waypoint, mark });
            return;
        }
        const rank: Record<RearviewMark, number> = { '✓': 0, '?': 1, '!': 2 };
        if (rank[mark] > rank[existing.mark]) existing.mark = mark;
    }

    /** Close a chain with the run's final receipt and append the line. */
    end(key: string, mark: RearviewMark): void {
        if (this.goPost) return this.forward({ op: 'end', key, mark });
        this.ensureLoaded();
        if (!this.dir) return;
        const chain = this.chains.get(key);
        if (!chain) return;
        this.chains.delete(key);
        this.close(key, chain, mark);
    }

    private close(_key: string, chain: OpenChain, mark: RearviewMark): void {
        const parts = [chain.root as string, ...chain.stations.map(s => (s.mark === '✓' ? s.w : `${s.w}${s.mark}`))];
        const entry: RearviewEntry = {
            i: `rv_${Math.random().toString(36).slice(2, 10)}`,
            // Minute precision on purpose: enough to correlate locally, not a
            // fine-grained behavioral fingerprint in a shared snapshot.
            t: new Date().toISOString().slice(0, 16) + 'Z',
            c: parts.join('>'),
            m: mark,
        };
        if (chain.threadId) entry.x = { threadId: chain.threadId };
        this.writeQueue.push(JSON.stringify(entry));
        this.count++;
        this.scheduleFlush();
        this.maybeMilestone();
    }

    private scheduleFlush(): void {
        if (this.flushTimer) return;
        this.flushTimer = setTimeout(() => {
            this.flushTimer = null;
            this.flush();
        }, 500);
    }

    private flush(): void {
        if (!this.dir || this.writeQueue.length === 0) return;
        const lines = this.writeQueue.splice(0).join('\n') + '\n';
        try {
            fs.appendFileSync(this.ledgerPath(), lines);
            // Keep the user's ack (ackMilestone writes ackedMilestone here):
            // dropping it made every flush re-raise an acknowledged milestone.
            let acked: unknown;
            try {
                acked = JSON.parse(fs.readFileSync(this.metaPath(), 'utf8'))?.ackedMilestone;
            } catch {
                /* no meta yet */
            }
            fs.writeFileSync(this.metaPath(), JSON.stringify({ count: this.count, lastMilestone: this.lastMilestone, ...(acked === undefined ? {} : { ackedMilestone: acked }) }));
        } catch (err) {
            console.error('[Rearview] append failed:', err);
        }
    }

    private sweepStale(): void {
        const now = Date.now();
        for (const [key, chain] of this.chains) {
            if (now - chain.startedAt > STALE_CHAIN_MS) {
                this.chains.delete(key);
                this.close(key, chain, '?');
            }
        }
    }

    private maybeMilestone(): void {
        const hit = MILESTONES.filter(m => m <= this.count && m > this.lastMilestone).pop();
        if (!hit) return;
        this.lastMilestone = hit;
        showMilestone(hit);
    }

    /**
     * go-bridge(rearview): the Go server reads the ledger file itself. This
     * writes out the queued lines first (as readEntries does) and hands it
     * the in-memory count and milestone, which status() answers from.
     */
    syncForReader(): { enabled: boolean; dir: string | null; count: number; lastMilestone: number } {
        this.ensureLoaded();
        this.flush();
        return { enabled: this.dir !== null, dir: this.dir, count: this.count, lastMilestone: this.lastMilestone };
    }

    // ---- read side ----

    readEntries(limit = 100): RearviewEntry[] {
        this.ensureLoaded();
        if (!this.dir) return [];
        this.flush();
        try {
            if (!fs.existsSync(this.ledgerPath())) return [];
            const lines = fs.readFileSync(this.ledgerPath(), 'utf8').split('\n').filter(Boolean);
            return lines
                .slice(-limit)
                .map(l => {
                    try {
                        return JSON.parse(l) as RearviewEntry;
                    } catch {
                        return null;
                    }
                })
                .filter((e): e is RearviewEntry => !!e && typeof e.c === 'string')
                .reverse();
        } catch {
            return [];
        }
    }

    getEntryById(id: string): RearviewEntry | null {
        return this.readEntries(100000).find(e => e.i === id) ?? null;
    }

    status(): { count: number; lastMilestone: number; nextMilestone: number | null; pendingMilestoneAck: boolean } {
        this.ensureLoaded();
        const next = MILESTONES.find(m => m > this.count) ?? null;
        let acked = 0;
        try {
            const meta = JSON.parse(fs.readFileSync(this.metaPath(), 'utf8'));
            acked = Number(meta.ackedMilestone) || 0;
        } catch {
            /* no meta yet */
        }
        return { count: this.count, lastMilestone: this.lastMilestone, nextMilestone: next, pendingMilestoneAck: this.lastMilestone > acked };
    }

    ackMilestone(): void {
        if (this.goPost) return this.forward({ op: 'ack' });
        this.ensureLoaded();
        if (!this.dir) return;
        try {
            const meta = fs.existsSync(this.metaPath()) ? JSON.parse(fs.readFileSync(this.metaPath(), 'utf8')) : {};
            meta.count = this.count;
            meta.lastMilestone = this.lastMilestone;
            meta.ackedMilestone = this.lastMilestone;
            fs.writeFileSync(this.metaPath(), JSON.stringify(meta));
        } catch {
            /* best effort */
        }
    }

    stats(): { total: number; byMark: Record<RearviewMark, number>; byWaypoint: Record<string, number>; avgChainLength: number } {
        const entries = this.readEntries(100000);
        const byMark: Record<RearviewMark, number> = { '✓': 0, '!': 0, '?': 0 };
        const byWaypoint: Record<string, number> = {};
        let stationTotal = 0;
        for (const e of entries) {
            byMark[e.m] = (byMark[e.m] ?? 0) + 1;
            const stations = e.c.split('>');
            stationTotal += stations.length;
            for (const s of stations) {
                const w = s.replace(/[!?]$/, '');
                byWaypoint[w] = (byWaypoint[w] ?? 0) + 1;
            }
        }
        return {
            total: entries.length,
            byMark,
            byWaypoint,
            avgChainLength: entries.length ? +(stationTotal / entries.length).toFixed(2) : 0,
        };
    }

    /**
     * Freeze an immutable plain-text snapshot of the PUBLIC columns only.
     * The file the user reviews is exactly the file they could share — the
     * local threadId column never leaves the ledger.
     */
    freeze(options: { onlyMarks?: RearviewMark[] } = {}): { path: string; lines: number } {
        this.ensureLoaded();
        if (!this.dir) throw new Error('rearview disabled');
        const entries = this.readEntries(1000000).reverse(); // chronological
        const filtered = options.onlyMarks?.length ? entries.filter(e => options.onlyMarks!.includes(e.m)) : entries;
        const body = filtered.map(e => `${e.t} ${e.i} ${e.c} ${e.m}`).join('\n') + '\n';
        const dir = this.snapshotDir();
        fs.mkdirSync(dir, { recursive: true });
        const file = path.join(dir, `rearview-${new Date().toISOString().slice(0, 10)}-${Date.now().toString(36)}.txt`);
        const header = `# Alma 倒后镜快照 / Rearview snapshot\n# ${filtered.length} lines. Columns: time(minute) id chain mark.\n# Contains ONLY predefined system waypoints — no prompts, names, arguments, outputs or identity.\n`;
        fs.writeFileSync(file, header + body);
        this.ackMilestone();
        return { path: file, lines: filtered.length };
    }
}

export const rearview = new RearviewLedger();

/**
 * go-bridge(rearview): POST /__alma_go/rearview flushes the queued ledger
 * lines and answers { enabled, dir, count, lastMilestone } for the Go
 * server's read routes (status, entries, stats, entry/:id). Node stays the
 * ledger's only line writer; Go also answers ack and freeze from it.
 *
 * go-bridge(rearview-chain): POST /__alma_go/rearview/chain is one chain
 * mark for a run Go owns (the support sessions): { op: 'begin', key, root }
 * | { op: 'visit', key, waypoint, mark } | { op: 'end', key, mark }.
 *
 * go-bridge(rearview ledger): POST /__alma_go/rearview/milestone { hit }
 * shows the milestone notification for the ledger Go owns.
 */
export function registerRearviewGoBridge(
    app: Express,
    authorized: (req: Request) => boolean,
    ledger: Pick<typeof rearview, 'syncForReader' | 'begin' | 'visit' | 'end'> = rearview
): void {
    app.post('/__alma_go/rearview', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        try {
            res.json(ledger.syncForReader());
        } catch (error) {
            res.status(500).json({ error: error instanceof Error ? error.message : String(error) });
        }
    });
    app.post('/__alma_go/rearview/milestone', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const hit = Number(req.body?.hit);
        if (!Number.isFinite(hit)) return res.status(400).json({ error: 'hit is required' });
        showMilestone(hit);
        res.json({ ok: true });
    });
    app.post('/__alma_go/rearview/chain', (req, res) => {
        if (!authorized(req)) return res.status(403).end();
        const b = (req.body ?? {}) as { op?: unknown; key?: unknown; root?: unknown; waypoint?: unknown; mark?: unknown };
        const marks: readonly unknown[] = ['✓', '!', '?'];
        if (typeof b.key !== 'string' || !b.key) return res.status(400).json({ error: 'key is required' });
        try {
            if (b.op === 'begin' && (b.root === 'turn' || b.root === 'agent' || b.root === 'support')) {
                ledger.begin(b.key, b.root);
            } else if (b.op === 'visit' && typeof b.waypoint === 'string' && marks.includes(b.mark)) {
                ledger.visit(b.key, b.waypoint as RearviewWaypoint, b.mark as RearviewMark);
            } else if (b.op === 'end' && marks.includes(b.mark)) {
                ledger.end(b.key, b.mark as RearviewMark);
            } else {
                return res.status(400).json({ error: 'bad chain op' });
            }
            res.json({ ok: true });
        } catch (error) {
            res.status(500).json({ error: error instanceof Error ? error.message : String(error) });
        }
    });
}
