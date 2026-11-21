/**
 * Whether a chat turn runs Gemini's AttemptCompletion loop (the tool is
 * injected, the reminder / retry / stopWhen apply): usesAttemptCompletion
 * (completionRecovery.ts) as prepareTurnRequest calls it.
 *
 * go-bridge(turnattemptcompletion): the Go server makes the same decision;
 * POST /__alma_go/turn/attempt-completion answers {"result": boolean} or
 * {"fallback": reason}, and on a fallback (or a failed request) Node's own
 * usesAttemptCompletion runs. A non-ASCII model id stays in Node (JS and Go
 * lower-case some letters differently). Injecting the tool itself stays in
 * prepareTurnRequest: builtInTools lives in Node's memory.
 * ALMA_NODE_TURN_ATTEMPT_COMPLETION=1 (on the Go server) keeps it all here.
 */
import { usesAttemptCompletion } from './completionRecovery';

export interface TurnAttemptCompletionRequest {
    modelId: string;
    /** provider?.type; null without a database provider. */
    providerType: string | null;
    /** Whether the model outputs images. */
    imageOutput: boolean;
}

let goServer: { base: string; secret: string } | null = null;

export function useGoTurnAttemptCompletion(base: string, secret: string): void {
    goServer = base && secret ? { base, secret } : null;
}

/**
 * Whether the request survives JSON as it is and Go would lower-case it the
 * same way (request build R6: and so whether Go's runner may decide it).
 */
export function turnAttemptCompletionWireExact(req: TurnAttemptCompletionRequest): boolean {
    return (
        typeof req.modelId === 'string' &&
        /^[\x00-\x7f]*$/.test(req.modelId) &&
        (req.providerType === null || typeof req.providerType === 'string') &&
        typeof req.imageOutput === 'boolean'
    );
}

export async function buildTurnAttemptCompletion(req: TurnAttemptCompletionRequest): Promise<boolean> {
    const server = goServer;
    if (server && turnAttemptCompletionWireExact(req)) {
        try {
            const res = await fetch(server.base + '/__alma_go/turn/attempt-completion', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
                body: JSON.stringify(req),
            });
            if (!res.ok) throw new Error(`HTTP ${res.status}`);
            const body = (await res.json()) as { result?: boolean; fallback?: string };
            if (typeof body.result === 'boolean') return body.result;
            console.warn('[GoTurnAttemptCompletion] fallback:', body.fallback);
        } catch (err) {
            console.warn('[GoTurnAttemptCompletion] bridge failed:', err instanceof Error ? err.message : err);
        }
    }
    return usesAttemptCompletion(req.modelId, req.providerType ?? undefined, req.imageOutput);
}
