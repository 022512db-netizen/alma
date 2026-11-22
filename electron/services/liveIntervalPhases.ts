/** Process-local scheduler observations, never reconstructed from jobs.json. */
export interface LiveIntervalPhase {
    schedule: string;
    intervalMs: number;
    nextTickAt: number;
    observedAt: number;
}

const phases = new Map<string, { owner: object; schedule: string; intervalMs: number; nextTickAt: number }>();

export function validateNativeInterval(intervalMs: number) {
    if (!Number.isSafeInteger(intervalMs) || intervalMs <= 0 || intervalMs > 2_147_483_647) {
        throw new Error('Interval must be a positive duration within the native timer limit');
    }
}

export function observeIntervalPhase(owner: object, id: string, schedule: string, intervalMs: number, now = Date.now()) {
    validateNativeInterval(intervalMs);
    if (!Number.isFinite(now)) throw new Error('Interval observation time must be finite');
    phases.set(id, { owner, schedule, intervalMs, nextTickAt: now + intervalMs });
}

export function forgetIntervalPhase(owner: object, id: string) {
    if (phases.get(id)?.owner === owner) phases.delete(id);
}

export function readLiveIntervalPhase(id: string, now = Date.now()): LiveIntervalPhase | null {
    const phase = phases.get(id);
    if (!phase) return null;
    // A delayed event loop can leave the tick pending. Do NOT advance it into
    // the future and pretend it ran; the actual callback supplies the next phase.
    return { schedule: phase.schedule, intervalMs: phase.intervalMs, nextTickAt: phase.nextTickAt, observedAt: now };
}

/** The phases another scheduler keeps (the Go server's, G10), by job id; null to read this process's. */
export type IntervalPhaseSource = () => Promise<Map<string, { schedule: string; intervalMs: number; nextTickAt: number }> | null>;

let phaseSource: IntervalPhaseSource | null = null;

export function setIntervalPhaseSource(source: IntervalPhaseSource | null) {
    phaseSource = source;
}

/**
 * readLiveIntervalPhase for one read of many jobs: while the Go server runs
 * the scheduler, its phases (fetched once); else, or when it cannot say,
 * this process's.
 */
export async function intervalPhaseReader(now = Date.now()): Promise<(id: string) => LiveIntervalPhase | null> {
    const remote = phaseSource ? await phaseSource().catch(() => null) : null;
    if (!remote) return id => readLiveIntervalPhase(id, now);
    return id => {
        const phase = remote.get(id);
        return phase ? { schedule: phase.schedule, intervalMs: phase.intervalMs, nextTickAt: phase.nextTickAt, observedAt: now } : null;
    };
}
