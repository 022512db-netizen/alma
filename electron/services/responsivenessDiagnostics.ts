// startup: a step of launch; job: background main-process work (archiver,
// migrations). Both are main-process synchronous work a stall can sit inside.
type DiagnosticArea = 'api' | 'tool' | 'startup' | 'job';
type DiagnosticStatus = 'ok' | 'error' | 'timeout' | 'blocked';

export interface DiagnosticEntry {
    area: DiagnosticArea;
    operation: string;
    status: DiagnosticStatus | 'active';
    startedAt: string;
    durationMs: number;
    metrics?: Record<string, number | boolean>;
}

interface ActiveDiagnostic {
    area: DiagnosticArea;
    operation: string;
    startedAtEpochMs: number;
    startedAtMonotonicMs: number;
    metrics?: Record<string, number | boolean>;
}

const MAX_RECENT_ENTRIES = 60;
const MAX_ACTIVE_ENTRIES = 40;
const active = new Map<number, ActiveDiagnostic>();
const recent: DiagnosticEntry[] = [];
let nextId = 1;

function safeOperationName(value: string): string {
    return value
        .replace(/[^a-zA-Z0-9_./: -]/g, '_')
        .replace(/\s+/g, ' ')
        .slice(0, 96);
}

function safeMetrics(metrics?: Record<string, number | boolean>): Record<string, number | boolean> | undefined {
    if (!metrics) return undefined;
    const result: Record<string, number | boolean> = {};
    for (const [key, value] of Object.entries(metrics).slice(0, 12)) {
        if (typeof value !== 'number' && typeof value !== 'boolean') continue;
        if (typeof value === 'number' && !Number.isFinite(value)) continue;
        result[safeOperationName(key)] = typeof value === 'number' ? Math.round(value) : value;
    }
    return Object.keys(result).length ? result : undefined;
}

function pushRecent(entry: DiagnosticEntry): void {
    recent.push(entry);
    if (recent.length > MAX_RECENT_ENTRIES) recent.splice(0, recent.length - MAX_RECENT_ENTRIES);
}

/**
 * Record only operation names and numeric/boolean metrics. Callers cannot put
 * prompts, file paths, URLs, selectors, request bodies, or response bodies in
 * this timeline. The returned finish function is idempotent.
 */
export function beginDiagnosticOperation(
    area: DiagnosticArea,
    operation: string,
    metrics?: Record<string, number | boolean>
): (status?: DiagnosticStatus, finalMetrics?: Record<string, number | boolean>) => void {
    const id = nextId++;
    const entry: ActiveDiagnostic = {
        area,
        operation: safeOperationName(operation),
        startedAtEpochMs: Date.now(),
        startedAtMonotonicMs: performance.now(),
        metrics: safeMetrics(metrics),
    };
    if (active.size >= MAX_ACTIVE_ENTRIES) {
        const oldestId = active.keys().next().value as number | undefined;
        if (oldestId !== undefined) active.delete(oldestId);
    }
    active.set(id, entry);
    let finished = false;
    return (status = 'ok', finalMetrics) => {
        if (finished) return;
        finished = true;
        active.delete(id);
        const durationMs = Math.max(0, Math.round(performance.now() - entry.startedAtMonotonicMs));
        // Fast successful API requests are noise. Active requests still appear
        // in a hang snapshot, and slow/error requests are retained afterward.
        if (entry.area === 'api' && status === 'ok' && durationMs < 250) return;
        if ((entry.area === 'startup' || entry.area === 'job') && status === 'ok' && durationMs < 50) return;
        pushRecent({
            area: entry.area,
            operation: entry.operation,
            status,
            startedAt: new Date(entry.startedAtEpochMs).toISOString(),
            durationMs,
            metrics: { ...entry.metrics, ...safeMetrics(finalMetrics) },
        });
    };
}

export function getResponsivenessDiagnosticSnapshot(nowMonotonicMs = performance.now()): {
    active: DiagnosticEntry[];
    recent: DiagnosticEntry[];
} {
    return {
        active: [...active.values()].map(entry => ({
            area: entry.area,
            operation: entry.operation,
            status: 'active',
            startedAt: new Date(entry.startedAtEpochMs).toISOString(),
            durationMs: Math.max(0, Math.round(nowMonotonicMs - entry.startedAtMonotonicMs)),
            metrics: entry.metrics,
        })),
        recent: recent.map(entry => ({ ...entry, metrics: entry.metrics ? { ...entry.metrics } : undefined })),
    };
}

/** Promote the most useful operation clues into indexed Sentry tags. */
export function getResponsivenessDiagnosticTags(snapshot: { active: DiagnosticEntry[]; recent: DiagnosticEntry[] }): Record<string, string> {
    const longestActive = snapshot.active.reduce<DiagnosticEntry | undefined>(
        (longest, entry) => (!longest || entry.durationMs > longest.durationMs ? entry : longest),
        undefined
    );
    const latestRecent = snapshot.recent[snapshot.recent.length - 1];
    return {
        active_operation: longestActive?.operation ?? 'none',
        active_area: longestActive?.area ?? 'none',
        recent_operation: latestRecent?.operation ?? 'none',
        recent_status: latestRecent?.status ?? 'none',
    };
}

/** Returns a privacy-safe API operation name without dynamic ids or queries. */
export function classifyApiOperation(method: string, requestPath: string): string | null {
    const segments = requestPath.split('?')[0].split('/').filter(Boolean);
    if (segments[0] !== 'api' || !segments[1]) return null;
    const family = safeOperationName(segments[1]);
    const detail = (family === 'iab' || family === 'attachments') && segments[2] ? `/${safeOperationName(segments[2])}` : '';
    return `${safeOperationName(method.toUpperCase())} /api/${family}${detail}`;
}

/** Pure state machine used by both main and renderer-heartbeat lag monitors. */
export class EventLoopLagDetector {
    private expectedAt: number | null = null;
    private lastReportedAt = Number.NEGATIVE_INFINITY;

    constructor(
        private readonly intervalMs: number,
        private readonly thresholdMs: number,
        private readonly cooldownMs: number
    ) {}

    observe(nowMs: number): number | null {
        if (this.expectedAt === null) {
            this.expectedAt = nowMs + this.intervalMs;
            return null;
        }
        const lagMs = Math.max(0, nowMs - this.expectedAt);
        this.expectedAt = nowMs + this.intervalMs;
        if (lagMs < this.thresholdMs || nowMs - this.lastReportedAt < this.cooldownMs) return null;
        this.lastReportedAt = nowMs;
        return Math.round(lagMs);
    }
}

export interface RendererLagReportInput {
    senderId: number;
    mainWebContentsId: number | null;
    lagMs: number;
    visible: boolean;
    focused: boolean;
    mainAlsoStalled: boolean;
    nowMs: number;
    lastReportedAt: number;
}

/**
 * Keep renderer-lag telemetry limited to the live, foreground main window.
 * Comparing primitive webContents ids is intentional: dereferencing a stale
 * BrowserWindow from an IPC callback throws "Object has been destroyed".
 */
export function shouldReportRendererLag(input: RendererLagReportInput): boolean {
    return (
        input.mainWebContentsId !== null &&
        input.senderId === input.mainWebContentsId &&
        input.visible &&
        input.focused &&
        input.lagMs >= 2_000 &&
        !input.mainAlsoStalled &&
        input.nowMs - input.lastReportedAt >= 60_000
    );
}

export interface MissingHeartbeatReportInput {
    mainLoopDriftMs: number;
    visible: boolean;
    focused: boolean;
    minimized: boolean;
    silenceMs: number;
    alreadyReported: boolean;
}

/** A hidden/background window is not user-visible evidence of an app freeze. */
export function shouldReportMissingHeartbeat(input: MissingHeartbeatReportInput): boolean {
    return input.mainLoopDriftMs < 2_000 && input.visible && input.focused && !input.minimized && input.silenceMs >= 7_000 && !input.alreadyReported;
}

export function __resetResponsivenessDiagnosticsForTest(): void {
    active.clear();
    recent.length = 0;
    nextId = 1;
}

/** Runs `work` as one named diagnostic operation (see beginDiagnosticOperation). */
export function withDiagnosticOperation<T>(area: DiagnosticArea, operation: string, work: () => T): T {
    const finish = beginDiagnosticOperation(area, operation);
    try {
        const result = work();
        if (result instanceof Promise) {
            return result.then(
                value => {
                    finish('ok');
                    return value;
                },
                error => {
                    finish('error');
                    throw error;
                }
            ) as T;
        }
        finish('ok');
        return result;
    } catch (error) {
        finish('error');
        throw error;
    }
}
