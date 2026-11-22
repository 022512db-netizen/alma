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

/**
 * G7 step 5: what finish/finalize reads of the prepared request (finalizeTurn,
 * postGenSelections, recordContextRejection), as Go's turn state holds it
 * (the turn_run frame, after Go's own system tail). `generationRequestedAt`
 * is epoch ms (the wire's generationRequestedAtMs).
 */
export interface GoFinishState {
    providerId: string;
    modelId: string;
    systemPrompt: string;
    turnStartedAtMs: number;
    generationRequestedAt: number;
    autoCompactSettings: unknown;
    /** null: Go cannot tell (a steering fold ran; Node's array may hold the steers). */
    uiMessageIds: string[] | null;
    effectiveToolKeys: string[];
    effectiveSkillIds: string[];
    usedMemories: Array<{ id: string; content: string }>;
}

/** The prepared request's side of GoFinishState (the fields finish reads). */
export interface FinishStateNode {
    providerId: string;
    modelId: string;
    systemPrompt: string;
    turnStartedAtMs: number;
    generationRequestedAt: number;
    autoCompactSettings?: unknown;
    uiMessagesForCompaction: ReadonlyArray<{ id: string }>;
    effectiveToolKeys?: string[];
    effectiveSkillIds?: string[];
    usedMemories: ReadonlyArray<{ id: string; content: string }>;
}

export function goFinishStateFromWire(v: unknown): GoFinishState | null {
    if (typeof v !== 'object' || v === null || Array.isArray(v)) return null;
    const r = v as Record<string, unknown>;
    const strings = (x: unknown): string[] | null => (x == null ? [] : Array.isArray(x) && x.every(e => typeof e === 'string') ? (x as string[]) : null);
    const uiMessageIds = r.uiMessageIds === null ? null : strings(r.uiMessageIds);
    const effectiveToolKeys = strings(r.effectiveToolKeys);
    const effectiveSkillIds = strings(r.effectiveSkillIds);
    const mem = r.usedMemories == null ? [] : r.usedMemories;
    if (
        typeof r.providerId !== 'string' ||
        typeof r.modelId !== 'string' ||
        typeof r.systemPrompt !== 'string' ||
        typeof r.turnStartedAtMs !== 'number' ||
        typeof r.generationRequestedAt !== 'number' ||
        (r.uiMessageIds !== null && !uiMessageIds) ||
        !effectiveToolKeys ||
        !effectiveSkillIds ||
        !Array.isArray(mem) ||
        !mem.every(m => typeof m === 'object' && m !== null && typeof m.id === 'string' && typeof m.content === 'string')
    ) {
        return null;
    }
    return {
        providerId: r.providerId,
        modelId: r.modelId,
        systemPrompt: r.systemPrompt,
        turnStartedAtMs: r.turnStartedAtMs,
        generationRequestedAt: r.generationRequestedAt,
        autoCompactSettings: r.autoCompactSettings ?? undefined,
        uiMessageIds,
        effectiveToolKeys,
        effectiveSkillIds,
        usedMemories: (mem as Array<{ id: string; content: string }>).map(m => ({ id: m.id, content: m.content })),
    };
}

const sameJSON = (a: unknown, b: unknown) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null);

/**
 * G7 step 5: compares Go's finish state with the prepared request's and
 * returns the fields that agree, as the prepared request names them (the
 * values finish adopts) and the names that differ (logged). perfOffsetMs
 * puts Node's performance-clock generationRequestedAt on Go's epoch; the
 * adopted value stays on Node's clock (the stream's timestamps are).
 */
export function compareGoFinishState(
    threadId: string,
    go: GoFinishState,
    node: FinishStateNode,
    perfOffsetMs: number
): { agree: Partial<FinishStateNode>; mismatch: string[] } {
    const agree: Partial<FinishStateNode> = {};
    const mismatch: string[] = [];
    const check = (name: keyof FinishStateNode, same: boolean, value: () => unknown) => {
        if (same) (agree as Record<string, unknown>)[name] = value();
        else mismatch.push(name);
    };
    check('providerId', go.providerId === node.providerId, () => go.providerId);
    check('modelId', go.modelId === node.modelId, () => go.modelId);
    check('systemPrompt', go.systemPrompt === node.systemPrompt, () => go.systemPrompt);
    check('turnStartedAtMs', go.turnStartedAtMs === node.turnStartedAtMs, () => go.turnStartedAtMs);
    check('generationRequestedAt', go.generationRequestedAt === node.generationRequestedAt + perfOffsetMs, () => node.generationRequestedAt);
    check('autoCompactSettings', sameJSON(go.autoCompactSettings, node.autoCompactSettings), () => go.autoCompactSettings);
    if (go.uiMessageIds) check('uiMessagesForCompaction', sameJSON(go.uiMessageIds, node.uiMessagesForCompaction.map(m => m.id)), () => node.uiMessagesForCompaction);
    // postGenSelections reads none of an empty list (length > 0), so absent and [] are one.
    check('effectiveToolKeys', sameJSON(go.effectiveToolKeys, node.effectiveToolKeys ?? []), () => (go.effectiveToolKeys.length > 0 ? go.effectiveToolKeys : node.effectiveToolKeys));
    check('effectiveSkillIds', sameJSON(go.effectiveSkillIds, node.effectiveSkillIds ?? []), () => (go.effectiveSkillIds.length > 0 ? go.effectiveSkillIds : node.effectiveSkillIds));
    check('usedMemories', sameJSON(go.usedMemories, node.usedMemories.map(m => ({ id: m.id, content: m.content }))), () => node.usedMemories);
    if (mismatch.length === 0) console.log(`[GoPrepare] thread ${threadId}: finish state agrees with Go`);
    else {
        for (const name of mismatch) {
            const detail =
                name === 'systemPrompt'
                    ? firstDifference(go.systemPrompt, node.systemPrompt)
                    : name === 'generationRequestedAt'
                      ? `go ${go.generationRequestedAt}, node ${node.generationRequestedAt + perfOffsetMs}`
                      : name === 'uiMessagesForCompaction'
                        ? `go ${go.uiMessageIds?.length} ids, node ${node.uiMessagesForCompaction.length}`
                        : '';
            console.warn(`[GoPrepare] mismatch finish state ${name}, thread ${threadId}${detail ? `: ${detail}` : ''}`);
        }
    }
    return { agree, mismatch };
}
