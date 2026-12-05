/**
 * Reference links — the "backlink" half of 双链.
 *
 * Every persisted message is scanned for `@[label](alma://…)` tokens and the
 * edges are written to `reference_links` with the message as `from`. Because
 * a message is addressed by slot, the edge survives edits: re-indexing the
 * new version of a slot replaces the old version's edges (same from_uri).
 */
import type { UIMessage } from 'ai';
import { databaseService, type ReferenceLinkRow } from '../database-sqlite';
import type { ChatMessage } from '../database-schema';
import {
    extractInlineReferences,
    formatMessageUri,
    formatReferenceUri,
    parseReferenceUri,
    stripInlineReferences,
    type ReferenceBacklink,
    type ReferenceGraphEdge,
    type ReferenceGraphNode,
    type ReferenceKind,
} from '../../shared/lib/references/core';
import { uiMessageText } from './messageText';
import { skillsManager } from '../skills/skillsManager';
import { getManagedAgentsSettings } from '../tools/managedAgents';
import { resolveReferences } from './registry';
import { clip } from './registry';

export interface IndexedMessageRefs {
    fromUri: string;
    uris: string[];
}

/** Scan a stored message and (re)write its outgoing links. Cheap no-op when it has none and had none. */
export function indexMessageReferences(message: Pick<ChatMessage, 'id' | 'threadId' | 'slotId' | 'message'>): IndexedMessageRefs {
    const slotId = message.slotId || message.id;
    const fromUri = formatMessageUri(message.threadId, slotId);
    const text = uiMessageText(message.message as UIMessage);
    const tokens = extractInlineReferences(text);
    const byUri = new Map<string, { kind: string; label: string }>();
    for (const t of tokens) {
        // Self-references are noise (a message pointing at its own slot).
        if (t.ref.uri === fromUri) continue;
        if (!byUri.has(t.ref.uri)) byUri.set(t.ref.uri, { kind: t.ref.kind, label: t.label });
    }
    try {
        if (byUri.size === 0) {
            databaseService.deleteReferenceLinksForMessage(message.id);
            // An edited slot version with refs removed: also clear by from_uri.
            databaseService.replaceReferenceLinks(
                { fromUri, threadId: message.threadId, messageId: message.id, slotId, role: (message.message as UIMessage).role },
                []
            );
        } else {
            databaseService.replaceReferenceLinks(
                { fromUri, threadId: message.threadId, messageId: message.id, slotId, role: (message.message as UIMessage).role },
                Array.from(byUri.entries()).map(([toUri, v]) => ({ toUri, toKind: v.kind, label: v.label }))
            );
        }
    } catch (err) {
        console.warn('[References] indexMessageReferences failed:', err instanceof Error ? err.message : err);
    }
    return { fromUri, uris: Array.from(byUri.keys()) };
}

function excerptAround(text: string, toUri: string, radius = 90): string {
    const tokens = extractInlineReferences(text);
    const hit = tokens.find(t => t.ref.uri === toUri);
    const plain = stripInlineReferences(text);
    if (!hit) return clip(plain, radius * 2);
    // Recompute the hit position in the stripped text: strip everything before the hit and measure.
    const before = stripInlineReferences(text.slice(0, hit.start));
    const start = Math.max(0, before.length - radius);
    const end = Math.min(plain.length, before.length + hit.label.length + 1 + radius);
    return `${start > 0 ? '…' : ''}${plain.slice(start, end).replace(/\s+/g, ' ').trim()}${end < plain.length ? '…' : ''}`;
}

function rowToBacklink(row: ReferenceLinkRow, toUri: string, threadTitles: Map<string, string>): ReferenceBacklink | null {
    if (!row.thread_id || !row.slot_id) return null;
    const message = databaseService.resolveMessageBySlot(row.thread_id, row.slot_id);
    const text = message ? uiMessageText(message.message) : '';
    return {
        fromUri: row.from_uri,
        threadId: row.thread_id,
        threadTitle: threadTitles.get(row.thread_id),
        messageId: message?.id ?? row.message_id ?? '',
        slotId: row.slot_id,
        role: row.role ?? message?.message.role ?? 'user',
        excerpt: message ? excerptAround(text, toUri) : '(message no longer exists)',
        createdAt: message?.createdAt ?? row.created_at,
    };
}

/** Who mentions `uri`. Newest first, dead rows filtered. */
export function getBacklinks(uri: string, limit = 50): ReferenceBacklink[] {
    const ref = parseReferenceUri(uri);
    const canonical = ref?.uri ?? uri;
    const rows = databaseService.getReferenceBacklinks(canonical, limit);
    const threadTitles = new Map<string, string>();
    for (const r of rows) {
        if (r.thread_id && !threadTitles.has(r.thread_id)) {
            const t = databaseService.getThreadById(r.thread_id);
            if (t) threadTitles.set(r.thread_id, t.title);
        }
    }
    return rows.map(r => rowToBacklink(r, canonical, threadTitles)).filter((b): b is ReferenceBacklink => Boolean(b));
}

/** What a message (by slot URI) mentions. */
export function getOutlinks(fromUri: string): Array<{ uri: string; kind: string; label: string | null }> {
    const ref = parseReferenceUri(fromUri);
    const canonical = ref?.uri ?? fromUri;
    return databaseService.getReferenceOutlinks(canonical).map(r => ({ uri: r.to_uri, kind: r.to_kind, label: r.label }));
}

/**
 * Neighbourhood graph around a URI: the node itself, everything it mentions
 * (if it is a message), everyone who mentions it, and — at depth 2 — what
 * those mentioning messages also mention (co-references, the "related" set).
 */
export async function getReferenceGraph(
    uri: string,
    depth = 1,
    ctx?: { threadId?: string | null }
): Promise<{ nodes: ReferenceGraphNode[]; edges: ReferenceGraphEdge[] }> {
    const ref = parseReferenceUri(uri);
    if (!ref) return { nodes: [], edges: [] };
    const edges: ReferenceGraphEdge[] = [];
    const uris = new Set<string>([ref.uri]);
    const frontier: string[] = [ref.uri];
    for (let d = 0; d < Math.max(1, Math.min(depth, 3)); d++) {
        const next: string[] = [];
        for (const u of frontier) {
            for (const row of databaseService.getReferenceBacklinks(u, 100)) {
                edges.push({ from: row.from_uri, to: row.to_uri, threadId: row.thread_id ?? '', messageId: row.message_id ?? '', createdAt: row.created_at });
                if (!uris.has(row.from_uri)) {
                    uris.add(row.from_uri);
                    next.push(row.from_uri);
                }
            }
            for (const row of databaseService.getReferenceOutlinks(u)) {
                edges.push({ from: row.from_uri, to: row.to_uri, threadId: row.thread_id ?? '', messageId: row.message_id ?? '', createdAt: row.created_at });
                if (!uris.has(row.to_uri)) {
                    uris.add(row.to_uri);
                    next.push(row.to_uri);
                }
            }
            if (uris.size > 300) break;
        }
        frontier.splice(0, frontier.length, ...next);
        if (frontier.length === 0) break;
    }
    const resolved = await resolveReferences(Array.from(uris), {}, { threadId: ctx?.threadId ?? null });
    const nodes: ReferenceGraphNode[] = resolved.map(r => ({ uri: r.uri, kind: r.kind, title: r.title, exists: r.exists }));
    // dedupe edges
    const seen = new Set<string>();
    const uniqueEdges = edges.filter(e => {
        const k = `${e.from}→${e.to}`;
        if (seen.has(k)) return false;
        seen.add(k);
        return true;
    });
    return { nodes, edges: uniqueEdges };
}

/** Re-index every message of a thread (used after imports / migrations). */
export function reindexThreadReferences(threadId: string): number {
    const messages = databaseService.getMessagesByThreadId(threadId);
    let count = 0;
    for (const m of messages) {
        const { uris } = indexMessageReferences(m);
        count += uris.length;
    }
    return count;
}

/**
 * Related objects around a uri: the manual (user-asserted) and body-authored
 * edges in either direction, resolved to cards. This is the "sibling" side of
 * 双链 — object↔object relationships that don't run through a message.
 */
export async function getRelated(
    uri: string,
    ctx?: { threadId?: string | null }
): Promise<
    Array<{ uri: string; kind: ReferenceKind; title: string; exists: boolean; source: 'manual' | 'body'; direction: 'out' | 'in'; label: string | null }>
> {
    const ref = parseReferenceUri(uri);
    const canonical = ref?.uri ?? uri;
    const rows = databaseService.getRelatedReferenceLinks(canonical);
    if (rows.length === 0) return [];
    const otherUris = Array.from(new Set(rows.map(r => (r.from_uri === canonical ? r.to_uri : r.from_uri))));
    const resolved = await resolveReferences(otherUris, {}, { threadId: ctx?.threadId ?? null });
    const byUri = new Map(resolved.map(r => [r.uri, r]));
    const seen = new Set<string>();
    const out: Array<{
        uri: string;
        kind: ReferenceKind;
        title: string;
        exists: boolean;
        source: 'manual' | 'body';
        direction: 'out' | 'in';
        label: string | null;
    }> = [];
    for (const r of rows) {
        const other = r.from_uri === canonical ? r.to_uri : r.from_uri;
        const key = `${other}|${r.source}`;
        if (seen.has(key)) continue;
        seen.add(key);
        const card = byUri.get(other);
        out.push({
            uri: other,
            kind: card?.kind ?? (r.from_uri === canonical ? (r.to_kind as ReferenceKind) : 'file'),
            title: card?.title ?? other,
            exists: card?.exists ?? false,
            source: r.source === 'manual' ? 'manual' : 'body',
            direction: r.from_uri === canonical ? 'out' : 'in',
            label: r.label,
        });
    }
    return out;
}

/** Create a manual object↔object edge. Resolves the target's kind if not given. */
export async function createManualLink(fromUri: string, toUri: string, label?: string | null): Promise<void> {
    const from = parseReferenceUri(fromUri);
    const to = parseReferenceUri(toUri);
    if (!from || !to) throw new Error('Both endpoints must be reference URIs');
    databaseService.addManualReferenceLink({ fromUri: from.uri, toUri: to.uri, toKind: to.kind, label: label ?? null });
}

export function removeManualLink(fromUri: string, toUri: string): boolean {
    const from = parseReferenceUri(fromUri);
    const to = parseReferenceUri(toUri);
    if (!from || !to) return false;
    return databaseService.deleteManualReferenceLink(from.uri, to.uri);
}

/**
 * Scan the bodies of text-bearing objects (prompt/memory/snippet/skill) for
 * outgoing reference tokens and (re)index them as source='body' edges. Cheap:
 * DB rows are SQL-prefiltered to those containing `](alma://`; skills are
 * filtered in JS. Runs at startup and on demand.
 */
export async function reindexObjectBodies(): Promise<{ prompts: number; memories: number; snippets: number; skills: number; agents: number }> {
    let prompts = 0,
        memories = 0,
        snippets = 0,
        skills = 0;
    try {
        for (const row of databaseService.getPromptsWithReferenceTokens()) {
            databaseService.indexBodyReferences(formatReferenceUri('prompt', row.id), row.content);
            prompts++;
        }
    } catch (err) {
        console.warn('[References] prompt body reindex failed:', err instanceof Error ? err.message : err);
    }
    try {
        for (const row of databaseService.getMemoriesWithReferenceTokens()) {
            databaseService.indexBodyReferences(formatReferenceUri('memory', row.id), row.content);
            memories++;
        }
    } catch (err) {
        console.warn('[References] memory body reindex failed:', err instanceof Error ? err.message : err);
    }
    try {
        for (const row of databaseService.getSnippetsWithReferenceTokens()) {
            databaseService.indexBodyReferences(formatReferenceUri('snippet', row.id), row.text, { threadId: row.thread_id });
            snippets++;
        }
    } catch (err) {
        console.warn('[References] snippet body reindex failed:', err instanceof Error ? err.message : err);
    }
    try {
        skills = await reindexSkillBodies();
    } catch (err) {
        console.warn('[References] skill body reindex failed:', err instanceof Error ? err.message : err);
    }
    let agents = 0;
    try {
        agents = reindexAgentBodies();
    } catch (err) {
        console.warn('[References] agent body reindex failed:', err instanceof Error ? err.message : err);
    }
    return { prompts, memories, snippets, skills, agents };
}

/**
 * Index the outgoing @[..](alma://..) tokens in every skill's body. Called
 * from the startup sweep AND the skill write paths (create/update/refresh) —
 * a skill created mid-session used to stay linkless until the next restart.
 * Indexing runs even for token-free bodies so removed tokens are reaped.
 */
export async function reindexSkillBodies(): Promise<number> {
    // The startup sweep can fire before skills are loaded. Load WITHOUT a
    // workspacePath — loading with one rekeys skill ids globally (ALMA-427).
    if (skillsManager.getAllSkills().length === 0) {
        await skillsManager.loadSkills();
    }
    let count = 0;
    for (const skill of skillsManager.getAllSkills()) {
        const body = skill.content || '';
        databaseService.indexBodyReferences(formatReferenceUri('skill', skill.name), body);
        if (body.includes('](alma://')) count++;
    }
    return count;
}

/**
 * Index the outgoing tokens in every managed-agent profile prompt. Agent was
 * the one text-bearing object kind the body indexer skipped entirely. Called
 * from the startup sweep and the settings write path.
 */
export function reindexAgentBodies(): number {
    let count = 0;
    for (const profile of getManagedAgentsSettings().profiles) {
        const body = profile.prompt || '';
        databaseService.indexBodyReferences(formatReferenceUri('agent', profile.id), body);
        if (body.includes('](alma://')) count++;
    }
    return count;
}

/**
 * One-shot backfill of links for messages written before the links table
 * existed. Uses a SQL prefilter so only messages that actually contain a
 * token are loaded — never the whole corpus. Idempotent via the migrations
 * table; safe to call on every startup.
 */
const BACKFILL_MIGRATION = 'reference_links_backfill_v1';
export function backfillReferenceLinks(): { messages: number; links: number } | null {
    if (databaseService.hasNamedMigrationRun(BACKFILL_MIGRATION)) return null;
    let links = 0;
    let messages = 0;
    try {
        for (const m of databaseService.getMessagesWithReferenceTokens()) {
            messages++;
            links += indexMessageReferences(m).uris.length;
        }
        databaseService.markNamedMigrationComplete(BACKFILL_MIGRATION);
    } catch (err) {
        console.warn('[References] backfill failed:', err instanceof Error ? err.message : err);
    }
    return { messages, links };
}
