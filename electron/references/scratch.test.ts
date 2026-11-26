import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ScratchReferenceRow } from '../database-sqlite';

const rows = new Map<string, ScratchReferenceRow>();
const cited = new Set<string>();

vi.mock('../headless/electron-shim', () => ({ app: { getPath: () => '/tmp/alma-scratch-test' } }));
vi.mock('../database-sqlite', () => ({
    databaseService: {
        getScratchReference: (id: string) => rows.get(id),
        listScratchReferences: () => Array.from(rows.values()).filter(r => !r.expired_at),
        updateScratchReference: (id: string, patch: Partial<ScratchReferenceRow>) => {
            const row = rows.get(id);
            if (!row) return undefined;
            const next = { ...row, ...patch };
            rows.set(id, next);
            return next;
        },
        deleteScratchReference: (id: string) => rows.delete(id),
        isScratchReferenceCited: (uri: string) => cited.has(uri),
    },
}));

import { deleteScratchReference, scratchProvider, sweepScratchReferences } from './scratch';

function row(id: string, expiresAt: string, text = 'the passage'): ScratchReferenceRow {
    return {
        id,
        kind: 'text',
        label: text.slice(0, 40),
        payload: JSON.stringify({ text }),
        thread_id: 't1',
        workspace_id: null,
        created_at: '2026-09-20T10:00:00.000Z',
        expires_at: expiresAt,
        expired_at: null,
        reminded_at: null,
        promoted_uri: null,
        cited_at: null,
    };
}

describe('scratch references and the conversation record', () => {
    beforeEach(() => {
        rows.clear();
        cited.clear();
    });

    it('expiry empties a reference nobody sent', async () => {
        rows.set('scr-a', row('scr-a', '2026-09-20T10:30:00.000Z'));
        const { expired } = await sweepScratchReferences(Date.parse('2026-09-20T10:31:00.000Z'));
        expect(expired.map(r => r.id)).toEqual(['scr-a']);
        expect(rows.get('scr-a')).toMatchObject({ expired_at: '2026-09-20T10:31:00.000Z', payload: '{}', cited_at: null });
        const resolved = await scratchProvider.resolve(
            { kind: 'scratch', id: 'scr-a', uri: 'alma://scratch/scr-a', segments: ['scr-a'] } as never,
            {},
            {} as never
        );
        expect(resolved).toMatchObject({ exists: false, payload: { expired: true } });
    });

    it('a reference quoted in a sent message leaves the tray but keeps its content (Been)', async () => {
        rows.set('scr-b', row('scr-b', '2026-09-20T10:30:00.000Z', '选一个最可能发生的失误，给它配一个返回动作'));
        cited.add('alma://scratch/scr-b');
        const { expired } = await sweepScratchReferences(Date.parse('2026-09-20T10:31:00.000Z'));
        // Announced like any expiry so the tray and the chips refresh…
        expect(expired.map(r => r.id)).toEqual(['scr-b']);
        // …but the payload survives, and the tray no longer lists it.
        expect(rows.get('scr-b')).toMatchObject({ expired_at: '2026-09-20T10:31:00.000Z', cited_at: '2026-09-20T10:31:00.000Z' });
        expect(JSON.parse(rows.get('scr-b')!.payload).text).toContain('返回动作');
        expect((await scratchProvider.search!({ query: '', limit: 8 } as never, {} as never)).map(c => c.id)).toEqual([]);
        const resolved = await scratchProvider.resolve(
            { kind: 'scratch', id: 'scr-b', uri: 'alma://scratch/scr-b', segments: ['scr-b'] } as never,
            {},
            {} as never
        );
        expect(resolved).toMatchObject({ exists: true, subtitle: expect.stringContaining('kept with the conversation') });
        expect(resolved?.summary).toContain('返回动作');
        expect(resolved?.payload).not.toHaveProperty('expired');
    });

    it('removing a quoted reference from the tray does not erase it from the messages', async () => {
        rows.set('scr-c', row('scr-c', '2026-09-20T10:30:00.000Z'));
        cited.add('alma://scratch/scr-c');
        expect(await deleteScratchReference('scr-c')).toBe(true);
        expect(rows.get('scr-c')).toMatchObject({ payload: JSON.stringify({ text: 'the passage' }) });
        expect(rows.get('scr-c')!.expired_at).toBeTruthy();

        rows.set('scr-d', row('scr-d', '2026-09-20T10:30:00.000Z'));
        expect(await deleteScratchReference('scr-d')).toBe(true);
        expect(rows.has('scr-d')).toBe(false);
    });
});
