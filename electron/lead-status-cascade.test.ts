import { describe, expect, it } from 'vitest';
import {
    applyLeadStatusCascade,
    leadArchivePatch,
    collectLeadDescendants,
    wouldCreateLeadCycle,
    type LeadCascadeStore,
    type LeadCascadeThreadRow,
} from './lead-status-cascade';
import { sweepInactiveThreads, type AutoArchiveCandidate } from './thread-auto-archive';

function makeStore(initial: LeadCascadeThreadRow[], leadLinks: Record<string, string[]> = {}) {
    const rows = new Map<string, LeadCascadeThreadRow>();
    for (const r of initial) {
        rows.set(r.id, { ...r, metadata: r.metadata ? { ...r.metadata } : {} });
    }
    const busy = new Set<string>();
    const store: LeadCascadeStore = {
        getThread: id => rows.get(id) ?? null,
        childIdsByParentMeta: parentId => {
            const out: string[] = [];
            for (const r of rows.values()) {
                if (r.metadata?.leadParentId === parentId) out.push(r.id);
            }
            return out;
        },
        childIdsByLeadStore: parentId => leadLinks[parentId] ?? [],
        isGenerating: id => busy.has(id),
        patchMetadata: (id, patch) => {
            const cur = rows.get(id);
            if (!cur) return null;
            const nextMeta: Record<string, unknown> = { ...(cur.metadata ?? {}) };
            for (const [k, v] of Object.entries(patch)) {
                if (v === null) delete nextMeta[k];
                else nextMeta[k] = v;
            }
            const next = { ...cur, metadata: nextMeta };
            rows.set(id, next);
            return next;
        },
    };
    return { rows, busy, store };
}

describe('lead-status-cascade', () => {
    it('cascades done to multi-level Lead descendants and skips already-archived children', () => {
        const { rows, store } = makeStore(
            [
                { id: 'lead', metadata: { gtdStatus: 'done' } },
                { id: 'k1', metadata: { gtdStatus: 'inbox', leadParentId: 'lead' } },
                { id: 'k2', metadata: { gtdStatus: 'todo', leadParentId: 'lead' } },
                { id: 'k3', metadata: { gtdStatus: 'archived', leadParentId: 'lead' } },
                { id: 'gk1', metadata: { gtdStatus: 'in_progress', leadParentId: 'k1' } },
                { id: 'legacy', metadata: { gtdStatus: 'inbox' } }, // linked only in leads.json
                { id: 'other', metadata: { gtdStatus: 'inbox' } },
            ],
            { lead: ['legacy'] }
        );

        const updated = applyLeadStatusCascade('lead', 'inbox', 'done', store);
        expect(updated.map(r => (r as LeadCascadeThreadRow).id).sort()).toEqual(['gk1', 'k1', 'k2', 'legacy']);
        expect(rows.get('k1')?.metadata?.gtdStatus).toBe('done');
        expect(rows.get('k1')?.metadata?.leadStatusCascade).toEqual({ by: 'lead', to: 'done', from: 'inbox' });
        expect(rows.get('k2')?.metadata?.gtdStatus).toBe('done');
        expect(rows.get('k2')?.metadata?.leadStatusCascade).toEqual({ by: 'lead', to: 'done', from: 'todo' });
        expect(rows.get('gk1')?.metadata?.gtdStatus).toBe('done');
        expect(rows.get('gk1')?.metadata?.leadStatusCascade).toEqual({ by: 'lead', to: 'done', from: 'in_progress' });
        expect(rows.get('k3')?.metadata?.gtdStatus).toBe('archived'); // not downgraded
        expect(rows.get('other')?.metadata?.gtdStatus).toBe('inbox');
    });

    it('restores only children cascaded by the parent on Undo and respects manual child edits', () => {
        const { rows, store } = makeStore([
            { id: 'lead', metadata: { gtdStatus: 'done' } },
            { id: 'k1', metadata: { gtdStatus: 'inbox', leadParentId: 'lead' } },
            { id: 'k2', metadata: { gtdStatus: 'todo', leadParentId: 'lead' } },
            { id: 'k3', metadata: { gtdStatus: 'done', leadParentId: 'lead' } }, // already done before parent
        ]);

        applyLeadStatusCascade('lead', 'inbox', 'done', store);
        expect(rows.get('k1')?.metadata?.gtdStatus).toBe('done');
        expect(rows.get('k2')?.metadata?.gtdStatus).toBe('done');

        // User manually moves k2 to in_progress (clears cascade provenance).
        store.patchMetadata('k2', { gtdStatus: 'in_progress', leadStatusCascade: null });

        // Parent undone back to inbox.
        const restored = applyLeadStatusCascade('lead', 'done', 'inbox', store);
        expect(restored.map(r => (r as LeadCascadeThreadRow).id)).toEqual(['k1']);
        expect(rows.get('k1')?.metadata?.gtdStatus).toBe('inbox');
        expect(rows.get('k1')?.metadata?.leadStatusCascade).toBeUndefined();
        expect(rows.get('k2')?.metadata?.gtdStatus).toBe('in_progress'); // untouched
        expect(rows.get('k3')?.metadata?.gtdStatus).toBe('done'); // untouched
    });

    it('cascades archived while skipping generating children, and restores cleanly on Unarchive', () => {
        const { rows, busy, store } = makeStore([
            { id: 'lead', metadata: { gtdStatus: 'archived' } },
            { id: 'k1', metadata: { gtdStatus: 'todo', leadParentId: 'lead' } },
            { id: 'k2', metadata: { gtdStatus: 'inbox', leadParentId: 'lead' } },
        ]);
        busy.add('k2');

        const archived = applyLeadStatusCascade('lead', 'inbox', 'archived', store);
        expect(archived.map(r => (r as LeadCascadeThreadRow).id)).toEqual(['k1']);
        expect(rows.get('k1')?.metadata).toMatchObject({
            gtdStatus: 'archived',
            archivedFrom: 'todo',
            leadStatusCascade: { by: 'lead', to: 'archived', from: 'todo' },
        });
        expect(rows.get('k2')?.metadata?.gtdStatus).toBe('inbox'); // still generating

        const restored = applyLeadStatusCascade('lead', 'archived', 'inbox', store);
        expect(restored.map(r => (r as LeadCascadeThreadRow).id)).toEqual(['k1']);
        expect(rows.get('k1')?.metadata?.gtdStatus).toBe('todo');
        expect(rows.get('k1')?.metadata?.archivedFrom).toBeUndefined();
        expect(rows.get('k1')?.metadata?.leadStatusCascade).toBeUndefined();
    });

    it('guards against cycles in collectLeadDescendants and wouldCreateLeadCycle', () => {
        const { store } = makeStore([
            { id: 'a', metadata: { leadParentId: 'b' } },
            { id: 'b', metadata: { leadParentId: 'a' } },
        ]);
        expect(collectLeadDescendants('a', store)).toEqual(['b']);
        expect(wouldCreateLeadCycle('a', 'b', id => (id === 'b' ? 'a' : null))).toBe(true);
        expect(wouldCreateLeadCycle('c', 'a', () => null)).toBe(false);
    });

    it('auto-archive cascades archived to Lead children via sweepInactiveThreads', () => {
        const now = new Date('2026-12-15T12:00:00.000Z');
        const old = '2026-12-01T00:00:00.000Z';
        const { rows, store } = makeStore([
            { id: 'lead', metadata: { gtdStatus: 'inbox' } },
            { id: 'child', metadata: { gtdStatus: 'inbox', leadParentId: 'lead' } },
        ]);
        const cands: AutoArchiveCandidate[] = [
            {
                id: 'lead',
                title: 'Lead',
                metadata: JSON.stringify(rows.get('lead')?.metadata),
                is_generating: 0,
                is_favorited: 0,
                is_favorite_pinned: 0,
                sidebar_pin_slot: null,
                prompt_app_id: null,
                updated_at: old,
                last_message_at: old,
            },
        ];
        const broadcasts: unknown[] = [];
        const archived = sweepInactiveThreads(
            {
                candidates: () => cands,
                patchMetadata: (id, patch) => store.patchMetadata(id, patch),
                cascadeLeadArchive: (parentId, nowIso) =>
                    applyLeadStatusCascade(parentId, 'inbox', 'archived', store, { autoArchivedAt: nowIso }),
            },
            7,
            now,
            { broadcast: row => broadcasts.push(row) }
        );
        expect(archived).toEqual(['lead']);
        expect(broadcasts.map(r => (r as LeadCascadeThreadRow).id)).toEqual(['lead', 'child']);
        expect(rows.get('child')?.metadata?.gtdStatus).toBe('archived');
        expect(rows.get('child')?.metadata?.archivedFrom).toBe('inbox');
    });
});

describe('leadArchivePatch (Discord: bastijr)', () => {
    it('archives at once and records who did it', () => {
        expect(leadArchivePatch({ gtdStatus: 'todo' }, 'alma:L', true)).toEqual({
            gtdStatus: 'archived',
            archivedFrom: 'todo',
            leadStatusCascade: { by: 'alma:L', to: 'archived', from: 'todo' },
        });
        expect(leadArchivePatch({}, 'alma:L', true)).toMatchObject({ archivedFrom: 'inbox' });
        expect(leadArchivePatch({ gtdStatus: 'archived' }, 'alma:L', true)).toBeNull();
    });
    it('restores only what this lead archived', () => {
        const meta = { gtdStatus: 'archived', leadStatusCascade: { by: 'alma:L', to: 'archived', from: 'todo' } };
        expect(leadArchivePatch(meta, 'alma:L', false)).toEqual({ gtdStatus: 'todo', archivedFrom: null, leadStatusCascade: null });
        expect(leadArchivePatch(meta, 'alma:Other', false)).toBeNull();
        expect(leadArchivePatch({ gtdStatus: 'archived' }, 'alma:L', false)).toBeNull();
        expect(leadArchivePatch({ gtdStatus: 'todo' }, 'alma:L', false)).toBeNull();
    });
});
