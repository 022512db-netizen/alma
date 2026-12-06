/**
 * Reference provider registry (main process).
 *
 * One provider per kind. The registry fans `search` out to every provider (or
 * a kind subset), resolves URIs with a short in-memory cache, and stays free
 * of Express/WS concerns so both the HTTP API and the generation pipeline can
 * call it directly.
 */
import {
    REFERENCE_KINDS,
    REFERENCE_KIND_META,
    parseReferenceUri,
    type ReferenceCandidate,
    type ReferenceKind,
    type ReferenceUri,
    type ResolvedReference,
} from '../../shared/lib/references/core';

export interface ReferenceContext {
    timeZone?: string;
    /** Thread the caller is operating in (scopes files, plans, missions, snippets). */
    threadId?: string | null;
    /** Explicit workspace override (picker on a thread that already knows its workspace). */
    workspaceId?: string | null;
    /** The client's UI language (?lang=), for the picker's own words. */
    language?: string;
}

export interface SearchOptions {
    limit?: number;
    favoritesOnly?: boolean;
    /** Empty query = "browse": providers return their most relevant defaults. */
    query: string;
}

export interface ResolveOptions {
    /** Include the full body (transcripts, file contents…). */
    full?: boolean;
}

export interface ReferenceProvider {
    kind: ReferenceKind;
    search(options: SearchOptions, ctx: ReferenceContext): Promise<ReferenceCandidate[]>;
    resolve(ref: ReferenceUri, options: ResolveOptions, ctx: ReferenceContext): Promise<ResolvedReference | null>;
}

const providers = new Map<ReferenceKind, ReferenceProvider>();

export function registerReferenceProvider(provider: ReferenceProvider): void {
    providers.set(provider.kind, provider);
}

export function getReferenceProvider(kind: ReferenceKind): ReferenceProvider | undefined {
    return providers.get(kind);
}

export function listReferenceKinds(): Array<{
    kind: ReferenceKind;
    label: string;
    prefixes: string[];
    order: number;
    scope: 'thread' | 'project' | 'global';
    available: boolean;
}> {
    return REFERENCE_KINDS.map(kind => ({
        kind,
        label: REFERENCE_KIND_META[kind].label,
        prefixes: REFERENCE_KIND_META[kind].prefixes,
        order: REFERENCE_KIND_META[kind].order,
        scope: REFERENCE_KIND_META[kind].scope,
        available: providers.has(kind),
    })).sort((a, b) => a.order - b.order);
}

const DEFAULT_PER_KIND_LIMIT = 8;
const PROVIDER_TIMEOUT_MS = 2500;

function withTimeout<T>(p: Promise<T>, ms: number, fallback: T): Promise<T> {
    return new Promise<T>(resolve => {
        const timer = setTimeout(() => resolve(fallback), ms);
        p.then(
            v => {
                clearTimeout(timer);
                resolve(v);
            },
            () => {
                clearTimeout(timer);
                resolve(fallback);
            }
        );
    });
}

/**
 * Search across kinds. Results are grouped by kind (picker order) and each
 * group is capped; within a group the provider's own ranking is kept.
 */
export async function searchReferences(
    options: { query: string; kinds?: ReferenceKind[]; limitPerKind?: number; limit?: number; favoritesOnly?: boolean },
    ctx: ReferenceContext
): Promise<ReferenceCandidate[]> {
    const requestedKinds = options.favoritesOnly
        ? (['thread'] as ReferenceKind[])
        : options.kinds && options.kinds.length > 0
          ? options.kinds
          : [...REFERENCE_KINDS];
    const kinds = requestedKinds.filter(k => providers.has(k));
    const perKind = options.limitPerKind ?? (options.kinds && options.kinds.length === 1 ? 40 : DEFAULT_PER_KIND_LIMIT);
    const query = options.query.trim();
    const results = await Promise.all(
        kinds.map(async kind => {
            const provider = providers.get(kind)!;
            const hits = await withTimeout(
                provider.search({ query, limit: perKind, favoritesOnly: options.favoritesOnly }, ctx).catch(err => {
                    console.warn(`[References] search(${kind}) failed:`, err instanceof Error ? err.message : err);
                    return [] as ReferenceCandidate[];
                }),
                PROVIDER_TIMEOUT_MS,
                []
            );
            return hits.slice(0, perKind).map(h => ({ ...h, kind }));
        })
    );
    // Relevance-first when searching: an exact/substring hit in ANY kind must
    // outrank a weak (subsequence) hit in a lower-ordered kind — otherwise a
    // stray task always sits above the message that literally contains the
    // query. Kind order is only the primary key in browse mode (empty query),
    // where every candidate scores the same and grouping is what matters.
    const kindOrder = (k: ReferenceKind) => REFERENCE_KIND_META[k].order;
    const flat = query
        ? results.flat().sort((a, b) => (b.score ?? 0) - (a.score ?? 0) || kindOrder(a.kind) - kindOrder(b.kind))
        : results.flat().sort((a, b) => kindOrder(a.kind) - kindOrder(b.kind) || (b.score ?? 0) - (a.score ?? 0));
    return typeof options.limit === 'number' ? flat.slice(0, options.limit) : flat;
}

interface CacheEntry {
    at: number;
    value: ResolvedReference | null;
}
const resolveCache = new Map<string, CacheEntry>();
const RESOLVE_CACHE_TTL_MS = 3000;

export async function resolveReference(uri: string, options: ResolveOptions = {}, ctx: ReferenceContext = {}): Promise<ResolvedReference | null> {
    const ref = parseReferenceUri(uri);
    if (!ref) return null;
    const provider = providers.get(ref.kind);
    if (!provider) {
        return { uri: ref.uri, kind: ref.kind, id: ref.id, exists: false, title: ref.id, summary: `No resolver registered for kind "${ref.kind}".` };
    }
    const cacheKey = `${ref.uri}|${options.full ? 'full' : 'card'}|${ctx.threadId ?? ''}`;
    const cached = resolveCache.get(cacheKey);
    if (cached && Date.now() - cached.at < RESOLVE_CACHE_TTL_MS) return cached.value;
    let value: ResolvedReference | null;
    try {
        value = await provider.resolve(ref, options, ctx);
    } catch (err) {
        console.warn(`[References] resolve(${ref.uri}) failed:`, err instanceof Error ? err.message : err);
        value = {
            uri: ref.uri,
            kind: ref.kind,
            id: ref.id,
            exists: false,
            title: ref.id,
            summary: `Resolve failed: ${err instanceof Error ? err.message : String(err)}`,
        };
    }
    if (!value) {
        value = {
            uri: ref.uri,
            kind: ref.kind,
            id: ref.id,
            exists: false,
            title: ref.id,
            summary: 'This object no longer exists (deleted, renamed or moved).',
        };
    }
    resolveCache.set(cacheKey, { at: Date.now(), value });
    if (resolveCache.size > 500) {
        const oldest = resolveCache.keys().next().value;
        if (oldest) resolveCache.delete(oldest);
    }
    return value;
}

export async function resolveReferences(uris: string[], options: ResolveOptions = {}, ctx: ReferenceContext = {}): Promise<ResolvedReference[]> {
    const unique = Array.from(new Set(uris));
    const out = await Promise.all(unique.map(u => resolveReference(u, options, ctx)));
    return out.filter((r): r is ResolvedReference => Boolean(r));
}

export function invalidateResolveCache(prefix?: string): void {
    if (!prefix) {
        resolveCache.clear();
        return;
    }
    for (const key of resolveCache.keys()) if (key.startsWith(prefix)) resolveCache.delete(key);
}

// ---------------------------------------------------------------------------
// Small helpers shared by providers
// ---------------------------------------------------------------------------

/** Cheap subsequence/substring scorer. 0 = no match. */
export function fuzzyScore(query: string, ...fields: Array<string | null | undefined>): number {
    const q = query.trim().toLowerCase();
    if (!q) return 1;
    let best = 0;
    // Earlier fields are the object's own name/id; later ones are descriptive
    // text. A prefix hit on a description must never outrank a prefix hit on a
    // name ("refer" → skill "references" beats skill whose blurb starts with
    // "Reference for…").
    fields.forEach((raw, index) => {
        if (!raw) return;
        const weight = index === 0 ? 1 : index === 1 ? 0.9 : 0.6;
        const f = raw.toLowerCase();
        let score = 0;
        if (f === q) score = 100;
        else if (f.startsWith(q)) score = 80;
        else if (f.includes(q)) score = 60 - Math.min(30, f.indexOf(q));
        else {
            // subsequence match: every query char appears in order
            let qi = 0;
            for (let i = 0; i < f.length && qi < q.length; i++) if (f[i] === q[qi]) qi++;
            if (qi === q.length) score = 20;
        }
        if (score === 0) {
            // Term fallback: an intent-style query ("随机换主题", "check all
            // servers") rarely matches whole; score by how many of its terms
            // land. Latin terms are whitespace words; CJK runs contribute
            // bigrams ("随机换主题" → 随机/机换/换主/主题, of which 随机+主题 hit).
            const terms: string[] = [];
            for (const w of q.split(/\s+/)) {
                if (!w) continue;
                if (/[㐀-鿿]/.test(w)) {
                    if (w.length === 1) terms.push(w);
                    for (let i = 0; i + 1 < w.length; i++) terms.push(w.slice(i, i + 2));
                } else if (w.length >= 2) {
                    terms.push(w);
                }
            }
            if (terms.length >= 2) {
                const hits = terms.filter(t => f.includes(t)).length;
                const ratio = hits / terms.length;
                // Two real hits or a solid ratio; keep it below prefix scores.
                if (hits >= 2 || ratio >= 0.5) score = 10 + 30 * ratio;
            }
        }
        best = Math.max(best, score * weight);
    });
    return best;
}

export function rankCandidates<T extends { score?: number }>(items: T[], limit: number): T[] {
    return items
        .filter(i => (i.score ?? 0) > 0)
        .sort((a, b) => (b.score ?? 0) - (a.score ?? 0))
        .slice(0, limit);
}

export function clip(text: string | null | undefined, max: number): string {
    const t = (text || '').replace(/\s+/g, ' ').trim();
    return t.length > max ? t.slice(0, max - 1).trimEnd() + '…' : t;
}
