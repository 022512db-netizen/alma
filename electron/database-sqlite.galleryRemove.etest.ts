import { describe, it, expect, beforeEach } from 'vitest';
import fs from 'fs';
import os from 'os';
import path from 'path';
import type { UIMessage } from 'ai';
import { DatabaseService } from './database-sqlite';

/**
 * Removing images from the Gallery (one, or Clear all). gallery_images is a
 * derived index that re-syncs on every message write and rebuilds on schema
 * bumps, so a removal must survive both — and the conversation keeps its
 * image either way.
 */

const imgMsg = (id: string, n = 1): UIMessage =>
    ({
        id,
        role: 'assistant',
        parts: [
            { type: 'text', text: 'here' },
            ...Array.from({ length: n }, (_, i) => ({ type: 'file', mediaType: 'image/png', url: `https://example.invalid/${id}-${i}.png` })),
        ],
    }) as UIMessage;

let db: DatabaseService;
let threadId: string;
// Stored message ids are `${threadId}--${id}`; the gallery row ids follow.
const mid = (id: string) => `${threadId}--${id}`;
const ids = () => db.getGalleryImagesCached().images.map(i => i.id.slice(threadId.length + 2));
const rebuild = () => (db as unknown as { rebuildGalleryImagesCache(): void }).rebuildGalleryImagesCache();
const tick = () => new Promise(r => setTimeout(r, 5));

beforeEach(async () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'alma-etest-'));
    db = new DatabaseService();
    (db as unknown as { dbPath: string }).dbPath = path.join(dir, 'test.db');
    await db.initialize();
    threadId = db.createThread('gallery').id;
});

describe('gallery removal', () => {
    it('removes one image and keeps it out through re-sync and rebuild', () => {
        db.addMessage(threadId, imgMsg('a1', 2));
        expect(ids().sort()).toEqual(['a1-0', 'a1-1']);

        expect(db.hideGalleryImage(mid('a1-0'))).toBe(true);
        expect(ids()).toEqual(['a1-1']);

        // A later write of the same message re-syncs its rows.
        db.updateMessageContent(mid('a1'), imgMsg('a1', 2));
        expect(ids()).toEqual(['a1-1']);
        rebuild();
        expect(ids()).toEqual(['a1-1']);

        // The conversation still holds the image.
        expect(db.getMessageById(mid('a1'))!.message.parts.filter(p => p.type === 'file')).toHaveLength(2);
    });

    it('clears all, and images made afterwards show again', async () => {
        db.addMessage(threadId, imgMsg('b1'));
        await tick();
        db.addMessage(threadId, imgMsg('b2'));
        expect(ids()).toHaveLength(2);

        expect(db.clearGalleryImages()).toBe(2);
        expect(ids()).toEqual([]);
        rebuild();
        expect(ids()).toEqual([]);
        db.updateMessageContent(mid('b1'), imgMsg('b1'));
        expect(ids()).toEqual([]);

        await tick();
        db.addMessage(threadId, imgMsg('b3'));
        expect(ids()).toEqual(['b3-0']);
        expect(db.getGalleryImagesCached().total).toBe(1);
    });
});
