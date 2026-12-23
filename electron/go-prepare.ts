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

/** G7a: the head of the system prompt, the dynamic context and its once blocks (turnContext.ts). */
export type GoPrepareHead = { systemPrompt: string; dynamicContext: string; once: string[] };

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
    if (!r || typeof r.systemPrompt !== 'string' || typeof r.dynamicContext !== 'string' || !Array.isArray(r.once)) {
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
    const [goOnce, nodeOnce] = [JSON.stringify(r.once), JSON.stringify(node.once)];
    if (goOnce !== nodeOnce) {
        agrees = false;
        console.warn(`[GoPrepare] mismatch once blocks, thread ${threadId}: ${firstDifference(goOnce, nodeOnce)}`);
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
    /**
     * Group 2 (undefined: Go sent none, Node keeps its own): the provider
     * without credentials (null: none), turnVisionInput (null: undefined),
     * the tool names runInTurnContext's toolCatalog lists, and
     * turnSkillAllow (null: any enabled skill).
     */
    provider?: Record<string, unknown> | null;
    turnVisionInput?: boolean | null;
    toolCatalog?: string[];
    skillAllow?: string[] | null;
    /**
     * G7 part 6 (server-go ALMA_GO_TURN_BEGIN): generationRequestedAt is Go's
     * own stamp at its stream's start, adopted rather than compared.
     */
    goClock?: boolean;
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
    provider?: unknown;
    turnVisionInput?: boolean;
    selectedTools?: Record<string, unknown>;
    skillAllow?: string[] | null;
}

const PROVIDER_STRINGS = ['name', 'baseURL', 'apiVersion', 'apiFormat'] as const;

/**
 * A provider row as Go's TurnProvider reads it off the turn_run frame (its
 * fields, empty strings and absent flags left out), so the two compare by
 * value: publicProviderConfig's fields, minus what a Go struct cannot hold.
 */
export function goProviderShape(provider: unknown): Record<string, unknown> | null {
    if (!provider || typeof provider !== 'object') return null;
    const p = provider as Record<string, unknown>;
    const out: Record<string, unknown> = { id: typeof p.id === 'string' ? p.id : '', type: typeof p.type === 'string' ? p.type : '' };
    for (const k of PROVIDER_STRINGS) if (typeof p[k] === 'string' && p[k] !== '') out[k] = p[k];
    if (typeof p.isResponseAPI === 'boolean') out.isResponseAPI = p.isResponseAPI;
    if (typeof p.useMaxCompletionTokens === 'boolean') out.useMaxCompletionTokens = p.useMaxCompletionTokens;
    out.enabled = p.enabled === true;
    out.hasCustomHeaders = typeof p.customHeaders === 'string' && p.customHeaders.trim() !== '';
    return out;
}

const sortedJSON = (v: unknown): string =>
    JSON.stringify(v ?? null, (_k, x) =>
        x && typeof x === 'object' && !Array.isArray(x) ? Object.fromEntries(Object.keys(x).sort().map(k => [k, (x as Record<string, unknown>)[k]])) : x
    );

export function goFinishStateFromWire(v: unknown): GoFinishState | null {
    if (typeof v !== 'object' || v === null || Array.isArray(v)) return null;
    const r = v as Record<string, unknown>;
    const strings = (x: unknown): string[] | null => (x == null ? [] : Array.isArray(x) && x.every(e => typeof e === 'string') ? (x as string[]) : null);
    const uiMessageIds = r.uiMessageIds === null ? null : strings(r.uiMessageIds);
    const effectiveToolKeys = strings(r.effectiveToolKeys);
    const effectiveSkillIds = strings(r.effectiveSkillIds);
    const mem = r.usedMemories == null ? [] : r.usedMemories;
    const toolCatalog = r.toolCatalog === undefined ? undefined : strings(r.toolCatalog);
    const skillAllow = r.skillAllow === undefined || r.skillAllow === null ? r.skillAllow : strings(r.skillAllow);
    const provider = r.provider;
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
        !mem.every(m => typeof m === 'object' && m !== null && typeof m.id === 'string' && typeof m.content === 'string') ||
        toolCatalog === null ||
        (r.skillAllow != null && !skillAllow) ||
        (provider !== undefined && provider !== null && (typeof provider !== 'object' || Array.isArray(provider))) ||
        (r.turnVisionInput !== undefined && r.turnVisionInput !== null && typeof r.turnVisionInput !== 'boolean') ||
        (r.goClock !== undefined && typeof r.goClock !== 'boolean')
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
        ...(provider !== undefined ? { provider: provider as Record<string, unknown> | null } : {}),
        ...(r.turnVisionInput !== undefined ? { turnVisionInput: r.turnVisionInput as boolean | null } : {}),
        ...(toolCatalog ? { toolCatalog } : {}),
        ...(skillAllow !== undefined ? { skillAllow: skillAllow as string[] | null } : {}),
        ...(r.goClock === true ? { goClock: true } : {}),
    };
}

const sameJSON = (a: unknown, b: unknown) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null);
// The settings cross the bridge as toWire writes them: an undefined field
// (resolveAutoCompactSettings' summaryModel) is null there.
const sameWire = (a: unknown, b: unknown) => {
    const wire = (v: unknown) => JSON.stringify(v ?? null, (_k, x: unknown) => (x === undefined ? null : x));
    return wire(a) === wire(b);
};

/**
 * G7 step 5: compares Go's finish state with the prepared request's and
 * returns the fields that agree, as the prepared request names them (the
 * values finish adopts) and the names that differ (logged). perfOffsetMs
 * puts Node's performance-clock generationRequestedAt on Go's epoch; the
 * adopted value stays on Node's clock (the stream's timestamps are). A
 * goClock state's generationRequestedAt is Go's own stamp (G7 part 6): it
 * is adopted, put on Node's clock, never compared.
 */
export function compareGoFinishState(
    threadId: string,
    go: GoFinishState,
    node: FinishStateNode,
    perfOffsetMs: number,
    what = 'finish state'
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
    if (go.goClock) agree.generationRequestedAt = go.generationRequestedAt - perfOffsetMs;
    else check('generationRequestedAt', go.generationRequestedAt === node.generationRequestedAt + perfOffsetMs, () => node.generationRequestedAt);
    check('autoCompactSettings', sameWire(go.autoCompactSettings, node.autoCompactSettings), () => go.autoCompactSettings);
    if (go.uiMessageIds) check('uiMessagesForCompaction', sameJSON(go.uiMessageIds, node.uiMessagesForCompaction.map(m => m.id)), () => node.uiMessagesForCompaction);
    // postGenSelections reads none of an empty list (length > 0), so absent and [] are one.
    check('effectiveToolKeys', sameJSON(go.effectiveToolKeys, node.effectiveToolKeys ?? []), () => (go.effectiveToolKeys.length > 0 ? go.effectiveToolKeys : node.effectiveToolKeys));
    check('effectiveSkillIds', sameJSON(go.effectiveSkillIds, node.effectiveSkillIds ?? []), () => (go.effectiveSkillIds.length > 0 ? go.effectiveSkillIds : node.effectiveSkillIds));
    check('usedMemories', sameJSON(go.usedMemories, node.usedMemories.map(m => ({ id: m.id, content: m.content }))), () => node.usedMemories);
    // Group 2. The provider and the tool set stay Node's objects (the key, the
    // executes); the context's scalars are Go's.
    const nodeCatalog = Object.keys(node.selectedTools ?? {});
    if (go.provider !== undefined) check('provider', sortedJSON(go.provider) === sortedJSON(goProviderShape(node.provider)), () => node.provider);
    if (go.turnVisionInput !== undefined) check('turnVisionInput', (go.turnVisionInput ?? undefined) === node.turnVisionInput, () => go.turnVisionInput ?? undefined);
    if (go.toolCatalog) check('selectedTools', sameJSON(go.toolCatalog, nodeCatalog), () => node.selectedTools);
    if (go.skillAllow !== undefined) check('skillAllow', sameJSON(go.skillAllow, node.skillAllow ?? null), () => go.skillAllow ?? node.skillAllow);
    if (mismatch.length === 0) console.log(`[GoPrepare] thread ${threadId}: ${what} agrees with Go`);
    else {
        for (const name of mismatch) {
            const detail =
                name === 'systemPrompt'
                    ? firstDifference(go.systemPrompt, node.systemPrompt)
                    : name === 'generationRequestedAt'
                      ? `go ${go.generationRequestedAt}, node ${node.generationRequestedAt + perfOffsetMs}`
                      : name === 'uiMessagesForCompaction'
                        ? `go ${go.uiMessageIds?.length} ids, node ${node.uiMessagesForCompaction.length}`
                        : name === 'selectedTools'
                          ? firstDifference((go.toolCatalog ?? []).join(','), nodeCatalog.join(','))
                          : name === 'provider'
                            ? firstDifference(sortedJSON(go.provider), sortedJSON(goProviderShape(node.provider)))
                            : name === 'turnVisionInput' || name === 'skillAllow'
                              ? `go ${JSON.stringify((go as unknown as Record<string, unknown>)[name])}, node ${JSON.stringify((node as unknown as Record<string, unknown>)[name])}`
                              : '';
            console.warn(`[GoPrepare] mismatch ${what} ${name}, thread ${threadId}${detail ? `: ${detail}` : ''}`);
        }
    }
    return { agree, mismatch };
}

/**
 * G7 step 5, group 3: a step post's state (the model recordStreamError's
 * rejection ledger reads, and the hash Node binds thinking signatures to when
 * Go sent no systemHash) against the prepared request's. Logs a mismatch per
 * field; returns whether every field Go sent agrees.
 */
export function compareGoStepState(threadId: string, v: unknown, node: { modelId: string; systemHash: () => string }): boolean {
    if (typeof v !== 'object' || v === null || Array.isArray(v)) {
        console.warn(`[GoPrepare] mismatch step state wire, thread ${threadId}: unreadable`);
        return false;
    }
    const r = v as Record<string, unknown>;
    let agrees = true;
    if (r.modelId !== node.modelId) {
        agrees = false;
        console.warn(`[GoPrepare] mismatch step state modelId, thread ${threadId}: go ${JSON.stringify(r.modelId)}, node ${JSON.stringify(node.modelId)}`);
    }
    if (r.systemHash !== undefined && r.systemHash !== node.systemHash()) {
        agrees = false;
        console.warn(`[GoPrepare] mismatch step state systemHash, thread ${threadId}`);
    }
    return agrees;
}
