import type { APIServerInfo } from '@/types';
import { fetchWithTimeout } from './fetchWithTimeout';
import type {
    ReferenceBacklink,
    ReferenceCandidate,
    ReferenceGraphEdge,
    ReferenceGraphNode,
    ReferenceKind,
    ResolvedReference,
    ScratchReference,
    ScratchReferenceKind,
    ScratchReferencePayload,
} from '@/lib/references/core';
import type { TimeExpressionClue } from '@/lib/references/timeClues';

export interface TimeClueResult {
    clues: Array<
        TimeExpressionClue & {
            id: string;
            threadId: string;
            threadTitle: string;
            sourceUri: string;
            threadUri: string;
            originalSentAt: string;
            originalTimeZone: string;
            seen: boolean;
            /** Set on a member's machine for a team post that @-addressed them; the source lives on the host. */
            team?: { threadId: string; slotId: string; channelTitle: string; author: string };
        }
    >;
    /** One-shot scheduled tasks due in the range, read live from the job list
     * (first page only). Recurring jobs are never listed. */
    scheduled: Array<{
        id: string;
        jobId: string;
        uri: string;
        name: string;
        dueAt: string;
        date: string;
        endDate: null;
        time: string;
        fired: boolean;
        threadId: string | null;
        threadTitle: string | null;
        threadUri: string | null;
    }>;
    unread: number;
    hasMore: boolean;
    nextOffset: number | null;
    coverage: string;
    allHistoryIndexed: false;
}

export interface ReferenceKindInfo {
    kind: ReferenceKind;
    label: string;
    prefixes: string[];
    order: number;
    scope: 'thread' | 'project' | 'global';
    available: boolean;
}

export interface ReferenceSnippetCreated {
    uri: string;
    id: string;
}

export interface ReferenceSnippetRenamed extends ReferenceSnippetCreated {
    title: string | null;
}

export interface SnippetFromTurnsResult {
    uri: string;
    id: string;
    title: string;
    summaryIncluded: boolean;
    turnCount: number;
}

export interface RecipeSlot {
    key: string;
    label: string;
    filled: boolean;
}

export interface ReadyRecipe {
    id: string;
    title: string;
    description: string;
    slots: RecipeSlot[];
    extractPrompt: string;
}

export interface ReferenceRelated {
    uri: string;
    kind: ReferenceKind;
    title: string;
    exists: boolean;
    source: 'manual' | 'body';
    direction: 'out' | 'in';
    label: string | null;
}

/**
 * API client for References (双链). Mirrors /api/refs/*; the model side uses
 * the same routes through `alma ref` (skill-first), the UI uses this client.
 */
class ReferencesAPIClient {
    private baseURL: string | null = null;

    async initialize(): Promise<void> {
        if (typeof window !== 'undefined' && window.apiServer) {
            const info: APIServerInfo = await window.apiServer.getInfo();
            this.baseURL = info.baseURL;
        }
    }

    private async request<T>(endpoint: string, init?: RequestInit, timeoutMs?: number): Promise<T> {
        if (!this.baseURL) await this.initialize();
        if (!this.baseURL) throw new Error('API server not available');
        const response = await fetchWithTimeout(
            `${this.baseURL}${endpoint}`,
            {
                ...init,
                headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
            },
            timeoutMs
        );
        if (!response.ok) {
            const error = await response.json().catch(() => ({ error: 'Network error' }));
            throw new Error(error.error || `HTTP ${response.status}`);
        }
        return response.json();
    }

    async getKinds(): Promise<ReferenceKindInfo[]> {
        const r = await this.request<{ kinds: ReferenceKindInfo[] }>('/api/refs/kinds');
        return r.kinds;
    }

    async timeClues(rangeId: string, threadId?: string, offset = 0): Promise<TimeClueResult> {
        const params = new URLSearchParams({ rangeId, offset: String(offset) });
        if (threadId) params.set('threadId', threadId);
        return this.request(`/api/refs/time-clues?${params}`);
    }

    async timeClueDays(rangeId: string): Promise<{ clueDays: string[]; cronDays: string[] }> {
        return this.request(`/api/refs/time-clues/days?${new URLSearchParams({ rangeId })}`);
    }

    async markTimeCluesSeen(rangeId: string, ids: string[]): Promise<void> {
        await this.request('/api/refs/time-clues/seen', { method: 'POST', body: JSON.stringify({ rangeId, ids }) });
    }

    async ignoreTimeClue(id: string): Promise<void> {
        await this.request('/api/refs/time-clues/ignore', { method: 'POST', body: JSON.stringify({ id }) });
    }

    async indexTime(threadId: string, offset: number, chunkOffset: number): Promise<{ nextOffset: number | null; nextChunkOffset: number | null }> {
        return this.request('/api/refs/time-index', { method: 'POST', body: JSON.stringify({ threadId, offset, chunkOffset }) }, 45000);
    }

    async dateCalendar(rangeId: string): Promise<{
        status: string;
        hasMore?: boolean;
        error?: string;
        events: Array<{ title: string; startDate: string; endDate: string; calendar?: string; identifier?: string; isAllDay: boolean }>;
    }> {
        return this.request(`/api/refs/date-calendar?rangeId=${encodeURIComponent(rangeId)}`);
    }

    async search(params: {
        query: string;
        kinds?: ReferenceKind[];
        threadId?: string | null;
        workspaceId?: string | null;
        limit?: number;
        limitPerKind?: number;
        favoritesOnly?: boolean;
    }): Promise<ReferenceCandidate[]> {
        const qs = new URLSearchParams();
        qs.set('q', params.query);
        qs.set('timeZone', Intl.DateTimeFormat().resolvedOptions().timeZone);
        if (params.kinds?.length) qs.set('kinds', params.kinds.join(','));
        if (params.threadId) qs.set('threadId', params.threadId);
        if (params.workspaceId) qs.set('workspaceId', params.workspaceId);
        if (params.limit) qs.set('limit', String(params.limit));
        if (params.limitPerKind) qs.set('limitPerKind', String(params.limitPerKind));
        if (params.favoritesOnly) qs.set('favoritesOnly', 'true');
        const r = await this.request<{ results: ReferenceCandidate[] }>(`/api/refs/search?${qs.toString()}`);
        return r.results;
    }

    async resolve(uri: string, options?: { full?: boolean; threadId?: string | null }): Promise<ResolvedReference> {
        const qs = new URLSearchParams({ uri });
        if (options?.full) qs.set('full', '1');
        if (options?.threadId) qs.set('threadId', options.threadId);
        return this.request<ResolvedReference>(`/api/refs/resolve?${qs.toString()}`);
    }

    async resolveMany(uris: string[], options?: { full?: boolean; threadId?: string | null }): Promise<ResolvedReference[]> {
        if (uris.length === 0) return [];
        const r = await this.request<{ results: ResolvedReference[] }>('/api/refs/resolve', {
            method: 'POST',
            body: JSON.stringify({ uris, full: options?.full ?? false, threadId: options?.threadId ?? undefined }),
        });
        return r.results;
    }

    async backlinks(uri: string, limit = 50): Promise<ReferenceBacklink[]> {
        const r = await this.request<{ backlinks: ReferenceBacklink[] }>(`/api/refs/backlinks?uri=${encodeURIComponent(uri)}&limit=${limit}`);
        return r.backlinks;
    }

    async backlinkCounts(uris: string[]): Promise<Record<string, number>> {
        if (uris.length === 0) return {};
        const r = await this.request<{ counts: Record<string, number> }>('/api/refs/backlink-counts', { method: 'POST', body: JSON.stringify({ uris }) });
        return r.counts;
    }

    async outlinks(uri: string): Promise<Array<{ uri: string; kind: ReferenceKind; label: string | null }>> {
        const r = await this.request<{ outlinks: Array<{ uri: string; kind: ReferenceKind; label: string | null }> }>(
            `/api/refs/outlinks?uri=${encodeURIComponent(uri)}`
        );
        return r.outlinks;
    }

    async related(uri: string): Promise<ReferenceRelated[]> {
        const r = await this.request<{ related: ReferenceRelated[] }>(`/api/refs/related?uri=${encodeURIComponent(uri)}`);
        return r.related;
    }

    async link(fromUri: string, toUri: string, label?: string | null): Promise<void> {
        await this.request('/api/refs/link', { method: 'POST', body: JSON.stringify({ fromUri, toUri, label: label ?? null }) });
    }

    async unlink(fromUri: string, toUri: string): Promise<void> {
        await this.request('/api/refs/unlink', { method: 'POST', body: JSON.stringify({ fromUri, toUri }) });
    }

    async graph(uri: string, depth = 1, threadId?: string | null): Promise<{ nodes: ReferenceGraphNode[]; edges: ReferenceGraphEdge[] }> {
        const qs = new URLSearchParams({ uri, depth: String(depth) });
        if (threadId) qs.set('threadId', threadId);
        return this.request(`/api/refs/graph?${qs.toString()}`);
    }

    async recent(limit = 20, kind?: ReferenceKind): Promise<Array<{ uri: string; kind: ReferenceKind; label: string | null; count: number; lastAt: string }>> {
        const qs = new URLSearchParams({ limit: String(limit) });
        if (kind) qs.set('kind', kind);
        const r = await this.request<{ items: Array<{ uri: string; kind: ReferenceKind; label: string | null; count: number; lastAt: string }> }>(
            `/api/refs/recent?${qs.toString()}`
        );
        return r.items;
    }

    async createSnippet(input: { threadId: string; messageId?: string | null; text: string; title?: string | null }): Promise<ReferenceSnippetCreated> {
        return this.request<ReferenceSnippetCreated>('/api/refs/snippets', { method: 'POST', body: JSON.stringify(input) });
    }

    /** Translate selection segments (one per block) into `target`; same order and count back. */
    async translateSegments(segments: string[], target: string): Promise<string[]> {
        const result = await this.request<{ translations: string[] }>(
            '/api/refs/translate',
            { method: 'POST', body: JSON.stringify({ segments, target }) },
            60000
        );
        return result.translations;
    }

    async createSnippetFromTurns(input: {
        threadId: string;
        anchorMessageIds: string[];
        title?: string | null;
        aiTitle?: boolean;
        aiSummary?: boolean;
    }): Promise<SnippetFromTurnsResult> {
        return this.request<SnippetFromTurnsResult>('/api/refs/snippets/from-turns', { method: 'POST', body: JSON.stringify(input) });
    }

    async renameSnippet(id: string, title: string | null): Promise<ReferenceSnippetRenamed> {
        return this.request<ReferenceSnippetRenamed>(`/api/refs/snippets/${encodeURIComponent(id)}`, {
            method: 'PATCH',
            body: JSON.stringify({ title }),
        });
    }

    async getRecipes(threadId: string): Promise<{ open: ReadyRecipe[]; all: Array<{ id: string; title: string; slots: RecipeSlot[] }> }> {
        return this.request(`/api/refs/recipes?threadId=${encodeURIComponent(threadId)}`);
    }

    async setRecipeState(threadId: string, recipeId: string, state: 'dismissed' | 'extracted'): Promise<void> {
        await this.request('/api/refs/recipes/state', { method: 'POST', body: JSON.stringify({ threadId, recipeId, state }) });
    }

    async deleteSnippet(id: string): Promise<void> {
        await this.request(`/api/refs/snippets/${encodeURIComponent(id)}`, { method: 'DELETE' });
    }

    // Temporary references (「加入参考」).
    async listScratch(): Promise<ScratchReference[]> {
        const r = await this.request<{ items: ScratchReference[] }>('/api/refs/scratch');
        return r.items;
    }

    async createScratch(input: {
        kind: ScratchReferenceKind;
        label?: string | null;
        payload: ScratchReferencePayload;
        threadId?: string | null;
        workspaceId?: string | null;
    }): Promise<ScratchReference> {
        return this.request<ScratchReference>('/api/refs/scratch', { method: 'POST', body: JSON.stringify(input) });
    }

    async deleteScratch(id: string): Promise<void> {
        await this.request(`/api/refs/scratch/${encodeURIComponent(id)}`, { method: 'DELETE' });
    }

    async promoteScratch(id: string, threadId?: string | null): Promise<{ uri: string; label: string; scratch: ScratchReference }> {
        return this.request(`/api/refs/scratch/${encodeURIComponent(id)}/promote`, { method: 'POST', body: JSON.stringify({ threadId: threadId ?? null }) });
    }

    async open(uri: string, threadId?: string | null): Promise<void> {
        await this.request('/api/refs/open', { method: 'POST', body: JSON.stringify({ uri, threadId: threadId ?? null }) });
    }
}

export const referencesApiClient = new ReferencesAPIClient();
