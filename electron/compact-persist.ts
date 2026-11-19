/**
 * go-bridge(compactpersist): a compaction's writes — the rows it marks
 * (updateMessageMetadata) and the indicator it adds (addMessage with
 * appendToActivePath) — made by the Go server in ONE SQLite transaction
 * (server-go/internal/threadshttp/compactpersist.go; CLAUDE.md rule 9), so
 * no reader sees rows marked compacted without the summary that replaces
 * them. The caller still runs the post-commit indexing and every broadcast
 * from the committed rows, so the frames are the ones Node always sent.
 *
 * Go says `fallback` (nothing written) for anything it would not write the
 * same; then, and whenever the bridge is off (ALMA_NODE_COMPACT_PERSIST=1 on
 * the Go side) or fails, the caller makes the writes here as before.
 */
import type { UIMessage } from 'ai';

let goUrl: { url: string; secret: string } | null = null;

export function useGoCompactPersist(url: string, secret: string): void {
    goUrl = url && secret ? { url, secret } : null;
}

export interface CompactPersistRow {
    id: string;
    message: string;
    metadata: string;
    parentId: string | null;
    slotId: string;
    depth: number;
    parentToolCallId: string | null;
}

export interface CompactPersistRequest {
    threadId: string;
    marks: Array<{ id: string; patch: Record<string, unknown> }>;
    indicator: UIMessage;
    indicatorMetadata: Record<string, unknown>;
}

/** The body Go reads: the indicator as goRowInsert builds its row. */
export function compactPersistBody(req: CompactPersistRequest): string {
    const id = `${req.threadId}--${req.indicator.id}`;
    const row: CompactPersistRow = {
        id,
        message: JSON.stringify(req.indicator),
        metadata: JSON.stringify(req.indicatorMetadata),
        parentId: null,
        slotId: id,
        depth: 0,
        parentToolCallId: null,
    };
    return JSON.stringify({
        threadId: req.threadId,
        marks: req.marks,
        indicator: { threadId: req.threadId, role: req.indicator.role, row, appendToActivePath: true, userParticipation: false },
    });
}

/**
 * The marked rows Go found to be a user participation (for their time
 * clues) once its transaction committed; null when nothing was written.
 */
export async function goCompactPersist(req: CompactPersistRequest): Promise<string[] | null> {
    const server = goUrl;
    if (!server) return null;
    const body = compactPersistBody(req);
    // JSON.stringify escapes a lone surrogate; Go's decoding would replace it.
    if (/\\ud[89a-f][0-9a-f]{2}/i.test(body)) return null;
    try {
        const res = await fetch(server.url, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', 'X-Alma-Go-Secret': server.secret },
            body,
        });
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const answer = (await res.json()) as { result?: { timeClues?: unknown }; fallback?: string };
        const clues = answer.result?.timeClues;
        if (Array.isArray(clues) && clues.every(id => typeof id === 'string')) return clues;
        console.warn(`[GoCompactPersist] thread ${req.threadId}: fallback: ${answer.fallback ?? 'no result'}`);
    } catch (err) {
        console.warn(`[GoCompactPersist] thread ${req.threadId}: bridge failed:`, err instanceof Error ? err.message : err);
    }
    return null;
}
