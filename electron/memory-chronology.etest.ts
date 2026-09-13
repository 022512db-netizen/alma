import { afterEach, describe, expect, it } from 'vitest';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { DatabaseService } from './database-sqlite';
import { MemoryService, formatMemoriesForContext } from './memory-service';

let db: DatabaseService | undefined;
afterEach(() => db?.close());

describe('memory chronology with real native SQLite and vector extension', () => {
    it('persists original anchors through insertion, access and updates without using save time as event time', async () => {
        db = new DatabaseService();
        (db as unknown as { dbPath: string }).dbPath = join(mkdtempSync(join(tmpdir(), 'alma-memory-date-etest-')), 'test.db');
        await db.initialize();
        const service = new MemoryService();
        await service.initialize(db.getSqlite()!);
        const anchor = { messageId: 'old-human', sentAt: '2026-09-01T02:00:00.000Z', timeZone: 'Asia/Shanghai' };
        const vector = Array.from({ length: 384 }, (_, i) => (i === 0 ? 1 : 0));
        const memory = await service.addMemory('汇报计划 2026-09-02 15:00，尚未完成。', vector, {
            metadata: { durability: 'temporary', originAnchors: [anchor] },
        });
        expect(service.getAllMemories().find(m => m.id === memory.id)?.metadata.originAnchors).toEqual([anchor]);
        const retrieved = await service.searchMemories(vector, { threshold: 0 });
        expect(retrieved.find(m => m.id === memory.id)?.metadata.originAnchors).toEqual([anchor]);
        const updated = await service.updateMemory(memory.id, '计划仍未完成，日期未变。', vector);
        expect(updated?.metadata.originAnchors).toEqual([anchor]);
        const context = formatMemoriesForContext([{ ...updated!, score: 1 }]);
        expect(context).toContain('2026-09-01T02:00:00.000Z');
        expect(context).toContain('Asia/Shanghai');
        expect(context).toContain('saved-at is NOT event/due/completion time');
        expect(context).toContain('never memory creation/access/update time');
        await service.addMemory(updated!.content, vector, {
            metadata: { durability: 'temporary', originAnchors: [{ ...anchor, messageId: 'another', sentAt: '2026-09-08T02:00:00.000Z' }] },
        });
        expect(service.findExactDuplicateGroups()).toEqual([]);
        await service.addMemory(updated!.content, vector, { metadata: { durability: 'temporary', originAnchors: [anchor] } });
        expect(service.findExactDuplicateGroups()).toHaveLength(1);
    });
});
