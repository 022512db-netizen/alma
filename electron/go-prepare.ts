/**
 * G7 (server-go/PLAN.md "G7"): a main turn's prepare worked out by Go, one
 * piece at a time, shadowed first. Go computes a piece and hands it over with
 * a frame answer Node already waits for; Node compares it with its own and
 * logs `[GoPrepare] mismatch` when they differ. Nothing here changes the
 * turn: Node's own piece is the one used until the wide set shows no
 * mismatch.
 */

/** A piece as Go answers it: {result} or {fallback: why}. */
export type GoPreparePiece<T> = { result?: T; fallback?: string };

/** G7a: the head of the system prompt and the dynamic context. */
export type GoPrepareHead = { systemPrompt: string; dynamicContext: string };

/** Where two strings first differ, with a short excerpt of each side. */
export function firstDifference(a: string, b: string): string {
    let i = 0;
    const n = Math.min(a.length, b.length);
    while (i < n && a.charCodeAt(i) === b.charCodeAt(i)) i++;
    const cut = (s: string) => JSON.stringify(s.slice(Math.max(0, i - 20), i + 40));
    return `at ${i} (go ${a.length}, node ${b.length}): go ${cut(a)} node ${cut(b)}`;
}

/**
 * G7a: compares Go's head with the one prepareTurnRequest assembled. Returns
 * 'agrees', 'mismatch' or the reason Go composed none (null: nothing asked).
 */
export function compareGoHead(threadId: string, go: GoPreparePiece<GoPrepareHead> | undefined, node: GoPrepareHead): string | null {
    if (!go) return null;
    const r = go.result;
    if (!r || typeof r.systemPrompt !== 'string' || typeof r.dynamicContext !== 'string') {
        console.log(`[GoPrepare] thread ${threadId}: head not composed in Go (${go.fallback ?? 'no result'})`);
        return go.fallback ?? 'no result';
    }
    let agrees = true;
    if (r.systemPrompt !== node.systemPrompt) {
        agrees = false;
        console.warn(`[GoPrepare] mismatch system prompt, thread ${threadId}: ${firstDifference(r.systemPrompt, node.systemPrompt)}`);
    }
    if (r.dynamicContext !== node.dynamicContext) {
        agrees = false;
        console.warn(`[GoPrepare] mismatch dynamic context, thread ${threadId}: ${firstDifference(r.dynamicContext, node.dynamicContext)}`);
    }
    if (agrees) console.log(`[GoPrepare] thread ${threadId}: head agrees with Go (${node.systemPrompt.length} chars)`);
    return agrees ? 'agrees' : 'mismatch';
}
