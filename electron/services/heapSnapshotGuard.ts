export type HeapSnapshotTarget = 'main' | `renderer:${number}`;

export type HeapSnapshotAcquireResult = { acquired: true; release: () => void } | { acquired: false; reason: 'busy' | 'cooldown' | 'limit' };

interface HeapSnapshotGuardOptions {
    maxSnapshots: number;
    cooldownMs: number;
    now?: () => number;
}

/**
 * Process-wide admission control for expensive heap snapshots.
 *
 * The guard counts attempts, rather than only successful files. A failing
 * snapshot can still allocate substantial native memory, so retrying it every
 * monitoring tick is exactly the failure mode this guard must prevent.
 */
export class HeapSnapshotGuard {
    private readonly maxSnapshots: number;
    private readonly cooldownMs: number;
    private readonly now: () => number;
    private attempts = 0;
    private inFlight: { token: symbol; target: HeapSnapshotTarget } | null = null;
    private lastReleasedAt: number | null = null;

    constructor(options: HeapSnapshotGuardOptions) {
        this.maxSnapshots = Math.max(0, Math.floor(options.maxSnapshots));
        this.cooldownMs = Math.max(0, options.cooldownMs);
        this.now = options.now ?? Date.now;
    }

    acquire(target: HeapSnapshotTarget): HeapSnapshotAcquireResult {
        if (this.attempts >= this.maxSnapshots) {
            return { acquired: false, reason: 'limit' };
        }
        if (this.inFlight) {
            return { acquired: false, reason: 'busy' };
        }
        if (this.lastReleasedAt !== null && this.now() - this.lastReleasedAt < this.cooldownMs) {
            return { acquired: false, reason: 'cooldown' };
        }

        const token = Symbol(target);
        this.attempts += 1;
        this.inFlight = { token, target };

        let released = false;
        return {
            acquired: true,
            release: () => {
                if (released) return;
                released = true;
                if (this.inFlight?.token === token) {
                    this.inFlight = null;
                    this.lastReleasedAt = this.now();
                }
            },
        };
    }
}
