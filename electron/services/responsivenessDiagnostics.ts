type DiagnosticArea = 'api' | 'tool';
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

export function __resetResponsivenessDiagnosticsForTest(): void {
    active.clear();
    recent.length = 0;
    nextId = 1;
}
