/**
 * go-bridge(prepare frames), request build R7b4: the calls a turn's prepare
 * still posted to the Go server — the workspace snapshot (go-snapshot.ts),
 * the title hand-over (go-title.ts) and the rearview marks (rearview.ts) —
 * go as go_call frames on the Go bridge socket instead of HTTP
 * (server-go/internal/threads/gocall.go). Each caller awaits the frame's
 * answer where it awaited the response, so their order is kept.
 *
 * Wire: {op:'go_call', reqId, path, body: <JSON text>} answers
 * {op:'go_call_done', reqId, status, body: <response text>}; status 404 means
 * Go does not serve that path there, and the caller posts it over HTTP.
 */

/** Sends one go_call; null when no frame can go (no bridge socket, or off). */
export type GoCallFrameSender = (path: string, body: string) => Promise<{ status: number; body: string }> | null;

let sender: GoCallFrameSender | null = null;

export function useGoCallFrame(send: GoCallFrameSender | null): void {
    sender = send;
}

/**
 * The response to a bridge post of `body` to `path`: the go_call frame's
 * answer when one goes, else `http()`. A frame that gets no answer rejects,
 * as a failed fetch does.
 */
export async function goBridgeFetch(path: string, body: string, http: () => Promise<Response>): Promise<Response> {
    const framed = sender?.(path, body) ?? null;
    if (!framed) return http();
    // Lifecycle endgame: a framed call is no HTTP request, so the node→go trace
    // (server.ts setupMiddleware) does not see it (ALMA_GO_BRIDGE_TRACE=1 only).
    if (process.env.ALMA_GO_BRIDGE_TRACE === '1') console.log(`[GoBridge] go_call ${path}`);
    const answer = await framed;
    if (answer.status === 404) return http();
    return new Response(answer.body, { status: answer.status, headers: { 'Content-Type': 'application/json' } });
}
