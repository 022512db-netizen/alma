/**
 * go-bridge(thread-briefs) (server-go/PLAN.md "B85"): with ALMA_GO_BRIEFS_URL
 * the Go server owns the brief pipeline — the turn-end schedule, the queue,
 * the small-model brief, the 待办 tag and the project suggestions. Node hands
 * it the turn end; Go asks back on /__alma_go/crystal for the thread's
 * material (op 'brief-material') and the tool model's small text.
 */

/**
 * The turn-end hook: Go's pipeline when the gate is on, else Node's own
 * scheduleThreadBrief. A failure is logged and never reaches the turn.
 */
export function briefTurnEnd(goUrl: string, post: (base: string, path: string, body: unknown) => Promise<unknown>, threadId: string, local: () => void): void {
    if (!goUrl) return local();
    void post(goUrl, '/__alma_go/thread-briefs-node', { op: 'turn-end', threadId }).catch(err => {
        console.warn('[ThreadBrief] schedule failed:', err instanceof Error ? err.message : err);
    });
}
