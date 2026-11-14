/**
 * The scratch tray's clock (see ./scratch.ts): one sweep now, then one a
 * minute. When the Go server owns the tray (ALMA_GO_REFS_URL, server-go
 * PLAN.md "B21") its clock runs there instead, and this one never starts —
 * two clocks would expire and remind the same rows twice.
 */
let timer: ReturnType<typeof setInterval> | null = null;

export function startScratchClock(sweep: () => Promise<void>, goRefsUrl: string, everyMs = 60_000): boolean {
    if (timer) clearInterval(timer);
    timer = null;
    if (goRefsUrl) return false;
    timer = setInterval(() => void sweep(), everyMs);
    timer.unref?.();
    void sweep();
    return true;
}
