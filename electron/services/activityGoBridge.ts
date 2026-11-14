// go-bridge(activity, B87b): ActivityAnalyzer.processSession runs in the Go
// server (server-go/internal/activity/analyze.go). Node keeps the loop
// (timer, mergePendingAdjacent, the pending list) and hands each session to
// Go; Go answers the outcome after writing it, or {defer: true} when it
// wrote nothing and Node should analyze the session itself.

export type AnalyzeOutcome = 'skipped' | 'analyzed' | 'failed';

export type GoBridgePost = (base: string, path: string, body: unknown) => Promise<any>;

export const ACTIVITY_GO_PATH = '/__alma_go/activity-node';

/** The outcome Go wrote, or null when Node should run processSession itself.
 *  A transport error or an error after Go's write throws. */
export async function goAnalyzeSession(base: string, post: GoBridgePost, sessionId: string): Promise<AnalyzeOutcome | null> {
    if (!base) return null;
    const reply = await post(base, ACTIVITY_GO_PATH, { op: 'process', sessionId });
    if (reply?.defer === true) return null;
    if (reply?.result === 'skipped' || reply?.result === 'analyzed' || reply?.result === 'failed') return reply.result;
    throw new Error(`Go activity analyzer: ${typeof reply?.error === 'string' ? reply.error : 'bad answer'}`);
}
