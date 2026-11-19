/**
 * go-bridge(goal): a thread goal's end-of-turn evaluation runs in the Go
 * server (server-go/internal/threadshttp/goal.go) when it says so
 * (ALMA_GO_GOAL_URL). The turn-end gate hands the thread over instead of
 * queueing evaluateGoalAfterTurn; Go keeps the in-flight set, asks the tool
 * model, writes and broadcasts the goal, and starts a continuation itself
 * (go-bridge(goal-continue): a claimed generate_response with source 'goal'
 * through the threads bridge, so it may stream in Go) or, under
 * ALMA_NODE_GOAL_CONTINUE=1 / an unprefixed model / Go turns off, through
 * this process's continueGoal (threads-rt "goal-continue"). Where Go
 * cannot reproduce a step it asks this process to run it ("goal-eval",
 * "goal-decide").
 *
 * Wire: POST /__alma_go/goal-node {op: 'turn-end', threadId} answers
 * {ok: true} (Go took it) or {fallback: reason} (nothing ran: evaluate here).
 */
export function goalTurnEnd(
    goUrl: string,
    post: (base: string, path: string, body: unknown) => Promise<unknown>,
    threadId: string,
    local: () => void
): void {
    if (!goUrl) return local();
    post(goUrl, '/__alma_go/goal-node', { op: 'turn-end', threadId }).then(
        out => {
            const fallback = (out as { fallback?: unknown } | null)?.fallback;
            if (fallback) {
                console.log(`[Goal] Go did not take ${threadId} (${String(fallback)}), evaluating here`);
                local();
            }
        },
        err => {
            // Go never answered: nothing ran there, so the evaluation is still owed.
            console.warn('[Goal] Go hand-off failed, evaluating here:', err instanceof Error ? err.message : err);
            local();
        }
    );
}
